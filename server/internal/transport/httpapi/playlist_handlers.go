package httpapi

import (
	"net/http"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

func (a *catalogAPI) registerPlaylists(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/music/playlists", a.authed(a.handlePlaylists))
	mux.HandleFunc("POST /api/v1/music/playlists", a.authed(a.handleCreatePlaylist))
	mux.HandleFunc("GET /api/v1/music/playlists/{playlistId}", a.authed(a.handlePlaylist))
	mux.HandleFunc("PATCH /api/v1/music/playlists/{playlistId}", a.authed(a.handleRenamePlaylist))
	mux.HandleFunc("DELETE /api/v1/music/playlists/{playlistId}", a.authed(a.handleDeletePlaylist))
	mux.HandleFunc("POST /api/v1/music/playlists/{playlistId}/tracks", a.authed(a.handleAddToPlaylist))
	mux.HandleFunc("PUT /api/v1/music/playlists/{playlistId}/tracks", a.authed(a.handleOrderPlaylist))
	mux.HandleFunc("DELETE /api/v1/music/playlists/{playlistId}/tracks/{entryId}", a.authed(a.handleRemoveFromPlaylist))
}

func (a *catalogAPI) handlePlaylists(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	list, err := a.svc.Playlists(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *catalogAPI) handleCreatePlaylist(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Name string `json:"name"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	d, err := a.svc.CreatePlaylist(r.Context(), p, in.Name)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, d)
}

func (a *catalogAPI) handlePlaylist(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	pid, ok := pathID(w, r, "playlistId", id.Playlist)
	if !ok {
		return
	}
	d, err := a.svc.PlaylistOf(r.Context(), p, pid)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (a *catalogAPI) handleRenamePlaylist(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	pid, ok := pathID(w, r, "playlistId", id.Playlist)
	if !ok {
		return
	}
	var in struct {
		Name string `json:"name"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	d, err := a.svc.RenamePlaylist(r.Context(), p, pid, in.Name)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (a *catalogAPI) handleDeletePlaylist(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	pid, ok := pathID(w, r, "playlistId", id.Playlist)
	if !ok {
		return
	}
	if err := a.svc.DeletePlaylist(r.Context(), p, pid); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func decodeIDs(w http.ResponseWriter, r *http.Request, prefix id.Prefix, field string, raw []string) ([]id.ID, bool) {
	out := make([]id.ID, len(raw))
	for i, s := range raw {
		v, err := id.Decode(prefix, s)
		if err != nil {
			writeProblem(w, r, badRequest(field+": invalid id"))
			return nil, false
		}
		out[i] = v
	}
	return out, true
}

func (a *catalogAPI) handleAddToPlaylist(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	pid, ok := pathID(w, r, "playlistId", id.Playlist)
	if !ok {
		return
	}
	var in struct {
		TrackIDs []string `json:"track_ids"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	tracks, ok := decodeIDs(w, r, id.Item, "track_ids", in.TrackIDs)
	if !ok {
		return
	}
	d, err := a.svc.AddToPlaylist(r.Context(), p, pid, tracks)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (a *catalogAPI) handleOrderPlaylist(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	pid, ok := pathID(w, r, "playlistId", id.Playlist)
	if !ok {
		return
	}
	var in struct {
		EntryIDs []string `json:"entry_ids"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	entries, ok := decodeIDs(w, r, id.PlaylistEntry, "entry_ids", in.EntryIDs)
	if !ok {
		return
	}
	d, err := a.svc.OrderPlaylist(r.Context(), p, pid, entries)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (a *catalogAPI) handleRemoveFromPlaylist(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	pid, ok := pathID(w, r, "playlistId", id.Playlist)
	if !ok {
		return
	}
	entry, ok := pathID(w, r, "entryId", id.PlaylistEntry)
	if !ok {
		return
	}
	d, err := a.svc.RemoveFromPlaylist(r.Context(), p, pid, entry)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}
