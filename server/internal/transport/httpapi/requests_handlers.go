package httpapi

import (
	"errors"
	"net/http"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/requests"
)

// requestsAPI serves the titles asked to the administrators (ADR 0071).
type requestsAPI struct {
	*authAPI
	svc   *requests.Service
	cache *catalog.ArtworkCache
}

func (a *requestsAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/me/requests", a.authed(a.handleMine))
	mux.HandleFunc("POST /api/v1/me/requests", a.authed(a.handleAsk))
	mux.HandleFunc("DELETE /api/v1/me/requests/{askId}", a.authed(a.handleWithdraw))
	mux.HandleFunc("GET /api/v1/me/requests/search", a.authed(a.handleSearch))
	mux.HandleFunc("GET /api/v1/me/requests/titles/{titleId}", a.authed(a.handleTitle))
	mux.HandleFunc("GET /api/v1/me/requests/titles/{titleId}/poster", a.authed(a.handlePoster))
	mux.HandleFunc("GET /api/v1/admin/requests", a.authed(adminOnly(a.handleAll)))
	mux.HandleFunc("PATCH /api/v1/admin/requests/{requestId}", a.authed(adminOnly(a.handleDecide)))
}

func (a *requestsAPI) handleMine(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	list, err := a.svc.Mine(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (a *requestsAPI) handleAsk(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in requests.Input
	if !decodeJSON(w, r, &in) {
		return
	}
	v, err := a.svc.Ask(r.Context(), p, in)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *requestsAPI) handleWithdraw(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	ask, ok := pathID(w, r, "askId", id.Ask)
	if !ok {
		return
	}
	if err := a.svc.Withdraw(r.Context(), p, ask); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *requestsAPI) handleSearch(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	list, err := a.svc.Search(r.Context(), p, r.URL.Query().Get("q"))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *requestsAPI) handleTitle(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	t, err := a.svc.Title(r.Context(), p, r.PathValue("titleId"))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, t)
}

func (a *requestsAPI) handlePoster(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	width, valid := catalog.ParseWidth(r.URL.Query().Get("w"))
	if !valid {
		writeProblem(w, r, badRequest("w: 360, 720, 1440 or 2880"))
		return
	}
	path, err := a.svc.Poster(r.Context(), p, r.PathValue("titleId"))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	img, err := a.cache.Preview(r.Context(), "tmdb", path, "poster", width)
	if err != nil {
		if ce := CodedError(nil); !errors.As(err, &ce) && r.Context().Err() == nil {
			err = requests.ErrSourceFails // what the source said may hold a key
		}
		a.writeError(w, r, err)
		return
	}
	(&catalogAPI{authAPI: a.authAPI}).serveImage(w, r, img)
}

func (a *requestsAPI) handleAll(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	list, err := a.svc.All(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": list})
}

func (a *requestsAPI) handleDecide(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	req, ok := pathID(w, r, "requestId", id.Request)
	if !ok {
		return
	}
	var in struct {
		State  requests.State `json:"state"`
		Reason string         `json:"reason"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	v, err := a.svc.Decide(r.Context(), p, req, in.State, in.Reason)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}
