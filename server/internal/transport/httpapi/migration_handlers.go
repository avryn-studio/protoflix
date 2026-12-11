package httpapi

import (
	"net/http"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/migration"
	"protoflix/server/internal/platform/apierror"
)

// migrationAPI brings a household over from Jellyfin (ADR 0031): a dry run,
// then the import. The source's API key comes with each request and is
// never stored, logged or sent back.
type migrationAPI struct {
	*authAPI
	svc *migration.Service
}

func (a *migrationAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/v1/admin/migration/preview", a.authed(a.handle(true)))
	mux.HandleFunc("POST /api/v1/admin/migration/import", a.authed(a.handle(false)))
}

type migrationRequest struct {
	Source  string              `json:"source"`
	URL     string              `json:"url"`
	APIKey  string              `json:"api_key"`
	PathMap []migration.PathMap `json:"path_map"`
	Users   map[string]string   `json:"users"`
	PlexTV  bool                `json:"plex_tv"`
}

func (a *migrationAPI) handle(dry bool) func(http.ResponseWriter, *http.Request, identity.Principal) {
	return func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		if !p.IsAdmin() {
			writeProblem(w, r, apierror.New(http.StatusForbidden, apierror.CodeForbidden, "administrators only"))
			return
		}
		var in migrationRequest
		if !decodeJSON(w, r, &in) {
			return
		}
		req := migration.Request{Kind: migration.SourceKind(in.Source), URL: in.URL, APIKey: in.APIKey, PathMap: in.PathMap, Users: in.Users, PlexTV: in.PlexTV}
		if dry {
			rep, err := a.svc.Preview(r.Context(), req)
			if err != nil {
				a.writeError(w, r, err)
				return
			}
			writeJSON(w, http.StatusOK, rep)
			return
		}
		rep, err := a.svc.Import(r.Context(), req)
		// Recorded even when it stopped half-way: what was written stays.
		_ = a.authAPI.svc.RecordAdminAction(r.Context(), p, "migration.imported", "server", map[string]any{
			"source": in.Source, "server": rep.Source.Name, "version": rep.Source.Version,
			"progress": rep.Written.Progress, "history": rep.Written.History, "list": rep.Written.List,
			"failed": err != nil,
		})
		if err != nil {
			a.writeError(w, r, err)
			return
		}
		writeJSON(w, http.StatusOK, rep)
	}
}
