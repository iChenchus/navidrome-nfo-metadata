package main

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

// logf lo apunta main.go al log de Navidrome. En los tests escribe en
// ningún sitio, así que la lógica de búsqueda no depende del PDK.
var logf = func(level, format string, args ...any) {}

const (
	lvlDebug = "debug"
	lvlWarn  = "warn"
)

// root es un sitio donde buscar carpetas de artista: el punto de montaje
// de una biblioteca más la subruta configurada, si la hay.
type root struct {
	LibraryID int32
	Dir       string
}

// nameKey reduce un nombre a letras y dígitos en minúsculas y sin tildes,
// para que "AC/DC", "AC_DC" y "ACDC" o "Mägo de Oz" y "Mago de Oz" casen.
// Se usa solo como segundo intento, y solo si el resultado es único.
func nameKey(s string) string {
	var b strings.Builder
	for _, r := range norm.NFD.String(s) {
		switch {
		case unicode.Is(unicode.Mn, r):
			continue
		case unicode.IsLetter(r) || unicode.IsDigit(r):
			b.WriteRune(unicode.ToLower(r))
		}
	}
	return b.String()
}

// findArtistDirs devuelve la carpeta del artista en cada raíz donde
// exista (como mucho una por raíz, en el orden de las bibliotecas). En cada
// raíz prueba primero el nombre exacto, luego sin distinguir mayúsculas y
// por último por nameKey, siempre que esa clave no la compartan dos
// carpetas. Devuelve todas para que, si la primera biblioteca no tiene el
// nfo, se pueda seguir buscando en las demás.
func findArtistDirs(roots []root, artist string) []string {
	artist = strings.TrimSpace(artist)
	if artist == "" {
		return nil
	}
	want := nameKey(artist)

	var out []string
	for _, r := range roots {
		if d, ok := artistDirIn(r.Dir, artist, want); ok {
			out = append(out, d)
		}
	}
	return out
}

func artistDirIn(rootDir, artist, want string) (string, bool) {
	// La comprobación de Dir evita que un nombre con "/" o ".." se salga
	// de la raíz o se meta en una subcarpeta.
	exact := filepath.Join(rootDir, artist)
	if isDir(exact) && filepath.Dir(exact) == filepath.Clean(rootDir) {
		return exact, true
	}
	entries, err := os.ReadDir(rootDir)
	if err != nil {
		logf(lvlDebug, "no se puede leer %s: %v", rootDir, err)
		return "", false
	}
	var byKey []string
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		if strings.EqualFold(e.Name(), artist) {
			return filepath.Join(rootDir, e.Name()), true
		}
		if want != "" && nameKey(e.Name()) == want {
			byKey = append(byKey, filepath.Join(rootDir, e.Name()))
		}
	}
	if len(byKey) == 1 {
		return byKey[0], true
	}
	if len(byKey) > 1 {
		logf(lvlWarn, "%q casa con varias carpetas en %s; no uso ninguna: %v", artist, rootDir, byKey)
	}
	return "", false
}

// pickArtistNFO devuelve el primer artist.nfo legible de las carpetas dadas.
// Si mbid no está vacío y el nfo trae un MBID distinto, ese nfo es de un
// homónimo y se salta. Un nfo sin MBID se acepta.
func pickArtistNFO(dirs []string, mbid string) (*artistNFO, string) {
	want := cleanMBID(mbid)
	for _, dir := range dirs {
		p, ok := findFile(dir, "artist.nfo")
		if !ok {
			logf(lvlDebug, "la carpeta %s no tiene artist.nfo", dir)
			continue
		}
		a, err := readArtistNFO(p)
		if err != nil {
			logf(lvlWarn, "artist.nfo ilegible: %v", err)
			continue
		}
		if have := cleanMBID(a.MBID); want != "" && have != "" && have != want {
			logf(lvlWarn, "%s es de otro artista (MBID %s, Navidrome tiene %s); lo ignoro", p, have, want)
			continue
		}
		return a, p
	}
	return nil, ""
}

// findFile devuelve la ruta de un fichero de la carpeta dir cuyo nombre
// coincida con name sin distinguir mayúsculas (artist.nfo, Artist.NFO...).
func findFile(dir, name string) (string, bool) {
	p := filepath.Join(dir, name)
	if isFile(p) {
		return p, true
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.EqualFold(e.Name(), name) {
			return filepath.Join(dir, e.Name()), true
		}
	}
	return "", false
}

type albumCandidate struct {
	Path string // ruta del album.nfo
	Dir  string // carpeta del disco
	NFO  *albumNFO
}

// collectAlbumNFOs recorre la carpeta del artista hasta maxDepth niveles
// y lee todos los album.nfo que encuentra. Así da igual que los discos
// cuelguen directamente del artista o de subcarpetas como Albumes/,
// Directos/ o Singles EP/. No sigue enlaces simbólicos.
func collectAlbumNFOs(artistDir string, maxDepth int) []albumCandidate {
	var out []albumCandidate
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			logf(lvlDebug, "no se puede leer %s: %v", dir, err)
			return
		}
		for _, e := range entries {
			if e.IsDir() {
				if depth < maxDepth {
					walk(filepath.Join(dir, e.Name()), depth+1)
				}
				continue
			}
			if !strings.EqualFold(e.Name(), "album.nfo") {
				continue
			}
			p := filepath.Join(dir, e.Name())
			a, err := readAlbumNFO(p)
			if err != nil {
				logf(lvlWarn, "album.nfo ilegible: %v", err)
				continue
			}
			out = append(out, albumCandidate{Path: p, Dir: dir, NFO: a})
		}
	}
	walk(artistDir, 0)
	return out
}

// matchAlbum elige el album.nfo que corresponde al disco pedido, por este
// orden: MBID de MusicBrainz, <title> del nfo y, para los nfo sin <title>,
// el nombre de la carpeta. Solo se consideran los candidatos para los que
// useful devuelve true (por ejemplo, los que traen descripción), así que
// si hay dos ediciones del mismo disco y solo una tiene texto, gana esa.
// Si un criterio da varios candidatos, gana el primero y se avisa en el
// log; si no casa nada, devuelve nil.
func matchAlbum(all []albumCandidate, name, mbid string, useful func(*albumNFO) bool) *albumCandidate {
	var cands []*albumCandidate
	for i := range all {
		if useful == nil || useful(all[i].NFO) {
			cands = append(cands, &all[i])
		}
	}

	if m := cleanMBID(mbid); m != "" {
		for _, c := range cands {
			if cleanMBID(c.NFO.MBID) == m {
				return c
			}
		}
	}

	want := nameKey(name)
	if want == "" {
		return nil
	}

	var byTitle []*albumCandidate
	for _, c := range cands {
		if t := c.NFO.Title; strings.TrimSpace(t) != "" && nameKey(t) == want {
			byTitle = append(byTitle, c)
		}
	}
	if len(byTitle) > 0 {
		if len(byTitle) > 1 {
			logf(lvlWarn, "el disco %q casa con %d album.nfo; uso %s", name, len(byTitle), byTitle[0].Path)
		}
		return byTitle[0]
	}

	// Sin <title>: el nombre de la carpeta, sin el año delante o detrás
	// ("2004 - Armamente", "Armamente (2004)"), tiene que ser exactamente
	// el del disco. Nada de "contiene", que haría casar "Load" con "Reload".
	var byDir []*albumCandidate
	for _, c := range cands {
		if strings.TrimSpace(c.NFO.Title) != "" {
			continue
		}
		if folderMatches(filepath.Base(c.Dir), want) {
			byDir = append(byDir, c)
		}
	}
	if len(byDir) == 1 {
		return byDir[0]
	}
	if len(byDir) > 1 {
		logf(lvlWarn, "el disco %q casa por carpeta con %d album.nfo sin <title>; no uso ninguno", name, len(byDir))
	}
	return nil
}

var (
	// El año delante tiene que ir separado del resto ("2014 - 1000hp",
	// "[1991] Metallica"), para no tomar el 1000 de "1000hp" por un año.
	leadingYearRe  = regexp.MustCompile(`^\s*[\(\[]?(1[0-9]{3}|20[0-9]{2})(?:[\)\]]\s*[-–—._]*|\s*[-–—._]+|\s+)\s*`)
	trailingYearRe = regexp.MustCompile(`\s*[-–—]?\s*[\(\[](1[0-9]{3}|20[0-9]{2})[\)\]]\s*$`)
)

// folderMatches compara el nombre de una carpeta con la clave del disco:
// tal cual, sin el año de delante, sin el de detrás y sin los dos. Las
// variantes que se quedan vacías no cuentan.
func folderMatches(folder, want string) bool {
	lead := leadingYearRe.ReplaceAllString(folder, "")
	trail := trailingYearRe.ReplaceAllString(folder, "")
	both := trailingYearRe.ReplaceAllString(lead, "")
	for _, v := range []string{folder, lead, trail, both} {
		if strings.TrimSpace(v) != "" && nameKey(v) == want {
			return true
		}
	}
	return false
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}
