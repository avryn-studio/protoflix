package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/modules"
)

// metadataSourcesAPI sets the metadata sources (TMDB, MusicBrainz): functions
// of the server with a module's guarantees, off until the administrator says
// yes, hosts shown first, secrets sealed.
type metadataSourcesAPI struct {
	*modulesAPI
	ids []string
}

func (a *metadataSourcesAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/admin/metadata-sources", a.authed(a.admin(a.handleSources)))
	mux.HandleFunc("PATCH /api/v1/admin/metadata-sources/{sourceId}", a.authed(a.admin(a.handleSource)))
	mux.HandleFunc("POST /api/v1/admin/metadata-sources/{sourceId}/purge", a.authed(a.admin(a.handleSourcePurge)))
}

func (a *metadataSourcesAPI) source(w http.ResponseWriter, r *http.Request) (string, bool) {
	v := r.PathValue("sourceId")
	if !slices.Contains(a.ids, v) || !a.svc.IsCore(v) {
		writeProblem(w, r, notFoundProblem())
		return "", false
	}
	return v, true
}

func (a *metadataSourcesAPI) handleSources(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	out := make([]modules.Feature, 0, len(a.ids))
	for _, id := range a.ids {
		f, err := a.svc.Feature(r.Context(), id)
		if modules.Is(err, "not_found") {
			continue
		}
		if err != nil {
			a.writeError(w, r, err)
			return
		}
		out = append(out, f)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out})
}

func (a *metadataSourcesAPI) handleSource(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	sid, ok := a.source(w, r)
	if !ok {
		return
	}
	var in struct {
		Enabled  *bool                      `json:"enabled"`
		Settings map[string]json.RawMessage `json:"settings"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	who := p.AccountID
	v, err := a.svc.Update(r.Context(), sid, in.Enabled, in.Settings, &who)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v.Feature())
}

// handleSourcePurge forgets a disabled source's settings, its key included.
func (a *metadataSourcesAPI) handleSourcePurge(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	sid, ok := a.source(w, r)
	if !ok {
		return
	}
	who := p.AccountID
	err := a.svc.Purge(r.Context(), sid, r.Header.Get(headerConfirmPurge), &who, func(ctx context.Context) error {
		return a.authAPI.svc.RecordAdminAction(ctx, p, "metadata_source.purged", "module", map[string]any{"source": sid})
	})
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
