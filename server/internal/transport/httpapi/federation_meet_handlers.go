package httpapi

import (
	"encoding/json"
	"net/http"

	"protoflix/server/internal/federation"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/platform/apierror"
)

// The meeting point of linked servers (ADR 0052): a function of the server,
// off by default, shown and switched on the links page.

const meetModuleID = "system.meet"

type meetView struct {
	federation.MeetState
	Feature *modules.Feature `json:"feature,omitempty"`
}

func (a *federationAPI) meetView(r *http.Request) (meetView, error) {
	v := meetView{MeetState: a.svc.Meet()}
	if a.mods == nil {
		return v, nil
	}
	f, err := a.mods.Feature(r.Context(), meetModuleID)
	if modules.Is(err, "not_found") {
		return v, nil
	}
	if err != nil {
		return v, err
	}
	v.Feature = &f
	return v, nil
}

func (a *federationAPI) handleMeet(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !p.IsAdmin() {
		writeProblem(w, r, apierror.New(http.StatusForbidden, apierror.CodeForbidden, "administrators only"))
		return
	}
	v, err := a.meetView(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

func (a *federationAPI) handleMeetSettings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !p.IsAdmin() {
		writeProblem(w, r, apierror.New(http.StatusForbidden, apierror.CodeForbidden, "administrators only"))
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
	if _, err := a.mods.Update(r.Context(), meetModuleID, in.Enabled, in.Settings, &who); err != nil {
		a.writeError(w, r, err)
		return
	}
	v, err := a.meetView(r)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, v)
}

// handleAway tells an app whether it can come home through the boxes, and by
// which meeting point (ADR 0067). Any signed-in account: it says no more than
// what the app will announce there.
func (a *federationAPI) handleAway(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	writeJSON(w, http.StatusOK, a.svc.Away())
}
