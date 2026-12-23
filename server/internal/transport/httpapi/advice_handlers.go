package httpapi

import (
	"net/http"

	"protoflix/server/internal/advice"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// adviceAPI serves the titles one account advises to another.
type adviceAPI struct {
	*authAPI
	svc *advice.Service
}

func (a *adviceAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/me/advice", a.authed(a.handleList))
	mux.HandleFunc("POST /api/v1/me/advice", a.authed(a.handleSend))
	mux.HandleFunc("GET /api/v1/me/advice/people", a.authed(a.handlePeople))
	mux.HandleFunc("DELETE /api/v1/me/advice/{adviceId}", a.authed(a.handleDismiss))
}

func (a *adviceAPI) handleList(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	list, err := a.svc.Received(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *adviceAPI) handlePeople(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var item *id.ID
	if v := r.URL.Query().Get("item_id"); v != "" {
		i, err := id.Decode(id.Item, v)
		if err != nil {
			writeProblem(w, r, badRequest("item_id: not an item id"))
			return
		}
		item = &i
	}
	list, err := a.svc.People(r.Context(), p, item)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *adviceAPI) handleSend(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		ItemID string `json:"item_id"`
		To     string `json:"to"`
		Note   string `json:"note"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	item, err := id.Decode(id.Item, in.ItemID)
	if err != nil {
		writeProblem(w, r, notFoundProblem())
		return
	}
	to, err := id.Decode(id.Account, in.To)
	if err != nil {
		writeProblem(w, r, notFoundProblem())
		return
	}
	if err := a.svc.Send(r.Context(), p, to, item, in.Note); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *adviceAPI) handleDismiss(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	adv, ok := pathID(w, r, "adviceId", id.Advice)
	if !ok {
		return
	}
	if err := a.svc.Dismiss(r.Context(), p, adv); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
