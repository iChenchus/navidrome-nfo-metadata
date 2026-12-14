package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/text/encoding/charmap"
)

func TestMain(m *testing.M) {
	logf = func(string, string, ...any) {} // sin PDK en los tests
	os.Exit(m.Run())
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Biblioteca de prueba con la estructura rara de Pantera y una normal.
func library(t *testing.T) string {
	lib := t.TempDir()
	write(t, filepath.Join(lib, "Pantera", "artist.nfo"), `<?xml version="1.0" encoding="UTF-8"?>
<artist>
  <name>Pantera</name>
  <musicbrainzartistid>541F16F5-AD7A-428E-AF89-9FA1B16D3C9C</musicbrainzartistid>
  <formed>1981, Arlington (Texas)</formed>
  <disbanded>2003</disbanded>
  <member>Phil Anselmo (voz)</member>
  <member>Dimebag Darrell (guitarra)</member>
  <member> </member>
  <thumb aspect="fanart">https://example.org/fanart.jpg</thumb>
  <thumb aspect="thumb">https://example.org/pantera.jpg</thumb>
  <biography>Primer párrafo &amp; algo.

Segundo párrafo.</biography>
</artist>`)
	write(t, filepath.Join(lib, "Pantera", "Albumes", "1990 - Cowboys from Hell", "album.nfo"),
		`<album><title>Cowboys from Hell</title><review>Disco del salto.</review></album>`)
	write(t, filepath.Join(lib, "Pantera", "Directos", "1997 - Official Live 101 Proof", "album.nfo"),
		`<album><title>Official Live: 101 Proof</title>
<musicbrainzalbumid>11111111-2222-3333-4444-555555555555</musicbrainzalbumid>
<review><![CDATA[Directo <b>bestia</b>.]]></review></album>`)
	write(t, filepath.Join(lib, "Pantera", "Singles EP", "1994 - Planet Caravan", "album.nfo"),
		`<album><review>Sin title, casa por carpeta.</review></album>`)
	write(t, filepath.Join(lib, "Pantera", "Recopilaciones", "2003 - Reinventing Hell", "album.nfo"),
		`<album><title>Reinventing Hell</title></album>`)
	write(t, filepath.Join(lib, "Habeas Corpus", "2004 - Armamente", "album.nfo"),
		`<album><title>Armamente</title><outline>Texto corto.</outline></album>`)
	write(t, filepath.Join(lib, "AC_DC", "artist.nfo"), `<artist><name>AC/DC</name><biography>Rock.</biography></artist>`)
	write(t, filepath.Join(lib, "Mägo de Oz", "ARTIST.NFO"), `<artist><biography>Folk metal.</biography></artist>`)
	return lib
}

func TestFindArtistDir(t *testing.T) {
	lib := library(t)
	rs := []root{{LibraryID: 1, Dir: lib}}
	cases := map[string]string{
		"Pantera":       "Pantera",
		"pantera":       "Pantera",
		"AC/DC":         "AC_DC",
		"Mago de Oz":    "Mägo de Oz",
		"Habeas Corpus": "Habeas Corpus",
	}
	for in, want := range cases {
		got := findArtistDirs(rs, in)
		if len(got) != 1 || filepath.Base(got[0]) != want {
			t.Errorf("%q: got %v, want %q", in, got, want)
		}
	}
	for _, in := range []string{"", "Megadeth", "..", "../etc", "Pantera/Albumes"} {
		if got := findArtistDirs(rs, in); len(got) != 0 {
			t.Errorf("%q no debería encontrarse, dio %v", in, got)
		}
	}
}

func TestAmbiguousKeyIsRejected(t *testing.T) {
	lib := t.TempDir()
	os.MkdirAll(filepath.Join(lib, "AC_DC"), 0o755)
	os.MkdirAll(filepath.Join(lib, "AC-DC"), 0o755)
	if got := findArtistDirs([]root{{Dir: lib}}, "AC/DC"); len(got) != 0 {
		t.Errorf("dos carpetas con la misma clave: no debería elegir, eligió %v", got)
	}
}

func TestArtistBiography(t *testing.T) {
	lib := library(t)
	a, err := readArtistNFO(filepath.Join(lib, "Pantera", "artist.nfo"))
	if err != nil {
		t.Fatal(err)
	}
	got := composeBiography(a, true)
	want := "<b>Formación:</b> 1981, Arlington (Texas) · " +
		"<b>Disolución:</b> 2003 · " +
		"<b>Integrantes:</b> Phil Anselmo (voz), Dimebag Darrell (guitarra)" +
		"<br><br>Primer párrafo & algo.<br><br>Segundo párrafo."
	if got != want {
		t.Errorf("biografía:\n got %q\nwant %q", got, want)
	}
	if got := composeBiography(a, false); strings.Contains(got, "Formación") {
		t.Errorf("con facts=false no debe llevar ficha: %q", got)
	}
	if m := cleanMBID(a.MBID); m != "541f16f5-ad7a-428e-af89-9fa1b16d3c9c" {
		t.Errorf("MBID: %q", m)
	}
	if u := imageURLs(a.Thumbs, "", "thumb"); len(u) != 1 || u[0] != "https://example.org/pantera.jpg" {
		t.Errorf("imágenes: %v", u)
	}
}

func TestFactsOnly(t *testing.T) {
	a := &artistNFO{Formed: "1983", Members: []string{"Uno", "Dos"}}
	if got := composeBiography(a, true); got != "<b>Formación:</b> 1983 · <b>Integrantes:</b> Uno, Dos" {
		t.Errorf("solo ficha: %q", got)
	}
	if got := composeBiography(a, false); got != "" {
		t.Errorf("sin ficha ni biografía debe quedar vacío: %q", got)
	}
}

func TestYearsActiveDedup(t *testing.T) {
	// Caso de Pablo Und Destruktion: el mismo año en las dos etiquetas.
	a := &artistNFO{Formed: "2011", YearsActive: []string{"2011 - Presente"}}
	if got := factsHTML(a); got != "<b>Formación:</b> 2011" {
		t.Errorf("debe omitir años en activo repetidos: %q", got)
	}
	// Pantera: 1981-2003 ya lo dicen formación y disolución, pero la
	// vuelta de 2022 es nueva, así que se queda.
	b := &artistNFO{Formed: "1981, Arlington", Disbanded: "2003", YearsActive: []string{"1981-2003", "2022-presente"}}
	if got := factsHTML(b); got != "<b>Formación:</b> 1981, Arlington · <b>Disolución:</b> 2003 · <b>Años en activo:</b> 1981-2003, 2022-presente" {
		t.Errorf("con un año nuevo debe quedarse: %q", got)
	}
	b2 := &artistNFO{Formed: "1981", Disbanded: "2003", YearsActive: []string{"1981-2003"}}
	if got := factsHTML(b2); got != "<b>Formación:</b> 1981 · <b>Disolución:</b> 2003" {
		t.Errorf("sin años nuevos se omite: %q", got)
	}
	c := &artistNFO{Formed: "1983", YearsActive: []string{"1985-1990"}}
	if got := factsHTML(c); got != "<b>Formación:</b> 1983 · <b>Años en activo:</b> 1985-1990" {
		t.Errorf("años distintos deben quedarse: %q", got)
	}
	d := &artistNFO{YearsActive: []string{"1990-2000"}}
	if got := factsHTML(d); got != "<b>Años en activo:</b> 1990-2000" {
		t.Errorf("sin formación, años en activo se queda: %q", got)
	}
}

func TestMatchAlbum(t *testing.T) {
	lib := library(t)
	cands := collectAlbumNFOs(filepath.Join(lib, "Pantera"), 3)
	if len(cands) != 4 {
		t.Fatalf("esperaba 4 album.nfo en Pantera, hay %d", len(cands))
	}
	cases := []struct{ name, mbid, wantDir string }{
		{"Cowboys from Hell", "", "1990 - Cowboys from Hell"},
		{"COWBOYS FROM HELL", "", "1990 - Cowboys from Hell"},
		{"Official Live: 101 Proof", "", "1997 - Official Live 101 Proof"},
		{"Otro nombre cualquiera", "11111111-2222-3333-4444-555555555555", "1997 - Official Live 101 Proof"},
		{"Planet Caravan", "", "1994 - Planet Caravan"},
		{"Reinventing Hell", "", "2003 - Reinventing Hell"},
	}
	for _, c := range cases {
		got := matchAlbum(cands, c.name, c.mbid, nil)
		if got == nil || filepath.Base(got.Dir) != c.wantDir {
			t.Errorf("%q: got %+v, want %q", c.name, got, c.wantDir)
		}
	}
	if got := matchAlbum(cands, "Vulgar Display of Power", "", nil); got != nil {
		t.Errorf("disco inexistente casó con %s", got.Path)
	}
	// Con profundidad 1 no llega a Albumes/<disco>/album.nfo.
	if n := len(collectAlbumNFOs(filepath.Join(lib, "Pantera"), 1)); n != 0 {
		t.Errorf("profundidad 1: esperaba 0, hay %d", n)
	}
}

func TestAlbumDescription(t *testing.T) {
	lib := library(t)
	cands := collectAlbumNFOs(filepath.Join(lib, "Pantera"), 3)
	live := matchAlbum(cands, "Official Live: 101 Proof", "", nil)
	if d := albumDescription(live.NFO); d != "Directo <b>bestia</b>." {
		t.Errorf("HTML debe pasar tal cual: %q", d)
	}
	rh := matchAlbum(cands, "Reinventing Hell", "", nil)
	if d := albumDescription(rh.NFO); d != "" {
		t.Errorf("sin review debe quedar vacío: %q", d)
	}
	hc := collectAlbumNFOs(filepath.Join(lib, "Habeas Corpus"), 3)
	if d := albumDescription(matchAlbum(hc, "Armamente", "", nil).NFO); d != "Texto corto." {
		t.Errorf("outline como reserva: %q", d)
	}
}

func TestLegacyEncodingAndBOM(t *testing.T) {
	dir := t.TempDir()
	latin, _ := charmap.Windows1252.NewEncoder().String(`<?xml version="1.0" encoding="windows-1252"?><artist><biography>Canción de León</biography></artist>`)
	write(t, filepath.Join(dir, "a.nfo"), latin)
	a, err := readArtistNFO(filepath.Join(dir, "a.nfo"))
	if err != nil || a.Biography != "Canción de León" {
		t.Errorf("Windows-1252: %q %v", a, err)
	}
	write(t, filepath.Join(dir, "b.nfo"), "\xEF\xBB\xBF<artist><biography>Con BOM y &aacute;</biography></artist>")
	b, err := readArtistNFO(filepath.Join(dir, "b.nfo"))
	if err != nil || b.Biography != "Con BOM y á" {
		t.Errorf("BOM/entidad HTML: %q %v", b, err)
	}
}

func TestNoQuoteEntities(t *testing.T) {
	got := toHTML(`Su disco "Carmina Barbarica" y Odin's Raven & co.`)
	if strings.Contains(got, "&#") || strings.Contains(got, "&amp;") || strings.Contains(got, "&quot;") {
		t.Errorf("no debe meter entidades en comillas, apóstrofos ni &: %q", got)
	}
}

// Auditoría 2.2: si la primera biblioteca tiene la carpeta del artista sin
// nfo, hay que seguir buscando en la segunda.
func TestSeveralLibraries(t *testing.T) {
	lib1, lib2 := t.TempDir(), t.TempDir()
	os.MkdirAll(filepath.Join(lib1, "Pantera", "1990 - Cowboys from Hell"), 0o755)
	write(t, filepath.Join(lib2, "Pantera", "artist.nfo"), `<artist><biography>De la segunda.</biography></artist>`)
	write(t, filepath.Join(lib2, "Pantera", "1990 - Cowboys from Hell", "album.nfo"),
		`<album><title>Cowboys from Hell</title><review>Notas.</review></album>`)
	dirs := findArtistDirs([]root{{1, lib1}, {2, lib2}}, "Pantera")
	if len(dirs) != 2 {
		t.Fatalf("esperaba la carpeta en las dos bibliotecas: %v", dirs)
	}
	var cands []albumCandidate
	for _, d := range dirs {
		cands = append(cands, collectAlbumNFOs(d, 3)...)
	}
	if c := matchAlbum(cands, "Cowboys from Hell", "", hasDescription); c == nil || !strings.HasPrefix(c.Path, lib2) {
		t.Errorf("el disco debería salir de la segunda biblioteca: %+v", c)
	}
}

// Auditoría 2.3: dos ediciones con el mismo título y solo una con texto.
func TestPreferUsefulEdition(t *testing.T) {
	lib := t.TempDir()
	write(t, filepath.Join(lib, "Metallica", "1986 - Master of Puppets", "album.nfo"),
		`<album><title>Master of Puppets</title></album>`)
	write(t, filepath.Join(lib, "Metallica", "2017 - Master of Puppets (Remaster)", "album.nfo"),
		`<album><title>Master of Puppets</title><review>Con texto.</review></album>`)
	cands := collectAlbumNFOs(filepath.Join(lib, "Metallica"), 3)
	c := matchAlbum(cands, "Master of Puppets", "", hasDescription)
	if c == nil || albumDescription(c.NFO) != "Con texto." {
		t.Errorf("debe ganar la edición con texto: %+v", c)
	}
	if c := matchAlbum(cands[:1], "Master of Puppets", "", hasDescription); c != nil && albumDescription(c.NFO) == "" {
		t.Errorf("sin texto no debe devolver nada útil: %+v", c)
	}
}

// Auditoría 2.4: "Load" no puede casar con la carpeta "1997 - Reload".
func TestFolderMatchIsExact(t *testing.T) {
	lib := t.TempDir()
	for _, d := range []string{"1997 - Reload", "1996 - Load", "1984", "Ride the Lightning (1984)", "[1991] Metallica"} {
		write(t, filepath.Join(lib, "Metallica", d, "album.nfo"), `<album><review>`+d+`</review></album>`)
	}
	cands := collectAlbumNFOs(filepath.Join(lib, "Metallica"), 3)
	for name, wantDir := range map[string]string{
		"Load": "1996 - Load", "Reload": "1997 - Reload", "1984": "1984",
		"Ride the Lightning": "Ride the Lightning (1984)", "Metallica": "[1991] Metallica",
	} {
		c := matchAlbum(cands, name, "", nil)
		if c == nil || filepath.Base(c.Dir) != wantDir {
			t.Errorf("%q: got %+v, want %q", name, c, wantDir)
		}
	}
	if c := matchAlbum(cands, "Lightning", "", nil); c != nil {
		t.Errorf("una parte del nombre no debe casar: %s", c.Path)
	}
}

// Auditoría 2.1: el MBID que conoce Navidrome descarta nfo de homónimos.
func TestArtistMBIDValidation(t *testing.T) {
	lib1, lib2 := t.TempDir(), t.TempDir()
	write(t, filepath.Join(lib1, "Bloodlines", "artist.nfo"),
		`<artist><musicbrainzartistid>11111111-1111-1111-1111-111111111111</musicbrainzartistid><biography>Otro grupo.</biography></artist>`)
	write(t, filepath.Join(lib2, "Bloodlines", "artist.nfo"),
		`<artist><musicbrainzartistid>22222222-2222-2222-2222-222222222222</musicbrainzartistid><biography>El bueno.</biography></artist>`)
	dirs := []string{filepath.Join(lib1, "Bloodlines"), filepath.Join(lib2, "Bloodlines")}

	if a, _ := pickArtistNFO(dirs, "22222222-2222-2222-2222-222222222222"); a == nil || a.Biography != "El bueno." {
		t.Errorf("debe saltarse el homónimo: %+v", a)
	}
	if a, _ := pickArtistNFO(dirs[:1], "22222222-2222-2222-2222-222222222222"); a != nil {
		t.Errorf("solo hay un homónimo: no debe devolver nada, dio %+v", a)
	}
	if a, _ := pickArtistNFO(dirs, ""); a == nil || a.Biography != "Otro grupo." {
		t.Errorf("sin MBID en Navidrome vale el primero: %+v", a)
	}
	write(t, filepath.Join(lib1, "Sin", "artist.nfo"), `<artist><biography>Sin MBID.</biography></artist>`)
	if a, _ := pickArtistNFO([]string{filepath.Join(lib1, "Sin")}, "22222222-2222-2222-2222-222222222222"); a == nil {
		t.Error("un nfo sin MBID debe aceptarse")
	}
}

// Títulos que empiezan por números que parecen años (1000hp de Godsmack).
func TestNumericTitles(t *testing.T) {
	for _, c := range []struct {
		folder, album string
		want          bool
	}{
		{"2014 - 1000hp", "1000hp", true},
		{"1000hp", "1000hp", true},
		{"1000hp (2014)", "1000hp", true},
		{"2014 - 1000hp", "HP", false},
		{"1000hp", "HP", false},
		{"1984", "1984", true},
		{"1984 - 1984", "1984", true},
		{"2112", "2112", true},
		{"[1991] Metallica", "Metallica", true},
		{"2012- Una Democracia Manchada De Sangre", "Una Democracia Manchada De Sangre", true},
		{"1997.Reload", "Reload", true},
		{"10000 Days", "0 Days", false},
	} {
		if got := folderMatches(c.folder, nameKey(c.album)); got != c.want {
			t.Errorf("carpeta %q, disco %q: %v, esperaba %v", c.folder, c.album, got, c.want)
		}
	}
}

func TestOversizedNFO(t *testing.T) {
	dir := t.TempDir()
	write(t, filepath.Join(dir, "big.nfo"), "<artist><biography>"+strings.Repeat("x", maxNFOSize)+"</biography></artist>")
	if _, err := readArtistNFO(filepath.Join(dir, "big.nfo")); err == nil {
		t.Error("un nfo de más de 1 MB debe rechazarse")
	}
}

func TestDuplicateImages(t *testing.T) {
	th := []thumb{{URL: "https://x.org/a.jpg"}, {Aspect: "thumb", URL: " https://x.org/a.jpg "}, {URL: "https://x.org/b.jpg"}}
	if u := imageURLs(th, "", "thumb"); len(u) != 2 {
		t.Errorf("imágenes repetidas: %v", u)
	}
}

func TestHelpers(t *testing.T) {
	if toHTML("a < b\nc") != "a &lt; b<br>c" {
		t.Errorf("toHTML texto plano: %q", toHTML("a < b\nc"))
	}
	for u, ok := range map[string]bool{
		"https://x.org/a.jpg": true, "HTTP://x.org/a": true,
		"file:///etc/passwd": false, "https:///a": false, "/music/a.jpg": false, "": false,
	} {
		if isHTTPURL(u) != ok {
			t.Errorf("isHTTPURL(%q) != %v", u, ok)
		}
	}
	if nameKey("Mägo de Oz!") != "magodeoz" || nameKey("!!!") != "" {
		t.Errorf("nameKey: %q %q", nameKey("Mägo de Oz!"), nameKey("!!!"))
	}
}
