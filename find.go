package main

import (
	"os"
	"path/filepath"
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

// findArtistDir busca la carpeta del artista directamente bajo cada raíz:
// primero el nombre exacto, luego sin distinguir mayúsculas y por último
// por nameKey, siempre que esa clave no la compartan dos carpetas.
func findArtistDir(roots []root, artist string) (string, bool) {
	artist = strings.TrimSpace(artist)
	if artist == "" {
		return "", false
	}
	want := nameKey(artist)

	for _, r := range roots {
		// La comprobación de Dir evita que un nombre con "/" o ".." se
		// salga de la raíz o se meta en una subcarpeta.
		exact := filepath.Join(r.Dir, artist)
		if isDir(exact) && filepath.Dir(exact) == filepath.Clean(r.Dir) {
			return exact, true
		}

		entries, err := os.ReadDir(r.Dir)
		if err != nil {
			logf(lvlDebug, "no se puede leer %s: %v", r.Dir, err)
			continue
		}
		var byKey []string
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			if strings.EqualFold(e.Name(), artist) {
				return filepath.Join(r.Dir, e.Name()), true
			}
			if want != "" && nameKey(e.Name()) == want {
				byKey = append(byKey, filepath.Join(r.Dir, e.Name()))
			}
		}
		if len(byKey) == 1 {
			return byKey[0], true
		}
		if len(byKey) > 1 {
			logf(lvlWarn, "%q casa con varias carpetas en %s; no uso ninguna: %v", artist, r.Dir, byKey)
		}
	}
	return "", false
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
// el nombre de la carpeta. Si un criterio da varios candidatos, gana el
// primero y se avisa en el log; si no casa nada, devuelve nil.
func matchAlbum(cands []albumCandidate, name, mbid string) *albumCandidate {
	if m := cleanMBID(mbid); m != "" {
		for i := range cands {
			if cleanMBID(cands[i].NFO.MBID) == m {
				return &cands[i]
			}
		}
	}

	want := nameKey(name)
	if want == "" {
		return nil
	}

	var byTitle []*albumCandidate
	for i := range cands {
		if t := cands[i].NFO.Title; strings.TrimSpace(t) != "" && nameKey(t) == want {
			byTitle = append(byTitle, &cands[i])
		}
	}
	if len(byTitle) > 0 {
		if len(byTitle) > 1 {
			logf(lvlWarn, "el disco %q casa con %d album.nfo; uso %s", name, len(byTitle), byTitle[0].Path)
		}
		return byTitle[0]
	}

	// Sin <title>: la carpeta ("2004 - Armamente") tiene que contener el
	// nombre del disco, y solo vale si hay una única carpeta así.
	var byDir []*albumCandidate
	for i := range cands {
		if strings.TrimSpace(cands[i].NFO.Title) != "" {
			continue
		}
		if strings.Contains(nameKey(filepath.Base(cands[i].Dir)), want) {
			byDir = append(byDir, &cands[i])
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

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}

func isFile(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && !fi.IsDir()
}
