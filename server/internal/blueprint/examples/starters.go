package examples

import (
	"embed"
	"io/fs"
	"path"

	"protoflix/server/internal/blueprint/build"
)

// The examples an author may start from in the editor (ADR 0038): the manifests
// and images of api/blueprints/examples, carried in the server (a test keeps them
// the same), and the graphs these functions build.
//
//go:embed starters
var startersFS embed.FS

var starters = []struct {
	key   string
	graph func() *build.B
}{
	{"rss-accueil", RSS},
	{"exemple-surfaces", Surfaces},
	{"recherche-torznab", Torznab},
	{"client-transmission", Transmission},
	{"client-qbittorrent", QBittorrent},
	{"debrid-megadebrid", MegaDebrid},
	{"sous-titres-opensubtitles", OpenSubtitles},
	{"fiches-tmdb", TMDB},
	{"routes-telechargements", Downloads},
	{"albums-musicbrainz", MusicBrainz},
	{"tv-iptv", IPTV},
	{"tv-freebox", Freebox},
}

// StarterKeys lists the examples, in the order the editor offers them.
func StarterKeys() []string {
	out := make([]string, len(starters))
	for i, s := range starters {
		out[i] = s.key
	}
	return out
}

// Starter gives an example's manifest, graph and images (by file name).
func Starter(key string) (manifest, graph []byte, assets map[string][]byte, ok bool) {
	for _, s := range starters {
		if s.key != key {
			continue
		}
		manifest, err := startersFS.ReadFile(path.Join("starters", key, "manifest.json"))
		if err != nil {
			return nil, nil, nil, false
		}
		assets = map[string][]byte{}
		entries, _ := fs.ReadDir(startersFS, path.Join("starters", key, "assets"))
		for _, e := range entries {
			if b, err := startersFS.ReadFile(path.Join("starters", key, "assets", e.Name())); err == nil {
				assets[e.Name()] = b
			}
		}
		return manifest, s.graph().JSON(), assets, true
	}
	return nil, nil, nil, false
}
