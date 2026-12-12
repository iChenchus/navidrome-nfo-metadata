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
		if e.LibraryID > 0 {
			out[int32(e.LibraryID)] = strings.Trim(e.Subpath, "/")
		}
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

func loadArtist(name string) (*artistNFO, string, error) {
	rs, err := roots()
	if err != nil {
		return nil, "", err
	}
	dir, ok := findArtistDir(rs, name)
	if !ok {
		logf(lvlDebug, "sin carpeta para el artista %q", name)
		return nil, "", nil
	}
	p, ok := findFile(dir, "artist.nfo")
	if !ok {
		logf(lvlDebug, "la carpeta %s no tiene artist.nfo", dir)
		return nil, "", nil
	}
	a, err := readArtistNFO(p)
	if err != nil {
		logf(lvlWarn, "artist.nfo ilegible: %v", err)
		return nil, "", nil
	}
	return a, p, nil
}

func (p *plugin) GetArtistBiography(in metadata.ArtistRequest) (*metadata.ArtistBiographyResponse, error) {
	a, path, err := loadArtist(in.Name)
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
	a, _, err := loadArtist(in.Name)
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
	a, _, err := loadArtist(in.Name)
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
	a, _, err := loadArtist(in.Name)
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

func loadAlbum(in metadata.AlbumRequest) (*albumCandidate, error) {
	if strings.TrimSpace(in.Name) == "" || strings.TrimSpace(in.Artist) == "" {
		return nil, nil
	}
	rs, err := roots()
	if err != nil {
		return nil, err
	}
	dir, ok := findArtistDir(rs, in.Artist)
	if !ok {
		logf(lvlDebug, "sin carpeta para el artista %q del disco %q", in.Artist, in.Name)
		return nil, nil
	}
	c := matchAlbum(collectAlbumNFOs(dir, configMaxDepth()), in.Name, in.MBID)
	if c == nil {
		logf(lvlDebug, "ningún album.nfo de %s casa con %q", dir, in.Name)
	}
	return c, nil
}

func (p *plugin) GetAlbumInfo(in metadata.AlbumRequest) (*metadata.AlbumInfoResponse, error) {
	c, err := loadAlbum(in)
	if c == nil || err != nil {
		return nil, err
	}
	desc := albumDescription(c.NFO)
	if desc == "" {
		// Sin texto no respondemos: así Navidrome pasa al siguiente agente
		// en vez de quedarse con una ficha vacía durante una semana.
		logf(lvlDebug, "%s no trae <review> ni <outline>", c.Path)
		return nil, nil
	}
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
	c, err := loadAlbum(in)
	if c == nil || err != nil {
		return nil, err
	}
	urls := imageURLs(c.NFO.Thumbs, "", "thumb", "front")
	if len(urls) == 0 {
		return nil, nil
	}
	resp := &metadata.AlbumImagesResponse{}
	for _, u := range urls {
		resp.Images = append(resp.Images, metadata.ImageInfo{URL: u})
	}
	return resp, nil
}
