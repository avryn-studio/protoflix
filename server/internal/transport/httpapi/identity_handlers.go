package httpapi

import (
	"context"
	"net/http"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// register adds the identity routes to mux.
func (a *authAPI) register(mux *http.ServeMux) {
	a.registerPairing(mux)
	a.registerSignInLinks(mux)
	a.registerPasswordResets(mux)
	a.registerSecondFactor(mux)
	mux.HandleFunc("POST /api/v1/setup", a.handleSetup) // home only, refused from outside by the service
	mux.HandleFunc("POST /api/v1/auth/confirm-password", a.withPassword(a.authed(a.handleConfirmPassword)))
	mux.HandleFunc("POST /api/v1/auth/login", a.withPassword(a.handleLogin))
	mux.HandleFunc("POST /api/v1/auth/logout", a.authed(a.handleLogout))

	mux.HandleFunc("GET /api/v1/devices/current/accounts", a.handleRemembered)
	mux.HandleFunc("POST /api/v1/devices/current/accounts/{accountId}/unlock", a.handleUnlock)
	mux.HandleFunc("DELETE /api/v1/devices/current/accounts/{accountId}", a.handleForget)

	mux.HandleFunc("GET /api/v1/me", a.authed(a.handleMe))
	mux.HandleFunc("PATCH /api/v1/me", a.authed(a.handlePatchMe))
	mux.HandleFunc("PUT /api/v1/me/password", a.withPassword(a.authed(a.handlePassword)))
	mux.HandleFunc("GET /api/v1/me/preferences", a.lent(nil, a.handleGetPreferences))
	mux.HandleFunc("PUT /api/v1/me/preferences", a.authed(a.handlePutPreferences))
	mux.HandleFunc("PUT /api/v1/admin/server/default-locale", a.authed(a.handleDefaultLocale))
	mux.HandleFunc("PUT /api/v1/admin/server/name", a.authed(a.handleServerName))
	mux.HandleFunc("PUT /api/v1/me/quick-code", a.authed(a.handleSetQuickCode))
	mux.HandleFunc("DELETE /api/v1/me/quick-code", a.authed(a.handleClearQuickCode))
	mux.HandleFunc("GET /api/v1/me/devices", a.authed(a.handleMyDevices))
	mux.HandleFunc("DELETE /api/v1/me/devices/{deviceId}", a.authed(a.handleRevokeMyDevice))

	mux.HandleFunc("GET /api/v1/accounts", a.authed(a.handleListAccounts))
	mux.HandleFunc("PATCH /api/v1/accounts/{accountId}", a.authed(a.handlePatchAccount))
	mux.HandleFunc("DELETE /api/v1/accounts/{accountId}", a.authed(a.handleDeleteAccount))
	mux.HandleFunc("GET /api/v1/accounts/{accountId}/policy", a.authed(a.handleGetPolicy))
	mux.HandleFunc("PUT /api/v1/accounts/{accountId}/policy", a.authed(a.handlePutPolicy))

	mux.HandleFunc("GET /api/v1/invitations", a.authed(a.handleListInvitations))
	mux.HandleFunc("POST /api/v1/invitations", a.authed(a.handleCreateInvitation))
	mux.HandleFunc("DELETE /api/v1/invitations/{invitationId}", a.authed(a.handleRevokeInvitation))
	mux.HandleFunc("GET /api/v1/invitations/by-code/{code}", a.handleLookupInvitation)
	mux.HandleFunc("POST /api/v1/invitations/by-code/{code}/accept", a.withPassword(a.handleAcceptInvitation))
}

// ---------- JSON shapes (api/openapi.yaml) ----------

type deviceJSON struct {
	Name          string `json:"name"`
	Client        string `json:"client"`
	ClientVersion string `json:"client_version,omitempty"`
}

func (d deviceJSON) info() identity.DeviceInfo {
	return identity.DeviceInfo{Name: d.Name, Client: d.Client, ClientVersion: d.ClientVersion}
}

type policyJSON struct {
	AllLibraries      bool     `json:"all_libraries"`
	LibraryIDs        []string `json:"library_ids"`
	AgeLimit          string   `json:"age_limit"`
	RemoteAccess      bool     `json:"remote_access"`
	RemoteMaxQuality  string   `json:"remote_max_quality"`
	QuickCodeAllowed  bool     `json:"quick_code_allowed"`
	QuickCodeRemote   bool     `json:"quick_code_remote"`
	PrivateQuotaBytes int64    `json:"private_quota_bytes"`
	DownloadsAllowed  bool     `json:"downloads_allowed"`
	// LiveTVAllowed: absent from an older client, which does not change it.
	LiveTVAllowed *bool `json:"live_tv_allowed,omitempty"`
	// OfflineAllowed: absent from an older client, which does not change it.
	OfflineAllowed *bool `json:"offline_allowed,omitempty"`
}

func toPolicyJSON(p identity.Policy) policyJSON {
	ids := make([]string, len(p.LibraryIDs))
	for i, l := range p.LibraryIDs {
		ids[i] = id.Encode(id.Library, l)
	}
	return policyJSON{LiveTVAllowed: &p.LiveTVAllowed, OfflineAllowed: &p.OfflineAllowed, AllLibraries: p.AllLibraries, LibraryIDs: ids, AgeLimit: string(p.AgeLimit),
		RemoteAccess: p.RemoteAccess, RemoteMaxQuality: string(p.RemoteMaxQuality),
		QuickCodeAllowed: p.QuickCodeAllowed, QuickCodeRemote: p.QuickCodeRemote,
		PrivateQuotaBytes: p.PrivateQuotaBytes, DownloadsAllowed: p.DownloadsAllowed}
}

// policy converts input; unknown library IDs are reported by the service.
func (j policyJSON) policy() (identity.Policy, bool) {
	p := identity.Policy{AllLibraries: j.AllLibraries, AgeLimit: identity.AgeLimit(j.AgeLimit),
		RemoteAccess: j.RemoteAccess, RemoteMaxQuality: identity.Quality(j.RemoteMaxQuality),
		QuickCodeAllowed: j.QuickCodeAllowed, QuickCodeRemote: j.QuickCodeRemote,
		PrivateQuotaBytes: j.PrivateQuotaBytes, DownloadsAllowed: j.DownloadsAllowed,
		LiveTVAllowed: j.LiveTVAllowed != nil && *j.LiveTVAllowed, OfflineAllowed: j.OfflineAllowed != nil && *j.OfflineAllowed}
	for _, s := range j.LibraryIDs {
		l, err := id.Decode(id.Library, s)
		if err != nil {
			return p, false
		}
		p.LibraryIDs = append(p.LibraryIDs, l)
	}
	return p, true
}

type meJSON struct {
	ID                string     `json:"id"`
	Email             string     `json:"email"`
	DisplayName       string     `json:"display_name"`
	Color             string     `json:"color"`
	Role              string     `json:"role"`
	Locale            string     `json:"locale"`
	Policy            policyJSON `json:"policy"`
	PrivateUsageBytes int64      `json:"private_usage_bytes"`
	HasQuickCode      bool       `json:"has_quick_code"`
	// AdminPasswordRequired: opened by quick code, this administrator must
	// confirm the password to administer.
	AdminPasswordRequired bool `json:"admin_password_required"`
	// SecondFactor: the account asks for the code of an authenticator app at sign-in (ADR 0060).
	SecondFactor bool `json:"second_factor"`
}

func toMe(a identity.Account, p identity.Policy, quick bool) meJSON {
	return meJSON{ID: id.Encode(id.Account, a.ID), Email: a.Email, DisplayName: a.DisplayName, Color: a.Color,
		Role: string(a.Role), Locale: a.Locale, Policy: toPolicyJSON(p), HasQuickCode: quick}
}

type authSessionJSON struct {
	Account      meJSON    `json:"account"`
	Token        string    `json:"token,omitempty"`
	DeviceSecret string    `json:"device_secret,omitempty"`
	ExpiresAt    time.Time `json:"expires_at"`
}

// sessionMode: "cookie" (browsers, default) or "token" (native clients).
type sessionMode string

func (m sessionMode) valid() bool { return m == "" || m == "cookie" || m == "token" }

// respondSession delivers a new session: cookies for browsers, secrets in
// the body for native clients. Secrets never appear in both.
func (a *authAPI) respondSession(w http.ResponseWriter, r *http.Request, status int, g identity.SessionGrant, mode sessionMode) {
	body := authSessionJSON{Account: toMe(g.Account, g.Policy, g.HasQuickCode), ExpiresAt: g.ExpiresAt}
	body.Account.AdminPasswordRequired = g.QuickUnlocked && g.Account.Role == identity.RoleAdmin
	if mode == "token" {
		body.Token, body.DeviceSecret = g.Token, g.DeviceSecret
	} else {
		a.setCookie(w, r, cookieSession, g.Token, g.ExpiresAt, true)
		if g.DeviceSecret != "" {
			a.setCookie(w, r, cookieDevice, g.DeviceSecret, time.Now().Add(deviceCookieMaxAge), true)
		}
		a.setCookie(w, r, cookieCSRF, newCSRFToken(), g.ExpiresAt, false)
	}
	writeJSON(w, status, body)
}

func pathID(w http.ResponseWriter, r *http.Request, name string, p id.Prefix) (id.ID, bool) {
	v, err := id.Decode(p, r.PathValue(name))
	if err != nil {
		writeProblem(w, r, notFoundProblem())
		return id.Nil, false
	}
	return v, true
}

// ---------- setup, sign-in, devices ----------

type newAccountJSON struct {
	Email       string      `json:"email"`
	Password    string      `json:"password"`
	DisplayName string      `json:"display_name"`
	Color       string      `json:"color"`
	Locale      string      `json:"locale"`
	Device      deviceJSON  `json:"device"`
	SessionMode sessionMode `json:"session_mode"`
}

func (j newAccountJSON) account() identity.NewAccount {
	return identity.NewAccount{Email: j.Email, Password: j.Password, DisplayName: j.DisplayName, Color: j.Color, Locale: j.Locale}
}

func (a *authAPI) handleSetup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		newAccountJSON
		SetupToken string `json:"setup_token"`
		ServerName string `json:"server_name"`
	}
	if !decodeJSON(w, r, &in) || !a.checkMode(w, r, in.SessionMode) {
		return
	}
	account := in.account()
	account.SetupToken = in.SetupToken
	account.ServerName = in.ServerName
	g, err := a.svc.Setup(r.Context(), account, in.Device.info(), a.deviceSecret(r), a.meta(r))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.respondSession(w, r, http.StatusCreated, g, in.SessionMode)
}

func (a *authAPI) checkMode(w http.ResponseWriter, r *http.Request, m sessionMode) bool {
	if !m.valid() {
		writeProblem(w, r, badRequest(`session_mode: expected "cookie" or "token"`))
		return false
	}
	return true
}

func (a *authAPI) handleLogin(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Email       string      `json:"email"`
		Password    string      `json:"password"`
		Device      deviceJSON  `json:"device"`
		SessionMode sessionMode `json:"session_mode"`
	}
	if !decodeJSON(w, r, &in) || !a.checkMode(w, r, in.SessionMode) {
		return
	}
	meta := a.meta(r)
	g, err := a.svc.Login(r.Context(), in.Email, in.Password, in.Device.info(), a.deviceSecret(r), meta)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.respondSession(w, r, http.StatusCreated, g, in.SessionMode)
}

func (a *authAPI) handleLogout(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	forget := r.URL.Query().Get("forget") == "true"
	if err := a.svc.Logout(r.Context(), p, forget); err != nil {
		a.writeError(w, r, err)
		return
	}
	a.setCookie(w, r, cookieSession, "", time.Time{}, true)
	a.setCookie(w, r, cookieCSRF, "", time.Time{}, false)
	w.WriteHeader(http.StatusNoContent)
}

type rememberedJSON struct {
	AccountID     string   `json:"account_id"`
	DisplayName   string   `json:"display_name"`
	Color         string   `json:"color"`
	Role          string   `json:"role"`
	UnlockMethods []string `json:"unlock_methods"`
	Locked        bool     `json:"locked"`
}

func (a *authAPI) handleRemembered(w http.ResponseWriter, r *http.Request) {
	secret := a.deviceSecret(r)
	if secret == "" {
		writeJSON(w, http.StatusOK, []rememberedJSON{}) // a new device remembers nobody
		return
	}
	list, err := a.svc.RememberedAccounts(r.Context(), secret, a.meta(r))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := make([]rememberedJSON, len(list))
	for i, x := range list {
		out[i] = rememberedJSON{AccountID: id.Encode(id.Account, x.AccountID), DisplayName: x.DisplayName,
			Color: x.Color, Role: string(x.Role), UnlockMethods: x.UnlockMethods, Locked: x.Locked}
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *authAPI) handleUnlock(w http.ResponseWriter, r *http.Request) {
	accountID, ok := pathID(w, r, "accountId", id.Account)
	if !ok {
		return
	}
	var in struct {
		Method      string      `json:"method"`
		Secret      string      `json:"secret"`
		SessionMode sessionMode `json:"session_mode"`
	}
	if !decodeJSON(w, r, &in) || !a.checkMode(w, r, in.SessionMode) {
		return
	}
	// The quick code has its own rule (home only unless the account allows it); the password, this one.
	if in.Method == "password" && a.plainPasswordRefused(w, r) {
		return
	}
	g, err := a.svc.Unlock(r.Context(), a.deviceSecret(r), accountID, in.Method, in.Secret, a.meta(r))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.respondSession(w, r, http.StatusOK, g, in.SessionMode)
}

func (a *authAPI) handleForget(w http.ResponseWriter, r *http.Request) {
	accountID, ok := pathID(w, r, "accountId", id.Account)
	if !ok {
		return
	}
	if err := a.svc.Forget(r.Context(), a.deviceSecret(r), accountID); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- me ----------

func (a *authAPI) handleMe(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	acc, pol, quick, err := a.svc.Me(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	me := toMe(acc, pol, quick)
	me.AdminPasswordRequired = p.AdminPasswordRequired()
	if me.SecondFactor, err = a.svc.HasSecondFactor(r.Context(), p.AccountID); err != nil {
		a.writeError(w, r, err)
		return
	}
	if a.privateUsage != nil {
		me.PrivateUsageBytes = a.privateUsage(r.Context(), p.AccountID)
	}
	writeJSON(w, http.StatusOK, me)
}

func (a *authAPI) handleConfirmPassword(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := a.svc.ConfirmPassword(r.Context(), p, in.Password); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *authAPI) handlePatchMe(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		DisplayName *string `json:"display_name"`
		Color       *string `json:"color"`
		Locale      *string `json:"locale"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if _, err := a.svc.UpdateProfile(r.Context(), p, identity.ProfileChange{DisplayName: in.DisplayName, Color: in.Color, Locale: in.Locale}); err != nil {
		a.writeError(w, r, err)
		return
	}
	a.handleMe(w, r, p)
}

func (a *authAPI) handleGetPreferences(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	prefs, err := a.svc.Preferences(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, prefs)
}

func (a *authAPI) handlePutPreferences(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in identity.PlaybackPreferences
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := a.svc.SetPreferences(r.Context(), p, in); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *authAPI) handleDefaultLocale(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		DefaultLocale string `json:"default_locale"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := a.svc.SetDefaultLocale(r.Context(), p, in.DefaultLocale); err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"default_locale": in.DefaultLocale})
}

func (a *authAPI) handleServerName(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Name string `json:"name"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	name, err := a.svc.SetServerName(r.Context(), p, in.Name)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"name": name})
}

// shownServerName is the server's name as people see it: the one given, or
// « ProtoFlix (machine) », as discovery says it.
func shownServerName(ctx context.Context, svc *identity.Service) string {
	return svc.ShownServerName(ctx)
}

func (a *authAPI) handlePassword(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		CurrentPassword string `json:"current_password"`
		NewPassword     string `json:"new_password"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := a.svc.ChangePassword(r.Context(), p, in.CurrentPassword, in.NewPassword); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *authAPI) handleSetQuickCode(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Code string `json:"code"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	if err := a.svc.SetQuickCode(r.Context(), p, in.Code); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *authAPI) handleClearQuickCode(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if err := a.svc.ClearQuickCode(r.Context(), p); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type deviceOutJSON struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Client     string    `json:"client"`
	Current    bool      `json:"current"`
	LastSeenAt time.Time `json:"last_seen_at"`
	Network    string    `json:"network"`
}

func (a *authAPI) handleMyDevices(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	devs, err := a.svc.MyDevices(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := make([]deviceOutJSON, len(devs))
	for i, d := range devs {
		out[i] = deviceOutJSON{ID: id.Encode(id.Device, d.ID), Name: d.Name, Client: d.Client,
			Current: d.ID == p.DeviceID, LastSeenAt: d.LastSeenAt, Network: string(d.LastNetwork)}
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *authAPI) handleRevokeMyDevice(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	deviceID, ok := pathID(w, r, "deviceId", id.Device)
	if !ok {
		return
	}
	if err := a.svc.RevokeMyDevice(r.Context(), p, deviceID); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---------- accounts (admin) ----------

type accountAdminJSON struct {
	ID                string     `json:"id"`
	Email             string     `json:"email"`
	DisplayName       string     `json:"display_name"`
	Color             string     `json:"color"`
	Role              string     `json:"role"`
	State             string     `json:"state"`
	LastActiveAt      *time.Time `json:"last_active_at"`
	LastDeviceName    *string    `json:"last_device_name"`
	DeviceCount       int        `json:"device_count"`
	PrivateUsageBytes int64      `json:"private_usage_bytes"`
	PrivateQuotaBytes int64      `json:"private_quota_bytes"`
	Owner             bool       `json:"owner"`
	SecondFactor      bool       `json:"second_factor"`
}

func (a *authAPI) handleListAccounts(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	list, err := a.svc.ListAccounts(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := make([]accountAdminJSON, len(list))
	for i, s := range list {
		j := accountAdminJSON{ID: id.Encode(id.Account, s.ID), Email: s.Email, DisplayName: s.DisplayName,
			Color: s.Color, Role: string(s.Role), State: string(s.State), LastActiveAt: s.LastActiveAt,
			DeviceCount: s.DeviceCount, PrivateQuotaBytes: s.PrivateQuotaBytes, Owner: s.Owner, SecondFactor: s.SecondFactor}
		if a.privateUsage != nil {
			j.PrivateUsageBytes = a.privateUsage(r.Context(), s.ID)
		}
		if s.LastDeviceName != "" {
			name := s.LastDeviceName
			j.LastDeviceName = &name
		}
		out[i] = j
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *authAPI) handleDeleteAccount(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	target, ok := pathID(w, r, "accountId", id.Account)
	if !ok {
		return
	}
	if err := a.svc.DeleteAccount(r.Context(), p, target, r.Header.Get("X-Confirm-Delete")); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *authAPI) handlePatchAccount(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	target, ok := pathID(w, r, "accountId", id.Account)
	if !ok {
		return
	}
	var in struct {
		Role  *identity.Role         `json:"role"`
		State *identity.AccountState `json:"state"`
		// Password is the caller's, to make somebody an administrator.
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	acc, err := a.svc.UpdateAccount(r.Context(), p, target, identity.AccountChange{Role: in.Role, State: in.State, Password: in.Password})
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": id.Encode(id.Account, acc.ID), "role": string(acc.Role), "state": string(acc.State)})
}

func (a *authAPI) handleGetPolicy(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	target, ok := pathID(w, r, "accountId", id.Account)
	if !ok {
		return
	}
	pol, err := a.svc.AccountPolicy(r.Context(), p, target)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toPolicyJSON(pol))
}

func (a *authAPI) handlePutPolicy(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	target, ok := pathID(w, r, "accountId", id.Account)
	if !ok {
		return
	}
	var in policyJSON
	if !decodeJSON(w, r, &in) {
		return
	}
	if in.LiveTVAllowed == nil || in.OfflineAllowed == nil { // an older client does not change these rights
		cur, err := a.svc.AccountPolicy(r.Context(), p, target)
		if err != nil {
			a.writeError(w, r, err)
			return
		}
		if in.LiveTVAllowed == nil {
			in.LiveTVAllowed = &cur.LiveTVAllowed
		}
		if in.OfflineAllowed == nil {
			in.OfflineAllowed = &cur.OfflineAllowed
		}
	}
	pol, okIDs := in.policy()
	if !okIDs {
		writeProblem(w, r, badRequest("library_ids: malformed identifier"))
		return
	}
	pol, err := a.svc.PutAccountPolicy(r.Context(), p, target, pol)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, toPolicyJSON(pol))
}

// ---------- invitations ----------

type invitationJSON struct {
	ID         string     `json:"id"`
	Code       string     `json:"code,omitempty"`
	URL        string     `json:"url,omitempty"`
	Role       string     `json:"role"`
	Note       string     `json:"note,omitempty"`
	ExpiresAt  time.Time  `json:"expires_at"`
	AcceptedAt *time.Time `json:"accepted_at"`
}

func toInvitationJSON(inv identity.Invitation) invitationJSON {
	j := invitationJSON{ID: id.Encode(id.Invitation, inv.ID), Role: string(inv.Role), Note: inv.Note,
		ExpiresAt: inv.ExpiresAt, AcceptedAt: inv.AcceptedAt}
	if inv.Code != "" {
		j.Code = inv.Code
		j.URL = "/invitation/" + inv.Code // relative: the client knows its own origin
	}
	return j
}

func (a *authAPI) handleListInvitations(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	list, err := a.svc.ListInvitations(r.Context(), p)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := make([]invitationJSON, len(list))
	for i, inv := range list {
		out[i] = toInvitationJSON(inv)
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": out, "next_cursor": nil})
}

func (a *authAPI) handleCreateInvitation(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var in struct {
		Role   identity.Role `json:"role"`
		Policy *policyJSON   `json:"policy"`
		Note   string        `json:"note"`
		// Password is the caller's, to invite an administrator.
		Password string `json:"password"`
	}
	if !decodeJSON(w, r, &in) {
		return
	}
	req := identity.InvitationRequest{Role: in.Role, Note: in.Note, Password: in.Password}
	if in.Policy != nil {
		if in.Policy.LiveTVAllowed == nil {
			tv := identity.DefaultPolicy(in.Role).LiveTVAllowed
			in.Policy.LiveTVAllowed = &tv
		}
		if in.Policy.OfflineAllowed == nil {
			off := identity.DefaultPolicy(in.Role).OfflineAllowed
			in.Policy.OfflineAllowed = &off
		}
		pol, ok := in.Policy.policy()
		if !ok {
			writeProblem(w, r, badRequest("policy.library_ids: malformed identifier"))
			return
		}
		req.Policy = &pol
	}
	inv, err := a.svc.CreateInvitation(r.Context(), p, req)
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	writeJSON(w, http.StatusCreated, toInvitationJSON(inv))
}

func (a *authAPI) handleRevokeInvitation(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	invID, ok := pathID(w, r, "invitationId", id.Invitation)
	if !ok {
		return
	}
	if err := a.svc.RevokeInvitation(r.Context(), p, invID); err != nil {
		a.writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (a *authAPI) handleLookupInvitation(w http.ResponseWriter, r *http.Request) {
	info, err := a.svc.LookupInvitation(r.Context(), r.PathValue("code"), a.meta(r))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	out := map[string]any{"server_name": shownServerName(r.Context(), a.svc), "expires_at": info.ExpiresAt, "role": info.Role, "welcome": nil}
	if a.welcome != nil {
		if wi, on := a.welcome.Current(); on {
			out["welcome"] = wi
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *authAPI) handleAcceptInvitation(w http.ResponseWriter, r *http.Request) {
	var in newAccountJSON
	if !decodeJSON(w, r, &in) || !a.checkMode(w, r, in.SessionMode) {
		return
	}
	g, err := a.svc.AcceptInvitation(r.Context(), r.PathValue("code"), in.account(), in.Device.info(), a.deviceSecret(r), a.meta(r))
	if err != nil {
		a.writeError(w, r, err)
		return
	}
	a.respondSession(w, r, http.StatusCreated, g, in.SessionMode)
}
