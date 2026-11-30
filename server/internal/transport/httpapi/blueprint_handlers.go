package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/blueprint/review"
	"protoflix/server/internal/blueprint/studio"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/modules/store"
)

// The editor of described modules (ADR 0038, lot 5): drafts, the check shown as one
// writes, trials, and the package the module store installs. For an administrator
// only, as everything that touches modules.
type blueprintAPI struct {
	*modulesAPI
	studio *studio.Studio
	store  *store.Store // nil: a draft can be exported, not installed here
}

// maxDraftBody: a draft is a manifest and a graph of 1 MiB at most, with room.
const maxDraftBody = 3 << 20

func (a *blueprintAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/blueprints/cards", a.authed(a.admin(a.handleCards)))
	mux.HandleFunc("POST /api/v1/admin/blueprints/check", a.authed(a.admin(a.handleCheck)))
	mux.HandleFunc("POST /api/v1/admin/blueprints/trial", a.authed(a.admin(a.handleTrial)))
	mux.HandleFunc("GET /api/v1/admin/blueprints/drafts", a.authed(a.admin(a.handleDrafts)))
	mux.HandleFunc("GET /api/v1/admin/blueprints/examples", a.authed(a.admin(a.handleExamples)))
	mux.HandleFunc("POST /api/v1/admin/blueprints/drafts/{draftId}/start", a.authed(a.admin(a.handleStart)))
	mux.HandleFunc("GET /api/v1/admin/blueprints/drafts/{draftId}", a.authed(a.admin(a.handleDraft)))
	mux.HandleFunc("PUT /api/v1/admin/blueprints/drafts/{draftId}", a.authed(a.admin(a.handlePutDraft)))
	mux.HandleFunc("DELETE /api/v1/admin/blueprints/drafts/{draftId}", a.authed(a.admin(a.handleDeleteDraft)))
	mux.HandleFunc("GET /api/v1/admin/blueprints/drafts/{draftId}/package", a.authed(a.admin(a.handlePackage)))
	mux.HandleFunc("POST /api/v1/admin/blueprints/drafts/{draftId}/stage", a.authed(a.admin(a.handleStage)))
	mux.HandleFunc("POST /api/v1/admin/blueprints/drafts/{draftId}/review", a.authed(a.admin(a.handleReview)))
	mux.HandleFunc("GET /api/v1/admin/blueprints/drafts/{draftId}/assets", a.authed(a.admin(a.handleAssets)))
	mux.HandleFunc("GET /api/v1/admin/blueprints/drafts/{draftId}/assets/{name}", a.authed(a.admin(a.handleAsset)))
	mux.HandleFunc("PUT /api/v1/admin/blueprints/drafts/{draftId}/assets/{name}", a.authed(a.admin(a.handlePutAsset)))
	mux.HandleFunc("DELETE /api/v1/admin/blueprints/drafts/{draftId}/assets/{name}", a.authed(a.admin(a.handleDeleteAsset)))
}

// decodeLarge reads one JSON object of up to maxDraftBody, strictly.
func decodeLarge(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxDraftBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeProblem(w, r, badRequest("invalid JSON body: "+jsonErrorDetail(err)))
		return false
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		writeProblem(w, r, badRequest("a single JSON object is expected"))
		return false
	}
	return true
}

func (a *blueprintAPI) handleCards(w http.ResponseWriter, _ *http.Request, _ identity.Principal) {
	writeJSON(w, http.StatusOK, map[string]any{"format": blueprint.Format, "cards": blueprint.Cards(), "widgets": blueprint.Widgets()})
}

func (a *blueprintAPI) handleCheck(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	var in struct {
		Manifest json.RawMessage `json:"manifest"`
		Graph    json.RawMessage `json:"graph"`
		Draft    string          `json:"draft,omitempty"`
	}
	if !decodeLarge(w, r, &in) {
		return
	}
	files := ""
	if _, err := a.studio.Get(in.Draft); err == nil {
		files = a.studio.FilesDir(in.Draft)
	}
	writeJSON(w, http.StatusOK, studio.Check(in.Manifest, in.Graph, files))
}

func (a *blueprintAPI) handleTrial(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	var in struct {
		studio.TrialRequest
		Draft string `json:"draft"`
	}
	if !decodeLarge(w, r, &in) {
		return
	}
	if _, err := a.studio.Get(in.Draft); err != nil {
		a.writeError(w, r, draftError(err))
		return
	}
	// The trial's own time: the engine's budgets apply inside.
	ctx, cancel := context.WithTimeout(r.Context(), 45*time.Second)
	defer cancel()
	res, err := studio.Trial(ctx, in.TrialRequest, a.studio.TrialDir(in.Draft), studio.Files{Dir: a.studio.FilesDir(in.Draft),
		AssetURL: func(name string) string { return assetPath(in.Draft, name) }})
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, res)
}

func draftError(err error) error {
	if errors.Is(err, studio.ErrNotFound) {
		return &studio.Error{Code: "not_found", Message: "no such draft", Status: http.StatusNotFound}
	}
	return err
}

func (a *blueprintAPI) handleDrafts(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	list, err := a.studio.List()
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"drafts": list, "can_install": a.store != nil})
}

// installedKey names an installed module offered as a starting point.
const installedKey = "module:"

func (a *blueprintAPI) handleExamples(w http.ResponseWriter, _ *http.Request, _ identity.Principal) {
	// The modules installed here and made without code start a draft as well.
	installed := []studio.Example{}
	if a.store != nil {
		for _, m := range a.store.DescribedModules() {
			manifest, graph, _, err := studio.ReadModuleFiles(m.Dir)
			if err != nil {
				continue
			}
			screen, placement := studio.FirstScreen(manifest, graph)
			installed = append(installed, studio.Example{Key: installedKey + m.ID, Name: m.Name, Description: m.Description, Cards: studio.CountCards(graph), Screen: screen, Placement: placement})
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"examples": studio.Examples(), "installed": installed})
}

// handleStart makes a new draft from an example, its images included.
func (a *blueprintAPI) handleStart(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	var in struct {
		Example string `json:"example"`
		Name    string `json:"name"`
	}
	if !decodeLarge(w, r, &in) {
		return
	}
	var d studio.Draft
	var err error
	if id, ok := strings.CutPrefix(in.Example, installedKey); ok {
		d, err = a.startFromInstalled(r.PathValue("draftId"), in.Name, id)
	} else {
		d, err = a.studio.Start(r.PathValue("draftId"), in.Name, in.Example)
	}
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, d)
}

// startFromInstalled copies an installed module made without code into a new
// draft: its manifest under the draft's id, its graph and its images.
func (a *blueprintAPI) startFromInstalled(draft, name, id string) (studio.Draft, error) {
	if a.store == nil {
		return studio.Draft{}, &studio.Error{Code: "invalid", Message: "no such module", Status: http.StatusBadRequest}
	}
	for _, m := range a.store.DescribedModules() {
		if m.ID != id {
			continue
		}
		manifest, graph, assets, err := studio.ReadModuleFiles(m.Dir)
		if err != nil {
			return studio.Draft{}, err
		}
		return a.studio.StartFrom(draft, name, manifest, graph, assets)
	}
	return studio.Draft{}, &studio.Error{Code: "invalid", Message: "no such module", Status: http.StatusBadRequest}
}

func (a *blueprintAPI) handleDraft(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	d, err := a.studio.Get(r.PathValue("draftId"))
	if err != nil {
		a.writeError(w, r, draftError(err))
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (a *blueprintAPI) handlePutDraft(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	var in struct {
		Manifest json.RawMessage `json:"manifest"`
		Graph    json.RawMessage `json:"graph"`
	}
	if !decodeLarge(w, r, &in) {
		return
	}
	d, err := a.studio.Put(studio.Draft{ID: r.PathValue("draftId"), Manifest: in.Manifest, Graph: in.Graph})
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, d)
}

func (a *blueprintAPI) handleDeleteDraft(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	if err := a.studio.Delete(r.PathValue("draftId")); err != nil {
		a.writeError(w, r, draftError(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// pack makes the module file of a draft.
func (a *blueprintAPI) pack(w http.ResponseWriter, r *http.Request) (string, *bytes.Buffer, bool) {
	id := r.PathValue("draftId")
	d, err := a.studio.Get(id)
	if err != nil {
		a.writeError(w, r, draftError(err))
		return "", nil, false
	}
	var buf bytes.Buffer
	if err := studio.Package(d.Manifest, d.Graph, a.studio.FilesDir(id), &buf); err != nil {
		a.writeError(w, r, err)
		return "", nil, false
	}
	return id, &buf, true
}

func (a *blueprintAPI) handlePackage(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	id, buf, ok := a.pack(w, r)
	if !ok {
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", `attachment; filename="`+id+`.pfmod"`)
	_, _ = w.Write(buf.Bytes())
}

// handleStage gives the draft to the module store as an unsigned file: the
// administrator then confirms its installation as for any file (ADR 0024).
func (a *blueprintAPI) handleStage(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	if a.store == nil {
		writeProblem(w, r, notFoundProblem())
		return
	}
	_, buf, ok := a.pack(w, r)
	if !ok {
		return
	}
	o, err := a.store.StageFile(buf)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, o)
}

func assetPath(draft, name string) string {
	return "/api/v1/admin/blueprints/drafts/" + url.PathEscape(draft) + "/assets/" + url.PathEscape(name)
}

func assetError(err error) error {
	if errors.Is(err, studio.ErrNoAsset) {
		return &studio.Error{Code: "not_found", Message: "no such image", Status: http.StatusNotFound}
	}
	return draftError(err)
}

func (a *blueprintAPI) handleAssets(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	list, err := a.studio.Assets(r.PathValue("draftId"))
	if err != nil {
		a.writeError(w, r, draftError(err))
		return
	}
	type item struct {
		studio.Asset
		URL string `json:"url"`
	}
	out := make([]item, len(list))
	for i, x := range list {
		out[i] = item{x, assetPath(r.PathValue("draftId"), x.Name)}
	}
	writeJSON(w, http.StatusOK, map[string]any{"assets": out})
}

func (a *blueprintAPI) handleAsset(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	b, kind, err := a.studio.GetAsset(r.PathValue("draftId"), r.PathValue("name"))
	if err != nil {
		a.writeError(w, r, assetError(err))
		return
	}
	w.Header().Set("Content-Type", kind)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Cache-Control", "private, no-cache")
	_, _ = w.Write(b)
}

func (a *blueprintAPI) handlePutAsset(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	if r.Header.Get("Content-Type") != "application/octet-stream" {
		writeProblem(w, r, badRequest("Content-Type: application/octet-stream expected"))
		return
	}
	if err := a.studio.PutAsset(r.PathValue("draftId"), r.PathValue("name"), http.MaxBytesReader(w, r.Body, 1<<20)); err != nil {
		a.writeError(w, r, assetError(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *blueprintAPI) handleDeleteAsset(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	if err := a.studio.DeleteAsset(r.PathValue("draftId"), r.PathValue("name")); err != nil {
		a.writeError(w, r, assetError(err))
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleReview runs the automatic review of the community catalogue on a draft,
// as its package would be submitted, and gives the reviewer's sheet with it.
func (a *blueprintAPI) handleReview(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	id := r.PathValue("draftId")
	d, err := a.studio.Get(id)
	if err != nil {
		a.writeError(w, r, draftError(err))
		return
	}
	var buf bytes.Buffer
	var rep *review.Report
	if err := studio.Package(d.Manifest, d.Graph, a.studio.FilesDir(id), &buf); err != nil {
		var se *studio.Error
		if !errors.As(err, &se) {
			a.writeError(w, r, err)
			return
		}
		rep = &review.Report{Findings: []review.Finding{{Rule: "package", Level: review.Block, Message: se.Message}}}
	} else if rep, err = review.Archive(r.Context(), &buf, review.Options{}); err != nil {
		a.writeError(w, r, err)
		return
	}
	var sheet bytes.Buffer
	_ = review.Markdown(rep, &sheet)
	writeJSON(w, http.StatusOK, map[string]any{"report": rep, "sheet": sheet.String()})
}
