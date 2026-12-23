package httpapi

import (
	"context"
	"encoding/json"
	"net/http"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/subtitles/ai"
)

// translationsAPI translates subtitles with a model (ADR 0069): its settings,
// and the translations of a film, an episode or a season. Administrators only.
type translationsAPI struct {
	*authAPI
	svc  *ai.Service
	mods *modules.Service
}

func (a *translationsAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/subtitle-translation", a.authed(a.admin(a.handleSetup)))
	mux.HandleFunc("PATCH /api/v1/admin/subtitle-translation", a.authed(a.admin(a.handleSet)))
	mux.HandleFunc("POST /api/v1/admin/subtitle-translation/trial", a.authed(a.admin(a.handleTrial)))
	mux.HandleFunc("POST /api/v1/admin/subtitle-translation/purge", a.authed(a.admin(a.handlePurge)))
	mux.HandleFunc("GET /api/v1/items/{itemId}/subtitles/translations", a.authed(a.admin(a.handleList)))
	mux.HandleFunc("POST /api/v1/items/{itemId}/subtitles/translations", a.authed(a.admin(a.handlePrepare)))
	mux.HandleFunc("POST /api/v1/items/{itemId}/subtitles/translations/start", a.authed(a.admin(a.handleStart)))
	mux.HandleFunc("DELETE /api/v1/items/{itemId}/subtitles/translations", a.authed(a.admin(a.handleForget)))
}

func (a *translationsAPI) admin(h func(http.ResponseWriter, *http.Request, identity.Principal)) func(http.ResponseWriter, *http.Request, identity.Principal) {
	return func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		if !p.IsAdmin() {
			writeProblem(w, r, apierror.New(http.StatusForbidden, apierror.CodeForbidden, "administrators only"))
			return
		}
		h(w, r, p)
	}
}

// writeSetup answers with the set-up in force and the settings.
func (a *translationsAPI) writeSetup(w http.ResponseWriter, r *http.Request) {
	v, err := a.mods.Get(r.Context(), ai.ModuleID)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, struct {
		ai.Setup
		Feature modules.Feature `json:"feature"`
	}{a.svc.Setup(), v.Feature()})
}

func (a *translationsAPI) handleSetup(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	a.writeSetup(w, r)
}

func (a *translationsAPI) handleSet(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Enabled  *bool                      `json:"enabled"`
		Settings map[string]json.RawMessage `json:"settings"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	who := p.AccountID
	if _, err := a.mods.Update(r.Context(), ai.ModuleID, in.Enabled, in.Settings, &who); err != nil {
		a.writeError(w, r, err)
		return
	}
	a.writeSetup(w, r)
}

// handleTrial has the model read and translate a line of ours.
func (a *translationsAPI) handleTrial(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	var in struct {
		Language string `json:"language"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	out, err := a.svc.Try(r.Context(), in.Language)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// handlePurge forgets the settings, the keys included.
func (a *translationsAPI) handlePurge(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	who := p.AccountID
	err := a.mods.Purge(r.Context(), ai.ModuleID, r.Header.Get(headerConfirmPurge), &who, func(ctx context.Context) error {
		return a.authAPI.svc.RecordAdminAction(ctx, p, "subtitle_translation.purged", "module", map[string]any{})
	})
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *translationsAPI) handleList(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	itemID, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	out, err := a.svc.View(r.Context(), p, itemID)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *translationsAPI) handlePrepare(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	itemID, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	var in ai.Ask
	if !decodeJSON(w, r, &in) {
		return
	}
	out, err := a.svc.Prepare(r.Context(), p, itemID, in)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, out)
}

// handleStart is the agreement: from here, lines go to the model.
func (a *translationsAPI) handleStart(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	itemID, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	var in struct {
		Destination string `json:"destination"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	out, err := a.svc.Start(r.Context(), p, itemID, in.Destination)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	// What leaves the house, and who said so, is on record.
	_ = a.authAPI.svc.RecordAdminAction(r.Context(), p, "subtitle_translation.started", "item",
		map[string]any{"item": id.Encode(id.Item, itemID), "host": out.Setup.Host, "model": out.Setup.Model})
	writeJSON(w, http.StatusAccepted, out)
}

func (a *translationsAPI) handleForget(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	itemID, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	if err := a.svc.Forget(r.Context(), p, itemID); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
