package httpapi

import (
	"net/http"
	"strings"
	"time"

	"protoflix/server/internal/federation"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/platform/id"
)

// federationAPI manages links between servers (ADR 0050); the requests of
// linked servers go to the service's own handler, signed one by one.
type federationAPI struct {
	*authAPI
	svc *federation.Service
	// mods holds the meeting point's switch (system.meet, ADR 0052); nil: none.
	mods *modules.Service
}

func (a *federationAPI) register(mux *http.ServeMux) {
	// Bounded by address before any signature is checked: the client's,
	// behind a trusted proxy.
	mux.Handle(federation.PeerPrefix, federation.PerAddressLimit(a.svc.PeerHandler(), func(r *http.Request) string {
		return clientIP(r, a.proxies)
	}))
	mux.HandleFunc("GET /api/v1/federation", a.authed(a.handleInfo))
	mux.HandleFunc("GET /api/v1/federation/meet", a.authed(a.handleMeet))
	// For the TV and the phones of any account: their way home through the boxes (ADR 0067).
	mux.HandleFunc("GET /api/v1/away", a.authed(a.handleAway))
	if a.mods != nil {
		mux.HandleFunc("PATCH /api/v1/federation/meet", a.authed(a.handleMeetSettings))
	}
	mux.HandleFunc("GET /api/v1/federation/invites", a.authed(a.handleInvites))
	mux.HandleFunc("POST /api/v1/federation/invites", a.authed(a.handleCreateInvite))
	mux.HandleFunc("DELETE /api/v1/federation/invites/{inviteId}", a.authed(a.handleRevokeInvite))
	mux.HandleFunc("GET /api/v1/federation/links", a.authed(a.handleLinks))
	mux.HandleFunc("POST /api/v1/federation/links", a.authed(a.handleAccept))
	mux.HandleFunc("GET /api/v1/federation/links/{linkId}", a.authed(a.handleLink))
	mux.HandleFunc("PATCH /api/v1/federation/links/{linkId}", a.authed(a.handleUpdate))
	mux.HandleFunc("DELETE /api/v1/federation/links/{linkId}", a.authed(a.handleDelete))
	mux.HandleFunc("POST /api/v1/federation/links/{linkId}/sync", a.authed(a.handleSync))
	mux.HandleFunc("GET /api/v1/federation/links/{linkId}/grants", a.authed(a.handleGrants))
	mux.HandleFunc("PUT /api/v1/federation/links/{linkId}/grants", a.authed(a.handlePutGrants))
	mux.HandleFunc("GET /api/v1/federation/links/{linkId}/viewers", a.authed(a.handleViewers))
	mux.HandleFunc("PUT /api/v1/federation/links/{linkId}/viewers", a.authed(a.handlePutViewers))
	mux.HandleFunc("GET /api/v1/federation/links/{linkId}/received", a.authed(a.handleReceived))
	mux.HandleFunc("GET /api/v1/federation/links/{linkId}/copies", a.authed(a.handleCopies))
	mux.HandleFunc("POST /api/v1/federation/copies", a.authed(a.handleCopy))
	mux.HandleFunc("GET /api/v1/federation/copies", a.authed(a.handleMyCopies))
	mux.HandleFunc("GET /api/v1/federation/items/{itemId}", a.authed(a.handleItem))
	mux.HandleFunc("GET /api/v1/federation/household", a.authed(a.handleHousehold))
	mux.HandleFunc("GET /api/v1/admin/federation/accounts", a.authed(a.handleAllowed))
	mux.HandleFunc("PUT /api/v1/admin/federation/accounts/{accountId}", a.authed(a.handleAllow(true)))
	mux.HandleFunc("DELETE /api/v1/admin/federation/accounts/{accountId}", a.authed(a.handleAllow(false)))
}

func (a *federationAPI) handleInfo(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	may, err := a.svc.MayLink(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := map[string]any{"may_link": may, "fingerprint": a.svc.Fingerprint()}
	if may {
		out["reach"] = a.svc.Reach(r.Context(), requestOrigin(r))
	}
	writeJSON(w, http.StatusOK, out)
}

type inviteJSON struct {
	ID        string     `json:"id"`
	Label     string     `json:"label"`
	ExpiresAt time.Time  `json:"expires_at"`
	UsedAt    *time.Time `json:"used_at"`
	LinkID    *string    `json:"link_id"`
	CreatedAt time.Time  `json:"created_at"`
}

func inviteView(inv federation.Invite) inviteJSON {
	v := inviteJSON{ID: id.Encode(id.LinkInvite, inv.ID), Label: inv.Label, ExpiresAt: inv.ExpiresAt, UsedAt: inv.UsedAt, CreatedAt: inv.CreatedAt}
	if inv.LinkID != nil {
		s := id.Encode(id.Link, *inv.LinkID)
		v.LinkID = &s
	}
	return v
}

func (a *federationAPI) handleInvites(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	invs, err := a.svc.Invites(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := make([]inviteJSON, len(invs))
	for i, inv := range invs {
		out[i] = inviteView(inv)
	}
	writeJSON(w, http.StatusOK, out)
}

// requestOrigin is the address the browser reached this server at.
func requestOrigin(r *http.Request) string {
	if o := r.Header.Get("Origin"); o != "" {
		return o
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	return scheme + "://" + r.Host
}

func (a *federationAPI) handleCreateInvite(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Label string `json:"label"`
		// Addresses added to this invitation: the VPN of the machine around
		// a container, another name.
		Addresses []string `json:"addresses"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	inv, code, err := a.svc.CreateInvite(r.Context(), p, in.Label, requestOrigin(r), in.Addresses)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusCreated, map[string]any{"invite": inviteView(inv), "code": code, "reach": a.svc.Reach(r.Context(), requestOrigin(r))})
}

func (a *federationAPI) handleRevokeInvite(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	inv, ok := pathID(w, r, "inviteId", id.LinkInvite)
	if !ok {
		return
	}
	if err := a.svc.RevokeInvite(r.Context(), p, inv); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type linkJSON struct {
	ID               string     `json:"id"`
	Mine             bool       `json:"mine"`
	OwnerID          string     `json:"owner_id"`
	PeerName         string     `json:"peer_name"`
	PeerAccount      string     `json:"peer_account"`
	PeerFingerprint  string     `json:"peer_fingerprint"`
	Addresses        []string   `json:"addresses"`
	Label            string     `json:"label"`
	State            string     `json:"state"`
	MaxStreams       int        `json:"max_streams"`
	MaxMbps          int        `json:"max_mbps"`
	TranscodeAllowed bool       `json:"transcode_allowed"`
	SyncedAt         *time.Time `json:"synced_at"`
	SyncError        string     `json:"sync_error"`
	LastSeenAt       *time.Time `json:"last_seen_at"`
	// Dead: the other server has been silent both ways for three days (links v2).
	Dead      bool      `json:"dead"`
	CreatedAt time.Time `json:"created_at"`
	// Route: how this server reached the other one last, since it started.
	Route routeJSON `json:"route"`
}

type routeJSON struct {
	Via      string     `json:"via"` // direct, reverse, or empty: not reached yet
	Address  string     `json:"address"`
	At       *time.Time `json:"at"`
	FailedAt *time.Time `json:"failed_at"`
	Back     bool       `json:"back"`
}

func (a *federationAPI) linkView(l federation.Link, p identity.Principal) linkJSON {
	v := linkView(l, p)
	r := a.svc.Route(l.ID)
	v.Route = routeJSON{Via: r.Via, Address: r.Address, At: r.At, FailedAt: r.FailedAt, Back: r.Back}
	return v
}

func linkView(l federation.Link, p identity.Principal) linkJSON {
	addrs := l.Addresses
	if addrs == nil {
		addrs = []string{}
	}
	return linkJSON{ID: id.Encode(id.Link, l.ID), Mine: l.AccountID == p.AccountID, OwnerID: id.Encode(id.Account, l.AccountID),
		PeerName: l.PeerName, PeerAccount: l.PeerAccount, PeerFingerprint: federation.Fingerprint(l.PeerKey), Addresses: addrs,
		Label: l.Label, State: l.State, MaxStreams: l.MaxStreams, MaxMbps: l.MaxMbps, TranscodeAllowed: l.Transcode, SyncedAt: l.SyncedAt,
		SyncError: l.SyncError, LastSeenAt: l.LastSeen, Dead: l.Dead(time.Now()), CreatedAt: l.CreatedAt}
}

func (a *federationAPI) handleLinks(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	ls, err := a.svc.Links(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := make([]linkJSON, len(ls))
	for i, l := range ls {
		out[i] = a.linkView(l, p)
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *federationAPI) handleAccept(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Code  string `json:"code"`
		Label string `json:"label"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	l, err := a.svc.Accept(r.Context(), p, in.Code, in.Label, requestOrigin(r))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, a.linkView(l, p))
}

func (a *federationAPI) handleLink(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	lid, ok := pathID(w, r, "linkId", id.Link)
	if !ok {
		return
	}
	l, err := a.svc.Get(r.Context(), p, lid)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a.linkView(l, p))
}

func (a *federationAPI) handleUpdate(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	lid, ok := pathID(w, r, "linkId", id.Link)
	if !ok {
		return
	}
	var in struct {
		Label            *string `json:"label"`
		Suspended        *bool   `json:"suspended"`
		MaxStreams       *int    `json:"max_streams"`
		MaxMbps          *int    `json:"max_mbps"`
		TranscodeAllowed *bool   `json:"transcode_allowed"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	l, err := a.svc.Update(r.Context(), p, lid, federation.LinkChange{Label: in.Label, Suspended: in.Suspended, MaxStreams: in.MaxStreams, MaxMbps: in.MaxMbps, Transcode: in.TranscodeAllowed})
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a.linkView(l, p))
}

func (a *federationAPI) handleDelete(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	lid, ok := pathID(w, r, "linkId", id.Link)
	if !ok {
		return
	}
	if err := a.svc.Delete(r.Context(), p, lid); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *federationAPI) handleSync(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	lid, ok := pathID(w, r, "linkId", id.Link)
	if !ok {
		return
	}
	l, err := a.svc.SyncLink(r.Context(), p, lid)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, a.linkView(l, p))
}

type grantJSONF struct {
	Scope    string           `json:"scope"`
	TargetID string           `json:"target_id"`
	Level    federation.Level `json:"level"`
}

func (a *federationAPI) handleGrants(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	lid, ok := pathID(w, r, "linkId", id.Link)
	if !ok {
		return
	}
	gs, err := a.svc.Grants(r.Context(), p, lid)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := make([]grantJSONF, len(gs))
	for i, g := range gs {
		prefix := id.Library
		if g.Scope == federation.ScopeItem {
			prefix = id.Item
		}
		out[i] = grantJSONF{Scope: g.Scope, TargetID: id.Encode(prefix, g.Target), Level: g.Level}
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *federationAPI) handlePutGrants(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	lid, ok := pathID(w, r, "linkId", id.Link)
	if !ok {
		return
	}
	var in []grantJSONF
	if !decodeJSON(w, r, &in) {
		return
	}
	gs := make([]federation.Grant, 0, len(in))
	for _, g := range in {
		prefix := id.Library
		if g.Scope == federation.ScopeItem {
			prefix = id.Item
		} else if g.Scope != federation.ScopeLibrary {
			writeProblem(w, r, badRequest("scope: library or item"))
			return
		}
		t, err := id.Decode(prefix, g.TargetID)
		if err != nil {
			writeProblem(w, r, badRequest("target_id: not a "+g.Scope+" id"))
			return
		}
		gs = append(gs, federation.Grant{Scope: g.Scope, Target: t, Level: g.Level})
	}
	if err := a.svc.PutGrants(r.Context(), p, lid, gs); err != nil {
		a.writeError(w, r, err)
		return
	}
	a.handleGrants(w, r, p)
}

func (a *federationAPI) handleViewers(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	lid, ok := pathID(w, r, "linkId", id.Link)
	if !ok {
		return
	}
	vs, err := a.svc.Viewers(r.Context(), p, lid)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := make([]string, len(vs))
	for i, v := range vs {
		out[i] = id.Encode(id.Account, v)
	}
	writeJSON(w, http.StatusOK, map[string]any{"account_ids": out})
}

func (a *federationAPI) handlePutViewers(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	lid, ok := pathID(w, r, "linkId", id.Link)
	if !ok {
		return
	}
	var in struct {
		AccountIDs []string `json:"account_ids"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	accs := make([]id.ID, 0, len(in.AccountIDs))
	for _, s := range in.AccountIDs {
		v, err := id.Decode(id.Account, s)
		if err != nil {
			writeProblem(w, r, badRequest("account_ids: not account ids"))
			return
		}
		accs = append(accs, v)
	}
	if err := a.svc.SetViewers(r.Context(), p, lid, accs); err != nil {
		a.writeError(w, r, err)
		return
	}
	a.handleViewers(w, r, p)
}

func (a *federationAPI) handleReceived(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	lid, ok := pathID(w, r, "linkId", id.Link)
	if !ok {
		return
	}
	ls, err := a.svc.Received(r.Context(), p, lid)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	type libJSON struct {
		LibraryID string           `json:"library_id"`
		Name      string           `json:"name"`
		Kind      string           `json:"kind"`
		Level     federation.Level `json:"level"`
		ItemCount int              `json:"item_count"`
	}
	out := make([]libJSON, len(ls))
	for i, l := range ls {
		out[i] = libJSON{LibraryID: id.Encode(id.Library, l.LibraryID), Name: l.Name, Kind: l.Kind, Level: l.Level, ItemCount: l.Items}
	}
	writeJSON(w, http.StatusOK, out)
}

type copyJSON struct {
	ID         string    `json:"id"`
	LinkID     string    `json:"link_id"`
	Title      string    `json:"title"`
	LibraryID  string    `json:"library_id"`
	State      string    `json:"state"`
	BytesDone  int64     `json:"bytes_done"`
	BytesTotal int64     `json:"bytes_total"`
	Error      string    `json:"error"`
	CreatedAt  time.Time `json:"created_at"`
	UpdatedAt  time.Time `json:"updated_at"`
}

func copyView(c federation.Copy) copyJSON {
	return copyJSON{ID: id.Encode(id.Copy, c.ID), LinkID: id.Encode(id.Link, c.LinkID), Title: c.Title, LibraryID: id.Encode(id.Library, c.LibraryID),
		State: c.State, BytesDone: c.BytesDone, BytesTotal: c.BytesTotal, Error: c.Error, CreatedAt: c.CreatedAt, UpdatedAt: c.UpdatedAt}
}

func (a *federationAPI) handleCopies(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	lid, ok := pathID(w, r, "linkId", id.Link)
	if !ok {
		return
	}
	cs, err := a.svc.Copies(r.Context(), p, lid)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := make([]copyJSON, len(cs))
	for i, c := range cs {
		out[i] = copyView(c)
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *federationAPI) handleMyCopies(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	cs, err := a.svc.MyCopies(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := make([]copyJSON, len(cs))
	for i, c := range cs {
		out[i] = copyView(c)
	}
	w.Header().Set("Cache-Control", "private, no-store")
	writeJSON(w, http.StatusOK, out)
}

func (a *federationAPI) handleCopy(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		ItemID    string `json:"item_id"`
		LibraryID string `json:"library_id"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	item, err := id.Decode(id.Item, in.ItemID)
	if err != nil {
		writeProblem(w, r, badRequest("item_id: not an item id"))
		return
	}
	lib, err := id.Decode(id.Library, in.LibraryID)
	if err != nil {
		writeProblem(w, r, badRequest("library_id: not a library id"))
		return
	}
	c, err := a.svc.CopyTitle(r.Context(), p, item, lib)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, copyView(c))
}

func (a *federationAPI) handleItem(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	item, ok := pathID(w, r, "itemId", id.Item)
	if !ok {
		return
	}
	l, lv, found, err := a.svc.ItemSource(r.Context(), p, item)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	if !found {
		writeJSON(w, http.StatusOK, map[string]any{"linked": false})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"linked": true, "link_id": id.Encode(id.Link, l.ID), "peer_name": l.PeerName,
		"peer_account": l.PeerAccount, "level": lv, "can_copy": lv.AtLeast(federation.LevelCopy)})
}

func (a *federationAPI) handleHousehold(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	ms, err := a.svc.Household(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	type memberJSON struct {
		ID          string `json:"id"`
		DisplayName string `json:"display_name"`
		Role        string `json:"role"`
	}
	out := make([]memberJSON, len(ms))
	for i, m := range ms {
		out[i] = memberJSON{ID: id.Encode(id.Account, m.ID), DisplayName: m.DisplayName, Role: string(m.Role)}
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *federationAPI) handleAllowed(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	ids, err := a.svc.AllowedAccounts(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := make([]string, len(ids))
	for i, v := range ids {
		out[i] = id.Encode(id.Account, v)
	}
	writeJSON(w, http.StatusOK, map[string]any{"account_ids": out})
}

func (a *federationAPI) handleAllow(allowed bool) func(http.ResponseWriter, *http.Request, identity.Principal) {
	return func(w http.ResponseWriter, r *http.Request, p identity.Principal) {
		acc, ok := pathID(w, r, "accountId", id.Account)
		if !ok {
			return
		}
		if err := a.svc.SetAllowed(r.Context(), p, acc, allowed); err != nil {
			a.writeError(w, r, err)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	}
}
