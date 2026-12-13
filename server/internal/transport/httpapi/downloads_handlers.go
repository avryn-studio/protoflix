package httpapi

import (
	"net/http"
	"os"

	"protoflix/server/internal/catalog"

	"protoflix/server/internal/downloads"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/indexsearch"
	"protoflix/server/internal/platform/id"
)

type downloadsAPI struct {
	*authAPI
	svc *downloads.Service
}

func (a *downloadsAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/downloads", a.authed(a.handleList))
	mux.HandleFunc("POST /api/v1/downloads", a.authed(a.handleAdd))
	mux.HandleFunc("PATCH /api/v1/downloads/{downloadId}", a.authed(a.handlePatch))
	mux.HandleFunc("DELETE /api/v1/downloads/{downloadId}", a.authed(a.handleDelete))
	mux.HandleFunc("GET /api/v1/downloads/{downloadId}/image", a.authed(a.handlePicture))
	mux.HandleFunc("POST /api/v1/downloads/search", a.authed(a.handleSearch))
	mux.HandleFunc("GET /api/v1/downloads/space", a.authed(a.handleSpace))
	a.registerUploads(mux)
	mux.HandleFunc("POST /api/v1/downloads/pause-all", a.authed(a.handleAll(true)))
	mux.HandleFunc("POST /api/v1/downloads/resume-all", a.authed(a.handleAll(false)))
	mux.HandleFunc("GET /api/v1/downloads/hosters", a.authed(a.handleHosters))
	mux.HandleFunc("GET /api/v1/admin/downloads/debrid", a.authed(a.handleDebrid))
	mux.HandleFunc("PUT /api/v1/admin/downloads/debrid", a.authed(a.handleRoutes))
	mux.HandleFunc("DELETE /api/v1/admin/downloads/debrid", a.authed(a.handleUnlink))
	mux.HandleFunc("POST /api/v1/admin/downloads/debrid/connect", a.withPassword(a.authed(a.handleConnect)))
}

func (a *downloadsAPI) handleList(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	ds, err := a.svc.List(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a.svc.Views(r.Context(), p, ds))
}

func (a *downloadsAPI) handleSpace(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	out, err := a.svc.Space(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePicture serves the picture of what a download was taken for (its
// guess), from the server's image cache.
func (a *downloadsAPI) handlePicture(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	dID, ok := pathID(w, r, "downloadId", id.Download)
	if !ok {
		return
	}
	width, valid := catalog.ParseWidth(r.URL.Query().Get("w"))
	if !valid {
		writeProblem(w, r, badRequest("w: 360, 720, 1440 or 2880"))
		return
	}
	kind := r.URL.Query().Get("kind")
	if kind != "" && kind != "poster" && kind != "backdrop" {
		writeProblem(w, r, badRequest("kind: poster or backdrop"))
		return
	}
	file, ct, err := a.svc.Picture(r.Context(), p, dID, kind, width)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	f, err := os.Open(file)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	// The guess may change with the name: kept a day, not for ever.
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Cache-Control", "private, max-age=86400")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	http.ServeContent(w, r, "", st.ModTime(), f)
}

func (a *downloadsAPI) handleSearch(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Query string `json:"query"`
		// Files: results that are .torrent files too (a client that knows ref).
		Files bool `json:"files"`
		Page  int  `json:"page"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	out, err := a.svc.Search(r.Context(), p, indexsearch.Ask{Query: in.Query, Page: in.Page}, in.Files)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// maxTorrentBody holds the largest .torrent file, in base64.
const maxTorrentBody = downloads.MaxTorrentFile*4/3 + 64<<10

func (a *downloadsAPI) handleAdd(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Source struct {
			Kind    string `json:"kind"`
			URL     string `json:"url"`
			URI     string `json:"uri"`
			Content []byte `json:"content"`
			Ref     string `json:"ref"`
		} `json:"source"`
		Library     string `json:"destination_library_id"`
		Destination string `json:"destination"`
		Route       string `json:"route"`
	}
	if !decodeJSONUpTo(w, r, &in, maxTorrentBody) {
		return
	}
	private, auto := in.Destination == "private", in.Destination == "auto"
	if in.Destination != "" && !private && !auto {
		writeProblem(w, r, badRequest("destination: private or auto"))
		return
	}
	var libID id.ID
	if !private && !auto {
		var err error
		if libID, err = id.Decode(id.Library, in.Library); err != nil {
			writeProblem(w, r, badRequest("destination_library_id: invalid id"))
			return
		}
	}
	req := downloads.Request{Kind: in.Source.Kind, Source: in.Source.URL, Library: libID, Private: private, Auto: auto, Route: in.Route}
	switch in.Source.Kind {
	case "magnet":
		req.Source = in.Source.URI
	case downloads.KindTorrentFile:
		req.File = in.Source.Content
	case downloads.KindSearchResult:
		req.Source = in.Source.Ref
	}
	d, err := a.svc.Add(r.Context(), p, req)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, a.svc.View(d))
}

func (a *downloadsAPI) handlePatch(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	dID, ok := pathID(w, r, "downloadId", id.Download)
	if !ok {
		return
	}
	var in struct {
		Action string `json:"action"`
		Kind   string `json:"kind"`
		TMDB   string `json:"tmdb"`
		Artist string `json:"artist"`
		Album  string `json:"album"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	var (
		d   downloads.Download
		err error
	)
	switch in.Action {
	case "pause":
		d, err = a.svc.Pause(r.Context(), p, dID)
	case "resume":
		d, err = a.svc.Resume(r.Context(), p, dID)
	case "classify":
		if in.Kind == "music" {
			d, err = a.svc.ClassifyAlbum(r.Context(), p, dID, in.Artist, in.Album)
		} else {
			d, err = a.svc.Classify(r.Context(), p, dID, in.Kind, in.TMDB)
		}
	default:
		writeProblem(w, r, badRequest(`action: "pause", "resume" or "classify"`))
		return
	}
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a.svc.View(d))
}

func (a *downloadsAPI) handleDelete(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	dID, ok := pathID(w, r, "downloadId", id.Download)
	if !ok {
		return
	}
	if err := a.svc.Delete(r.Context(), p, dID); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *downloadsAPI) handleAll(pause bool) func(http.ResponseWriter, *http.Request, identity.Principal) {
	return func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		owner := p.AccountID
		if v := r.URL.Query().Get("account_id"); v != "" {
			o, err := id.Decode(id.Account, v)
			if err != nil {
				writeProblem(w, r, badRequest("account_id: invalid id"))
				return
			}
			owner = o
		}
		var err error
		if pause {
			err = a.svc.PauseAll(r.Context(), p, owner)
		} else {
			err = a.svc.ResumeAll(r.Context(), p, owner)
		}
		if err != nil {
			a.writeError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}

// handleHosters: the debrid provider's file hosts and their state, for the page.
func (a *downloadsAPI) handleHosters(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	writeJSON(w, http.StatusOK, a.svc.Hosters(r.Context()))
}

func (a *downloadsAPI) handleDebrid(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	v, err := a.svc.DebridAccount(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *downloadsAPI) handleRoutes(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Torrents *bool `json:"route_torrents"`
		Hosters  *bool `json:"route_hosters"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	v, err := a.svc.SetRoutes(r.Context(), p, in.Torrents, in.Hosters)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *downloadsAPI) handleUnlink(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if err := a.svc.Unlink(r.Context(), p); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *downloadsAPI) handleConnect(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Provider string `json:"provider"`
		Login    string `json:"login"`
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.Provider != "megadebrid" {
		writeProblem(w, r, badRequest(`provider: "megadebrid"`))
		return
	}
	v, err := a.svc.Connect(r.Context(), p, in.Login, in.Password)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}
