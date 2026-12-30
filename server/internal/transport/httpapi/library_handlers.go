package httpapi

import (
	"net/http"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/id"
)

// headerConfirmDelete must carry the public ID of the library or source
// being deleted: a deletion is never one accidental click away.
const headerConfirmDelete = "X-Confirm-Delete"

type libraryAPI struct {
	*authAPI
	svc *library.Service
}

func (a *libraryAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/libraries", a.authed(a.handleList))
	mux.HandleFunc("POST /api/v1/libraries", a.authed(a.handleCreate))
	mux.HandleFunc("POST /api/v1/libraries/test-path", a.authed(a.handleTestPath))
	mux.HandleFunc("GET /api/v1/libraries/browse", a.authed(a.handleBrowse))
	mux.HandleFunc("POST /api/v1/libraries/folders", a.authed(a.handleMakeFolder))
	mux.HandleFunc("DELETE /api/v1/libraries/folders", a.authed(a.handleRemoveFolder))
	mux.HandleFunc("GET /api/v1/libraries/{libraryId}", a.authed(a.handleGet))
	mux.HandleFunc("PATCH /api/v1/libraries/{libraryId}", a.authed(a.handleRename))
	mux.HandleFunc("DELETE /api/v1/libraries/{libraryId}", a.authed(a.handleDelete))
	mux.HandleFunc("POST /api/v1/libraries/{libraryId}/sources", a.authed(a.handleAddSource))
	mux.HandleFunc("DELETE /api/v1/libraries/{libraryId}/sources/{sourceId}", a.authed(a.handleRemoveSource))
	mux.HandleFunc("POST /api/v1/libraries/{libraryId}/scan", a.authed(a.handleScan))
}

// views converts libraries for p; admins get sources and file statistics.
func (a *libraryAPI) views(r *http.Request, p identity.Principal, libs ...library.Library) ([]library.View, error) {
	out := make([]library.View, len(libs))
	counts, err := a.svc.ItemCounts(r.Context(), catalog.AgeLimitValue(string(p.Policy.AgeLimit)))
	if err != nil {
		return nil, err
	}
	if !p.IsAdmin() {
		for i, l := range libs {
			out[i] = library.PublicView(l, counts[l.ID])
		}
		return out, nil
	}
	stats, err := a.svc.Stats(r.Context())
	if err != nil {
		return nil, err
	}
	for i, l := range libs {
		out[i] = library.AdminView(l, stats[l.ID], counts[l.ID])
	}
	return out, nil
}

func (a *libraryAPI) writeOne(w http.ResponseWriter, r *http.Request, p identity.Principal, status int, l library.Library) {
	v, err := a.views(r, p, l)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, status, v[0])
}

func (a *libraryAPI) handleScan(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	libID, ok := pathID(w, r, "libraryId", id.Library)
	if !ok {
		return
	}
	var in struct {
		Kind  string `json:"kind"`
		Force bool   `json:"force"`
	}
	if r.ContentLength != 0 && !decodeJSON(w, r, &in) {
		return
	}
	if in.Kind != "" && in.Kind != "full" && in.Kind != "incremental" {
		writeProblem(w, r, badRequest(`kind: expected "full" or "incremental"`))
		return
	}
	jobIDs, err := a.svc.RequestScan(r.Context(), p, libID, in.Kind == "full", in.Force)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"job_ids": jobIDs})
}

func (a *libraryAPI) handleList(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	libs, err := a.svc.List(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out, err := a.views(r, p, libs...)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *libraryAPI) handleGet(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	libID, ok := pathID(w, r, "libraryId", id.Library)
	if !ok {
		return
	}
	l, err := a.svc.Get(r.Context(), p, libID)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.writeOne(w, r, p, http.StatusOK, l)
}

func (a *libraryAPI) handleCreate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Name  string       `json:"name"`
		Kind  library.Kind `json:"kind"`
		Paths []string     `json:"paths"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	l, err := a.svc.Create(r.Context(), p, in.Name, in.Kind, in.Paths)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.writeOne(w, r, p, http.StatusCreated, l)
}

func (a *libraryAPI) handleBrowse(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	l, err := a.svc.Browse(r.Context(), p, r.URL.Query().Get("path"))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, l)
}

func (a *libraryAPI) handleMakeFolder(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Parent string `json:"parent"`
		Name   string `json:"name"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	path, err := a.svc.MakeFolder(r.Context(), p, in.Parent, in.Name)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"path": path})
}

func (a *libraryAPI) handleRemoveFolder(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if err := a.svc.RemoveFolder(r.Context(), p, r.URL.Query().Get("path")); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *libraryAPI) handleTestPath(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Path string `json:"path"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	pc, err := a.svc.TestPath(r.Context(), p, in.Path)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := map[string]any{"path": pc.Path, "usable": pc.Problem == "", "problem": nil,
		"state": pc.Check.State, "entries_sampled": pc.Check.Sampled, "filesystem": pc.Check.Filesystem.Kind.String()}
	if pc.Problem != "" {
		out["problem"] = pc.Problem
		out["problem_code"] = pc.ProblemCode
	}
	out["write_problem"] = nil
	if pc.Write.Problem != "" {
		out["write_problem"] = pc.Write.Problem
		out["write_docker"], out["write_account"] = pc.Write.Docker, pc.Write.Account
		if pc.Write.Fix != "" {
			out["write_fix"] = pc.Write.Fix
		}
	}
	if pc.Check.State == "" { // refused before probing
		out["state"], out["filesystem"] = nil, nil
	}
	if pc.Check.Filesystem.Name != "" {
		out["filesystem"] = pc.Check.Filesystem.Kind.String() + " (" + pc.Check.Filesystem.Name + ")"
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *libraryAPI) handleRename(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	libID, ok := pathID(w, r, "libraryId", id.Library)
	if !ok {
		return
	}
	var in struct {
		Name             *string `json:"name"`
		AcceptsDownloads *bool   `json:"accepts_downloads"`
		PreviewsEnabled  *bool   `json:"previews_enabled"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	var (
		l   library.Library
		err error
	)
	if in.Name != nil || (in.AcceptsDownloads == nil && in.PreviewsEnabled == nil) {
		name := ""
		if in.Name != nil {
			name = *in.Name
		}
		l, err = a.svc.Rename(r.Context(), p, libID, name) // nothing asked: refused as an empty name
	}
	if err == nil && in.AcceptsDownloads != nil {
		l, err = a.svc.SetAcceptsDownloads(r.Context(), p, libID, *in.AcceptsDownloads)
	}
	if err == nil && in.PreviewsEnabled != nil {
		l, err = a.svc.SetPreviewsEnabled(r.Context(), p, libID, *in.PreviewsEnabled)
	}
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.writeOne(w, r, p, http.StatusOK, l)
}

func (a *libraryAPI) handleDelete(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	libID, ok := pathID(w, r, "libraryId", id.Library)
	if !ok {
		return
	}
	if err := a.svc.Delete(r.Context(), p, libID, r.Header.Get(headerConfirmDelete)); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *libraryAPI) handleAddSource(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	libID, ok := pathID(w, r, "libraryId", id.Library)
	if !ok {
		return
	}
	var in struct {
		Path string `json:"path"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if _, err := a.svc.AddSource(r.Context(), p, libID, in.Path); err != nil {
		a.writeError(w, r, err)
		return
	}
	l, err := a.svc.Get(r.Context(), p, libID)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.writeOne(w, r, p, http.StatusCreated, l)
}

func (a *libraryAPI) handleRemoveSource(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	libID, ok := pathID(w, r, "libraryId", id.Library)
	if !ok {
		return
	}
	srcID, ok := pathID(w, r, "sourceId", id.Source)
	if !ok {
		return
	}
	if err := a.svc.RemoveSource(r.Context(), p, libID, srcID, r.Header.Get(headerConfirmDelete)); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
