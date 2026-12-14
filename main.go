// nfo-metadata: agente de metadatos para Navidrome que lee artist.nfo y
// album.nfo (formato de Kodi) de las carpetas de la biblioteca.
//
// Convención de respuestas: devolver (nil, nil) le dice a Navidrome que
// aquí no hay datos y que pruebe el siguiente agente de ND_AGENTS. Un
// error, en cambio, cuenta como fallo del plugin y Navidrome lo reintenta
// más tarde, así que solo se devuelve error cuando falla el propio host.
package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/navidrome/navidrome/plugins/pdk/go/host"
	"github.com/navidrome/navidrome/plugins/pdk/go/metadata"
	"github.com/navidrome/navidrome/plugins/pdk/go/pdk"
)

var (
	_ metadata.ArtistBiographyProvider = (*plugin)(nil)
	_ metadata.ArtistURLProvider       = (*plugin)(nil)
	_ metadata.ArtistMBIDProvider      = (*plugin)(nil)
	_ metadata.ArtistImagesProvider    = (*plugin)(nil)
	_ metadata.AlbumInfoProvider       = (*plugin)(nil)
	_ metadata.AlbumImagesProvider     = (*plugin)(nil)
)

const (
	defaultMaxDepth = 3
	maxMaxDepth     = 6
)

type plugin struct{}

func init() {
	logf = func(level, format string, args ...any) {
		l := pdk.LogDebug
		if level == lvlWarn {
			l = pdk.LogWarn
		}
		pdk.Log(l, "nfo-metadata: "+fmt.Sprintf(format, args...))
	}
	metadata.Register(&plugin{})
}

func main() {}

// ---------- Configuración ----------

type subpathEntry struct {
	LibraryID int    `json:"libraryId"`
	Subpath   string `json:"subpath"`
}

func configBool(key string, def bool) bool {
	v, ok := pdk.GetConfig(key)
	if !ok {
		return def
	}
	b, err := strconv.ParseBool(strings.TrimSpace(v))
	if err != nil {
		return def
	}
	return b
}

func configMaxDepth() int {
	v, ok := pdk.GetConfig("maxDepth")
	if !ok {
		return defaultMaxDepth
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < 1 {
		return defaultMaxDepth
	}
	if n > maxMaxDepth {
		return maxMaxDepth
	}
	return n
}

func configSubpaths() map[int32]string {
	out := map[int32]string{}
	v, ok := pdk.GetConfig("subpaths")
	if !ok || strings.TrimSpace(v) == "" {
		return out
	}
	var entries []subpathEntry
	if err := json.Unmarshal([]byte(v), &entries); err != nil {
		logf(lvlWarn, "configuración 'subpaths' ilegible: %v", err)
		return out
	}
	for _, e := range entries {
		if e.LibraryID <= 0 {
			continue
		}
		sub := strings.Trim(strings.TrimSpace(e.Subpath), "/")
		if sub == ".." || strings.HasPrefix(sub, "../") || strings.Contains(sub, "/../") || strings.HasSuffix(sub, "/..") {
			logf(lvlWarn, "subruta %q de la biblioteca %d no válida (no puede subir con ..), la ignoro", e.Subpath, e.LibraryID)
			continue
		}
		out[int32(e.LibraryID)] = sub
	}
	return out
}

// roots devuelve las carpetas donde buscar artistas, una por biblioteca
// a la que el administrador le haya dado acceso al plugin.
func roots() ([]root, error) {
	libs, err := host.LibraryGetAllLibraries()
	if err != nil {
		return nil, fmt.Errorf("no se pueden obtener las bibliotecas: %w", err)
	}
	subs := configSubpaths()
	var out []root
	for _, l := range libs {
		if l.MountPoint == "" {
			logf(lvlDebug, "biblioteca %d sin acceso al sistema de ficheros, la salto", l.ID)
			continue
		}
		out = append(out, root{LibraryID: l.ID, Dir: filepath.Join(l.MountPoint, subs[l.ID])})
	}
	if len(out) == 0 {
		logf(lvlWarn, "no hay bibliotecas accesibles: dale acceso al plugin en su página de ajustes")
	}
	return out, nil
}

// ---------- Artistas ----------

// loadArtist devuelve el primer artist.nfo válido del artista, mirando
// en todas las bibliotecas. Si Navidrome conoce el MBID del artista y el
// nfo trae otro distinto, ese nfo es de un homónimo: se descarta y se
// sigue buscando.
func loadArtist(name, mbid string) (*artistNFO, string, error) {
	rs, err := roots()
	if err != nil {
		return nil, "", err
	}
	dirs := findArtistDirs(rs, name)
	if len(dirs) == 0 {
		logf(lvlDebug, "sin carpeta para el artista %q", name)
		return nil, "", nil
	}
	if a, p := pickArtistNFO(dirs, mbid); a != nil {
		return a, p, nil
	}
	return nil, "", nil
}

func (p *plugin) GetArtistBiography(in metadata.ArtistRequest) (*metadata.ArtistBiographyResponse, error) {
	a, path, err := loadArtist(in.Name, in.MBID)
	if a == nil || err != nil {
		return nil, err
	}
	bio := composeBiography(a, configBool("facts", true))
	if bio == "" {
		logf(lvlDebug, "%s no trae biografía ni ficha", path)
		return nil, nil
	}
	return &metadata.ArtistBiographyResponse{Biography: bio}, nil
}

func (p *plugin) GetArtistMBID(in metadata.ArtistMBIDRequest) (*metadata.ArtistMBIDResponse, error) {
	a, _, err := loadArtist(in.Name, "")
	if a == nil || err != nil {
		return nil, err
	}
	m := cleanMBID(a.MBID)
	if m == "" {
		return nil, nil
	}
	return &metadata.ArtistMBIDResponse{MBID: m}, nil
}

func (p *plugin) GetArtistURL(in metadata.ArtistRequest) (*metadata.ArtistURLResponse, error) {
	a, _, err := loadArtist(in.Name, in.MBID)
	if a == nil || err != nil {
		return nil, err
	}
	m := cleanMBID(a.MBID)
	if m == "" {
		return nil, nil
	}
	return &metadata.ArtistURLResponse{URL: "https://musicbrainz.org/artist/" + m}, nil
}

func (p *plugin) GetArtistImages(in metadata.ArtistRequest) (*metadata.ArtistImagesResponse, error) {
	a, _, err := loadArtist(in.Name, in.MBID)
	if a == nil || err != nil {
		return nil, err
	}
	urls := imageURLs(a.Thumbs, "", "thumb")
	if len(urls) == 0 {
		return nil, nil
	}
	resp := &metadata.ArtistImagesResponse{}
	for _, u := range urls {
		resp.Images = append(resp.Images, metadata.ImageInfo{URL: u})
	}
	return resp, nil
}

// ---------- Discos ----------

// loadAlbum busca el album.nfo del disco en la carpeta del artista de
// todas las bibliotecas. useful filtra los candidatos que sirven para lo
// que se ha pedido (texto para GetAlbumInfo, imagen para GetAlbumImages).
func loadAlbum(in metadata.AlbumRequest, useful func(*albumNFO) bool) (*albumCandidate, error) {
	if strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Artist) == "" {
		return nil, nil
	}
	rs, err := roots()
	if err != nil {
		return nil, err
	}
	dirs := findArtistDirs(rs, in.Artist)
	if len(dirs) == 0 {
		logf(lvlDebug, "sin carpeta para el artista %q del disco %q", in.Artist, in.Name)
		return nil, nil
	}
	var cands []albumCandidate
	depth := configMaxDepth()
	for _, d := range dirs {
		cands = append(cands, collectAlbumNFOs(d, depth)...)
	}
	c := matchAlbum(cands, in.Name, in.MBID, useful)
	if c == nil {
		logf(lvlDebug, "ningún album.nfo útil de %v casa con %q", dirs, in.Name)
	}
	return c, nil
}

func hasDescription(a *albumNFO) bool { return albumDescription(a) != "" }

func hasAlbumImage(a *albumNFO) bool { return len(albumImageURLs(a)) > 0 }

func albumImageURLs(a *albumNFO) []string { return imageURLs(a.Thumbs, "", "thumb", "front") }

func (p *plugin) GetAlbumInfo(in metadata.AlbumRequest) (*metadata.AlbumInfoResponse, error) {
	// Solo valen los nfo con texto: sin él no respondemos, y así Navidrome
	// pasa al siguiente agente en vez de quedarse una semana con una ficha
	// vacía.
	c, err := loadAlbum(in, hasDescription)
	if c == nil || err != nil {
		return nil, err
	}
	desc := albumDescription(c.NFO)
	resp := &metadata.AlbumInfoResponse{
		Name:        strings.TrimSpace(c.NFO.Title),
		MBID:        cleanMBID(c.NFO.MBID),
		Description: desc,
	}
	if resp.Name == "" {
		resp.Name = in.Name
	}
	switch {
	case resp.MBID != "":
		resp.URL = "https://musicbrainz.org/release/" + resp.MBID
	case cleanMBID(c.NFO.ReleaseGroupID) != "":
		resp.URL = "https://musicbrainz.org/release-group/" + cleanMBID(c.NFO.ReleaseGroupID)
	}
	return resp, nil
}

func (p *plugin) GetAlbumImages(in metadata.AlbumRequest) (*metadata.AlbumImagesResponse, error) {
	c, err := loadAlbum(in, hasAlbumImage)
	if c == nil || err != nil {
		return nil, err
	}
	urls := albumImageURLs(c.NFO)
	resp := &metadata.AlbumImagesResponse{}
	for _, u := range urls {
		resp.Images = append(resp.Images, metadata.ImageInfo{URL: u})
	}
	return resp, nil
}
