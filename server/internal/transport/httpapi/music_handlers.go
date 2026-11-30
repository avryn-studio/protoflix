package httpapi

import (
	"net/http"
	"strconv"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

func (a *catalogAPI) registerMusic(mux *http.ServeMux) {
	a.registerPlaylists(mux)
	mux.HandleFunc("GET /api/v1/music/albums", a.authed(a.handleAlbums))
	mux.HandleFunc("GET /api/v1/music/albums/{albumId}", a.authed(a.handleAlbum))
	mux.HandleFunc("GET /api/v1/music/albums/{albumId}/cover", a.authed(a.handleAlbumCover))
	mux.HandleFunc("GET /api/v1/music/artists", a.authed(a.handleArtists))
	mux.HandleFunc("GET /api/v1/music/artists/{artistId}", a.authed(a.handleArtist))
	mux.HandleFunc("GET /api/v1/music/recent", a.authed(a.handleRecentMusic))
	mux.HandleFunc("GET /api/v1/music/search", a.authed(a.handleMusicSearch))
}

func (a *catalogAPI) handleAlbums(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	limit, ok := limitOf(w, r)
	if !ok {
		return
	}
	v := r.URL.Query()
	q := catalog.MusicQuery{Sort: v.Get("sort"), Genre: v.Get("genre"), Limit: limit}
	if s := v.Get("artist"); s != "" {
		artist, err := id.Decode(id.Artist, s)
		if err != nil {
			writeProblem(w, r, badRequest("artist: malformed identifier"))
			return
		}
		q.Artist = &artist
	}
	if s := v.Get("library_id"); s != "" {
		lib, err := id.Decode(id.Library, s)
		if err != nil {
			writeProblem(w, r, badRequest("library_id: malformed identifier"))
			return
		}
		q.Library = &lib
	}
	page, err := a.svc.Albums(r.Context(), p, q, v.Get("cursor"))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (a *catalogAPI) handleAlbum(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	album, ok := pathID(w, r, "albumId", id.Item)
	if !ok {
		return
	}
	d, err := a.svc.AlbumOf(r.Context(), p, album)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (a *catalogAPI) handleAlbumCover(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	album, ok := pathID(w, r, "albumId", id.Item)
	if !ok {
		return
	}
	img, err := a.svc.AlbumCover(r.Context(), p, album)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.serveImage(w, r, img)
}

func (a *catalogAPI) handleArtists(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	limit, ok := limitOf(w, r)
	if !ok {
		return
	}
	page, err := a.svc.Artists(r.Context(), p, catalog.MusicQuery{Limit: limit}, r.URL.Query().Get("cursor"))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, page)
}

func (a *catalogAPI) handleArtist(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	artist, ok := pathID(w, r, "artistId", id.Artist)
	if !ok {
		return
	}
	d, err := a.svc.ArtistOf(r.Context(), p, artist)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (a *catalogAPI) handleRecentMusic(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	limit, ok := limitOf(w, r)
	if !ok {
		return
	}
	list, err := a.svc.RecentlyPlayed(r.Context(), p, limit)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *catalogAPI) handleMusicSearch(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	limit, ok := limitOf(w, r)
	if !ok {
		return
	}
	q := r.URL.Query().Get("q")
	if len(q) > 200 {
		writeProblem(w, r, badRequest("q: "+strconv.Itoa(200)+" characters at most"))
		return
	}
	res, err := a.svc.SearchMusic(r.Context(), p, q, limit)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}
