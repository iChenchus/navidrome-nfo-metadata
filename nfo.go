package main

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"regexp"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"
)

// thumb es una etiqueta <thumb> de Kodi. El atributo aspect distingue
// la foto del artista ("thumb" o vacío) de fondos, logos y demás.
type thumb struct {
	Aspect string `xml:"aspect,attr"`
	URL    string `xml:",chardata"`
}

// artistNFO recoge las etiquetas de artist.nfo que usa el plugin.
// <member> es una extensión propia, repetible, para los integrantes del
// grupo; Kodi no la define y los demás programas la ignoran sin problema.
type artistNFO struct {
	XMLName     xml.Name `xml:"artist"`
	Name        string   `xml:"name"`
	MBID        string   `xml:"musicbrainzartistid"`
	Thumbs      []thumb  `xml:"thumb"`
	Biography   string   `xml:"biography"`
	Outline     string   `xml:"outline"`
	Formed      string   `xml:"formed"`
	Disbanded   string   `xml:"disbanded"`
	YearsActive []string `xml:"yearsactive"`
	Born        string   `xml:"born"`
	Died        string   `xml:"died"`
	Members     []string `xml:"member"`
}

// albumNFO recoge las etiquetas de album.nfo (formato de Kodi) que usa el plugin.
type albumNFO struct {
	XMLName        xml.Name `xml:"album"`
	Title          string   `xml:"title"`
	MBID           string   `xml:"musicbrainzalbumid"`
	ReleaseGroupID string   `xml:"musicbrainzreleasegroupid"`
	Review         string   `xml:"review"`
	Outline        string   `xml:"outline"`
	Thumbs         []thumb  `xml:"thumb"`
}

// decodeNFO lee XML tolerando BOM y ficheros en Windows-1252 o Latin-1,
// que son habituales en nfo antiguos o escritos a mano en Windows.
func decodeNFO(data []byte, v any) error {
	data = bytes.TrimPrefix(data, []byte{0xEF, 0xBB, 0xBF})

	if utf8.Valid(data) {
		if err := unmarshalLax(data, v); err == nil {
			return nil
		}
	}
	for _, cm := range []*charmap.Charmap{charmap.Windows1252, charmap.ISO8859_1} {
		decoded, err := cm.NewDecoder().Bytes(data)
		if err != nil {
			continue
		}
		if err := unmarshalLax(decoded, v); err == nil {
			return nil
		}
	}
	return errors.New("XML ilegible (probado UTF-8, Windows-1252 y Latin-1)")
}

// unmarshalLax acepta cualquier encoding declarado en la cabecera <?xml?>,
// porque el texto ya llega convertido a UTF-8. También admite entidades
// HTML como &aacute;, que aparecen en nfo escritos a mano.
func unmarshalLax(data []byte, v any) error {
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = false
	d.Entity = xml.HTMLEntity
	d.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	return d.Decode(v)
}

// maxNFOSize limita lo que se lee de un nfo. Uno normal ocupa unos pocos
// KB; algo de varios MB es un error o un fichero que no es un nfo.
const maxNFOSize = 1 << 20

func readNFOFile(path string) ([]byte, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if fi.Size() > maxNFOSize {
		return nil, fmt.Errorf("%s: ocupa %d bytes, más del máximo de %d", path, fi.Size(), maxNFOSize)
	}
	return os.ReadFile(path)
}

func readArtistNFO(path string) (*artistNFO, error) {
	data, err := readNFOFile(path)
	if err != nil {
		return nil, err
	}
	var a artistNFO
	if err := decodeNFO(data, &a); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &a, nil
}

func readAlbumNFO(path string) (*albumNFO, error) {
	data, err := readNFOFile(path)
	if err != nil {
		return nil, err
	}
	var a albumNFO
	if err := decodeNFO(data, &a); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return &a, nil
}

var htmlTagRe = regexp.MustCompile(`<[a-zA-Z/][^>]*>`)

// toHTML deja tal cual un texto que ya trae HTML. Si es texto plano, lo
// escapa y convierte los saltos de línea en <br>, para que los párrafos
// se vean separados en la web de Navidrome.
func toHTML(s string) string {
	s = strings.TrimSpace(strings.ReplaceAll(s, "\r\n", "\n"))
	if s == "" || htmlTagRe.MatchString(s) {
		return s
	}
	return strings.ReplaceAll(escapeMin(s), "\n", "<br>")
}

// escapeMin solo neutraliza < y >, que es lo imprescindible para que un
// texto plano no se tome como etiquetas. Comillas, apóstrofos y & se dejan
// tal cual: los navegadores los muestran bien y las apps que enseñan el
// texto sin interpretar HTML (NaviBeat, por ejemplo) no se llenan de &#34;.
var minReplacer = strings.NewReplacer("<", "&lt;", ">", "&gt;")

func escapeMin(s string) string { return minReplacer.Replace(s) }

// factsHTML monta la ficha corta que va delante de la biografía, en una
// sola línea separada por " · ", porque la web de Navidrome y apps como
// NaviBeat solo enseñan 3 o 4 líneas hasta que se despliega el texto.
// "Años en activo" se omite si no trae ningún año que no esté ya en
// Formación o Disolución ("2011 - Presente" con Formación 2011, por ejemplo).
// Devuelve "" si el nfo no trae ningún dato.
func factsHTML(a *artistNFO) string {
	var parts []string
	add := func(label, value string) {
		if v := strings.TrimSpace(value); v != "" {
			parts = append(parts, "<b>"+label+":</b> "+escapeMin(v))
		}
	}
	years := joinNonEmpty(a.YearsActive, ", ")
	if redundantYears(years, a.Formed, a.Disbanded) {
		years = ""
	}
	add("Formación", a.Formed)
	add("Disolución", a.Disbanded)
	add("Años en activo", years)
	add("Nacimiento", a.Born)
	add("Fallecimiento", a.Died)
	add("Integrantes", joinNonEmpty(a.Members, ", "))
	return strings.Join(parts, " · ")
}

var yearRe = regexp.MustCompile(`\b(1[0-9]{3}|20[0-9]{2})\b`)

// redundantYears dice si todos los años de "años en activo" aparecen ya en
// Formación o Disolución. Si "años en activo" no tiene ningún año, no se
// considera redundante.
func redundantYears(years, formed, disbanded string) bool {
	ys := yearRe.FindAllString(years, -1)
	if len(ys) == 0 {
		return false
	}
	known := map[string]bool{}
	for _, y := range yearRe.FindAllString(formed+" "+disbanded, -1) {
		known[y] = true
	}
	for _, y := range ys {
		if !known[y] {
			return false
		}
	}
	return true
}

// composeBiography junta la ficha y la biografía. Si no hay biografía usa
// <outline>, y si no hay nada de nada devuelve "".
func composeBiography(a *artistNFO, withFacts bool) string {
	bio := toHTML(a.Biography)
	if bio == "" {
		bio = toHTML(a.Outline)
	}
	if !withFacts {
		return bio
	}
	facts := factsHTML(a)
	switch {
	case facts == "":
		return bio
	case bio == "":
		return facts
	default:
		return facts + "<br><br>" + bio
	}
}

func albumDescription(a *albumNFO) string {
	if d := toHTML(a.Review); d != "" {
		return d
	}
	return toHTML(a.Outline)
}

func joinNonEmpty(items []string, sep string) string {
	var out []string
	for _, it := range items {
		if t := strings.TrimSpace(it); t != "" {
			out = append(out, t)
		}
	}
	return strings.Join(out, sep)
}

// imageURLs devuelve las URL http(s) de los <thumb> cuyo aspect esté entre
// los aceptados ("" cuenta como foto principal), sin repetidas.
func imageURLs(thumbs []thumb, aspects ...string) []string {
	var out []string
	seen := map[string]bool{}
	for _, t := range thumbs {
		u := strings.TrimSpace(t.URL)
		if !isHTTPURL(u) || seen[u] {
			continue
		}
		asp := strings.ToLower(strings.TrimSpace(t.Aspect))
		for _, want := range aspects {
			if asp == want {
				out = append(out, u)
				seen[u] = true
				break
			}
		}
	}
	return out
}

func isHTTPURL(s string) bool {
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

var uuidRe = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// cleanMBID devuelve el MBID en minúsculas si tiene forma de UUID, o "".
func cleanMBID(s string) string {
	s = strings.TrimSpace(s)
	if !uuidRe.MatchString(s) {
		return ""
	}
	return strings.ToLower(s)
}
