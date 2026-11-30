package httpapi

import (
	"net/http"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/subtitles"
)

// Subtitles fetched through a module (ADR 0024, lot 8), kept outside the libraries.
type subtitlesAPI struct {
	*authAPI
	svc *subtitles.Service
}

func (a *subtitlesAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/items/{itemId}/subtitles/search", a.authed(a.handleSearch))
	mux.HandleFunc("POST /api/v1/items/{itemId}/subtitles", a.authed(a.handleSave))
	mux.HandleFunc("DELETE /api/v1/items/{itemId}/subtitles/{trackId}", a.authed(a.handleRemove))
}

// versionOf reads an optional version id; false when it was given and is wrong.
func versionOf(w http.ResponseWriter, r *http.Request, raw string) (*id.ID, bool) {
	if raw == "" {
		return nil, true
	}
	v, err := id.Decode(id.Version, raw)
	if err != nil {
		writeProblem(w, r, badRequest("version_id: malformed"))
		return nil, false
	}
	return &v, true
}

func (a *subtitlesAPI) handleSearch(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	itemID, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	var in struct {
		VersionID string   `json:"version_id"`
		Languages []string `json:"languages"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	version, ok := versionOf(w, r, in.VersionID)
	if !ok {
		return
	}
	out, err := a.svc.Search(r.Context(), p, itemID, version, in.Languages)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *subtitlesAPI) handleSave(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	itemID, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	var in struct {
		VersionID       string `json:"version_id"`
		ResultID        string `json:"result_id"`
		Language        string `json:"language"`
		HearingImpaired bool   `json:"hearing_impaired"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	version, ok := versionOf(w, r, in.VersionID)
	if !ok {
		return
	}
	track, err := a.svc.Save(r.Context(), p, itemID, version, in.ResultID, in.Language, in.HearingImpaired)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, track)
}

func (a *subtitlesAPI) handleRemove(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	itemID, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	version, ok := versionOf(w, r, r.URL.Query().Get("version_id"))
	if !ok {
		return
	}
	if err := a.svc.Remove(r.Context(), p, itemID, version, r.PathValue("trackId")); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
