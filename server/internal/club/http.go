package club

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Handler serves the JSON API under /api/. Caddy sends https://protoflix.club/api/*
// to it and serves the static pages for the rest: one origin, one cookie, no CORS.
//
// Every request that changes something carries an Origin header among Origins,
// and a JSON body: a form of another site gets nowhere. A request with a personal
// token (Authorization: Bearer pfc_…) carries no cookie that a browser would add,
// and is not asked for an Origin.
type Handler struct {
	S   *Service
	Log *slog.Logger
	// Origins are the site's origins, as browsers send them.
	Origins []string
	// TrustProxy reads the client's address from X-Forwarded-For: behind Caddy only.
	TrustProxy bool
	// Insecure names the cookie without __Host- nor Secure, for http://localhost
	// in the dev mode.
	Insecure bool

	mux *http.ServeMux
}

// WhoFunc is a handler that knows who calls.
type WhoFunc func(w http.ResponseWriter, r *http.Request, who *Who)

// Routes builds the handler. Other packages add theirs with Handle.
func (h *Handler) Routes() http.Handler {
	if h.Log == nil {
		h.Log = slog.New(slog.DiscardHandler)
	}
	m := http.NewServeMux()
	h.mux = m
	// Session.
	m.HandleFunc("GET /api/status", h.status)
	m.HandleFunc("GET /api/services", h.services)
	m.HandleFunc("GET /api/modules/catalog", h.catalog)
	m.HandleFunc("POST /api/account/signup", h.signUp)
	m.HandleFunc("POST /api/account/verify", h.verify)
	m.HandleFunc("POST /api/account/signin", h.signIn)
	m.HandleFunc("POST /api/account/signin/totp", h.signInTOTP)
	m.HandleFunc("POST /api/account/link", h.sendLink)
	m.HandleFunc("POST /api/account/link/use", h.useLink)
	m.HandleFunc("POST /api/account/forgot", h.forgot)
	m.HandleFunc("POST /api/account/forgot/reset", h.reset)
	m.HandleFunc("POST /api/account/signout", h.signOut)
	// The account.
	m.HandleFunc("GET /api/account", h.Member(h.account))
	m.HandleFunc("PATCH /api/account", h.Member(h.rename))
	m.HandleFunc("POST /api/account/password", h.Member(h.password))
	m.HandleFunc("POST /api/account/email", h.Member(h.email))
	m.HandleFunc("POST /api/account/delete", h.Member(h.deleteSelf))
	m.HandleFunc("POST /api/account/totp/start", h.Member(h.totpStart))
	m.HandleFunc("POST /api/account/totp/enable", h.Member(h.totpEnable))
	m.HandleFunc("POST /api/account/totp/disable", h.Member(h.totpDisable))
	m.HandleFunc("POST /api/account/confirm", h.Member(h.confirm))
	m.HandleFunc("GET /api/account/sessions", h.Member(h.sessions))
	m.HandleFunc("DELETE /api/account/sessions/{id}", h.Member(h.closeSession))
	m.HandleFunc("GET /api/account/tokens", h.Member(h.tokens))
	m.HandleFunc("POST /api/account/tokens", h.Sensitive("", h.createToken))
	m.HandleFunc("DELETE /api/account/tokens/{id}", h.Member(h.deleteToken))
	m.HandleFunc("POST /api/account/author", h.Member(h.becomeAuthor))
	// What a member does.
	m.HandleFunc("GET /api/account/follows", h.Member(h.follows))
	m.HandleFunc("PUT /api/account/follows/{target}", h.Member(h.follow(true)))
	m.HandleFunc("DELETE /api/account/follows/{target}", h.Member(h.follow(false)))
	m.HandleFunc("POST /api/account/follows/stop", h.stopFollow)
	m.HandleFunc("GET /api/modules/{id}/ratings", h.ratings)
	m.HandleFunc("PUT /api/modules/{id}/ratings/mine", h.Member(h.rate))
	m.HandleFunc("DELETE /api/modules/{id}/ratings/mine", h.Member(h.unrate))
	m.HandleFunc("POST /api/reports", h.Member(h.report))
	m.HandleFunc("GET /api/account/reports", h.Member(h.myReports))
	m.HandleFunc("GET /api/account/reports/{id}", h.Member(h.myReport))
	m.HandleFunc("POST /api/account/reports/{id}/messages", h.Member(h.sayOnReport))
	// The team.
	m.HandleFunc("GET /api/admin/permissions", h.Staff("", h.permissions))
	m.HandleFunc("GET /api/admin/accounts", h.Staff(PermAccountsRead, h.adminAccounts))
	m.HandleFunc("GET /api/admin/accounts/{id}", h.Staff(PermAccountsRead, h.adminAccount))
	m.HandleFunc("POST /api/admin/accounts/{id}/suspend", h.Staff(PermAccountsAdmin, h.suspend))
	m.HandleFunc("POST /api/admin/accounts/{id}/restore", h.Staff(PermAccountsAdmin, h.restore))
	m.HandleFunc("POST /api/admin/accounts/{id}/reset-totp", h.Sensitive(PermAccountsAdmin, h.resetTOTP))
	m.HandleFunc("POST /api/admin/accounts/{id}/delete", h.Sensitive(PermAccountsAdmin, h.adminDelete))
	m.HandleFunc("PUT /api/admin/accounts/{id}/roles", h.Sensitive(PermRolesAssign, h.setRoles))
	m.HandleFunc("GET /api/admin/roles", h.Staff("", h.roles))
	m.HandleFunc("POST /api/admin/roles", h.Sensitive(PermRolesManage, h.createRole))
	m.HandleFunc("PUT /api/admin/roles/{id}", h.Sensitive(PermRolesManage, h.updateRole))
	m.HandleFunc("DELETE /api/admin/roles/{id}", h.Sensitive(PermRolesManage, h.deleteRole))
	m.HandleFunc("GET /api/admin/audit", h.Staff(PermAudit, h.auditLog))
	m.HandleFunc("GET /api/admin/reports", h.Staff(PermReports, h.staffReports))
	m.HandleFunc("POST /api/admin/reports/{id}", h.Staff(PermReports, h.handleReport))
	m.HandleFunc("GET /api/admin/ratings", h.Staff(PermRatings, h.adminRatings))
	m.HandleFunc("POST /api/admin/ratings/{id}/hide", h.Staff(PermRatings, h.hideRating(true)))
	m.HandleFunc("POST /api/admin/ratings/{id}/show", h.Staff(PermRatings, h.hideRating(false)))
	// Error reports from ProtoFlix servers (ADR 0053): sent by servers, read by the team.
	m.HandleFunc("POST /api/error-reports", h.receiveErrorReport)
	m.HandleFunc("GET /api/admin/error-reports", h.Staff(PermErrorReports, h.staffErrorReports))
	m.HandleFunc("POST /api/admin/error-reports/{fingerprint}/{version}", h.Staff(PermErrorReports, h.setErrorReportState))
	// Anonymous download and install counters (counts.go).
	m.HandleFunc("GET /api/admin/stats/downloads", h.Staff(PermStats, h.downloadStats))
	m.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) { h.Fail(w, errNotFound) })
	return h
}

// Handle adds a route.
func (h *Handler) Handle(pattern string, fn http.HandlerFunc) { h.mux.HandleFunc(pattern, fn) }

// ServeHTTP checks the origin of what changes something, then routes.
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	hd := w.Header()
	hd.Set("Content-Security-Policy", "default-src 'none'; frame-ancestors 'none'")
	hd.Set("X-Content-Type-Options", "nosniff")
	hd.Set("Referrer-Policy", "no-referrer")
	hd.Set("Cache-Control", "no-store")
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
	default:
		// A server sending an error report is not a browser: it has no origin, and
		// that route reads no cookie, so there is nothing to forge (errorreports.go).
		if r.URL.Path == "/api/error-reports" {
			break
		}
		if bearer(r) == "" && !h.sameOrigin(r) {
			h.Fail(w, Refuse(403, "origin", "Cette demande ne vient pas du site."))
			return
		}
	}
	h.mux.ServeHTTP(w, r)
}

func (h *Handler) sameOrigin(r *http.Request) bool {
	o := r.Header.Get("Origin")
	return o != "" && slices.Contains(h.Origins, o)
}

func bearer(r *http.Request) string {
	a := r.Header.Get("Authorization")
	if len(a) > 7 && strings.EqualFold(a[:7], "Bearer ") {
		return strings.TrimSpace(a[7:])
	}
	return ""
}

// ClientIP is the caller's address, for the limits only.
func (h *Handler) ClientIP(r *http.Request) string {
	if h.TrustProxy {
		// The last entry is the one Caddy wrote; those before it come from the client.
		if f := r.Header.Get("X-Forwarded-For"); f != "" {
			parts := strings.Split(f, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	ip, _, _ := net.SplitHostPort(r.RemoteAddr)
	return ip
}

// ----- the cookie -----

func (h *Handler) cookieName() string {
	if h.Insecure {
		return "pf_session"
	}
	return "__Host-pf_session"
}

func (h *Handler) cookie(r *http.Request) string {
	c, err := r.Cookie(h.cookieName())
	if err != nil {
		return ""
	}
	return c.Value
}

func (h *Handler) setCookie(w http.ResponseWriter, value string, maxAge int) {
	http.SetCookie(w, &http.Cookie{Name: h.cookieName(), Value: value, Path: "/", HttpOnly: true, Secure: !h.Insecure,
		SameSite: http.SameSiteStrictMode, MaxAge: maxAge})
}

// ----- who calls -----

// identify finds who calls: by a personal token when one is sent, or else by the
// session cookie. nil when nobody.
func (h *Handler) identify(r *http.Request, tokens bool) (*Who, error) {
	if t := bearer(r); t != "" {
		if !tokens {
			return nil, Refuse(401, "token", "Un jeton ne sert qu'aux routes de l'équipe.")
		}
		who, err := h.S.ByToken(r.Context(), t)
		if err == nil && who == nil {
			return nil, Refuse(401, "token", "Ce jeton n'est pas valable.")
		}
		return who, err
	}
	return h.S.BySession(r.Context(), h.cookie(r))
}

// Member requires a session.
func (h *Handler) Member(fn WhoFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		who, err := h.identify(r, false)
		if err != nil {
			h.Fail(w, err)
			return
		}
		if who == nil {
			h.Fail(w, errSignedOut)
			return
		}
		fn(w, r, who)
	}
}

// Staff requires an account of the team, with TOTP, holding perm ("" for any
// permission). A personal token works as well as a session.
func (h *Handler) Staff(perm string, fn WhoFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		who, err := h.identify(r, true)
		if err != nil {
			h.Fail(w, err)
			return
		}
		if who == nil {
			h.Fail(w, errSignedOut)
			return
		}
		if !who.Staff() {
			h.Fail(w, permissionError(perm))
			return
		}
		if !who.Account.TOTP {
			h.Fail(w, Refuse(403, "totp_required", "La double authentification est obligatoire pour l'équipe : activez-la dans « Mon compte »."))
			return
		}
		if perm != "" && !who.Can(perm) {
			h.Fail(w, permissionError(perm))
			return
		}
		fn(w, r, who)
	}
}

// Sensitive is Staff, with a TOTP code confirmed in the last 10 minutes.
func (h *Handler) Sensitive(perm string, fn WhoFunc) http.HandlerFunc {
	return h.Staff(perm, func(w http.ResponseWriter, r *http.Request, who *Who) {
		if !who.Confirmed(h.S.o.Now()) {
			h.Fail(w, Refuse(403, "confirm_required", "Confirmez d'abord avec un code de votre application d'authentification."))
			return
		}
		fn(w, r, who)
	})
}

func permissionError(perm string) *Error {
	if perm == "" {
		return Refuse(403, "permission", "Cette page est réservée à l'équipe.")
	}
	return Refuse(403, "permission", "Il vous faut la permission %s (« %s »).", perm, permissionLabel(perm))
}

// ----- answers -----

// JSON writes a value.
func JSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// Fail writes an error: an Error as it is, anything else as a failure of the
// service, logged.
func (h *Handler) Fail(w http.ResponseWriter, err error) {
	var e *Error
	if !errors.As(err, &e) {
		h.Log.Error("club", slog.Any("error", err))
		e = Refuse(500, "internal", "Le service n'a pas pu répondre. Réessayez plus tard.")
	}
	if e.Status == http.StatusTooManyRequests {
		w.Header().Set("Retry-After", "60")
	}
	JSON(w, e.Status, map[string]any{"error": map[string]string{"code": e.Code, "message": e.Text}})
}

// Decode reads a JSON body, of 64 KiB at most.
func Decode(r *http.Request, v any) error {
	mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mt != "application/json" {
		return Refuse(415, "json_required", "Le corps de la demande doit être du JSON.")
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 64<<10))
	if err := dec.Decode(v); err != nil {
		return Refuse(400, "bad_request", "La demande n'est pas lisible.")
	}
	return nil
}

var ok = map[string]bool{"ok": true}

// signedIn opens a session after a sign-in, replacing the one the browser had.
func (h *Handler) signedIn(w http.ResponseWriter, r *http.Request, a *Account) {
	t, err := h.S.StartSession(r.Context(), a.ID, r.UserAgent(), h.cookie(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.setCookie(w, t, int(sessionLife/time.Second))
	who, err := h.S.WhoOf(r.Context(), a)
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, h.S.View(who))
}

// firstStep answers a sign-in's first step: the account, or a TOTP challenge.
func (h *Handler) firstStep(w http.ResponseWriter, r *http.Request, a *Account, challenge string, err error) {
	if err != nil {
		h.Fail(w, err)
		return
	}
	if challenge != "" {
		JSON(w, http.StatusOK, map[string]any{"totp_required": true, "challenge": challenge})
		return
	}
	h.signedIn(w, r, a)
}

// ----- session -----

// status is public: what the pages need to know before anyone signs in.
func (h *Handler) status(w http.ResponseWriter, r *http.Request) {
	signup := "open"
	if h.S.SignupClosed() {
		signup = "closed"
	}
	JSON(w, http.StatusOK, map[string]string{"signup": signup})
}

// catalog: the official modules, as Watch last verified them. Public.
func (h *Handler) catalog(w http.ResponseWriter, r *http.Request) {
	c := h.S.Catalog()
	if c == nil {
		h.Fail(w, Refuse(http.StatusServiceUnavailable, "catalog", "Le catalogue n'a pas encore été lu."))
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	JSON(w, http.StatusOK, c)
}

// services: the status page of the site. Public, read from what Watch recorded.
func (h *Handler) services(w http.ResponseWriter, r *http.Request) {
	list, events, err := h.S.Services(r.Context())
	if err != nil {
		h.Fail(w, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	JSON(w, http.StatusOK, map[string]any{"now": h.S.Now().UTC(), "services": list, "events": events})
}

func (h *Handler) signUp(w http.ResponseWriter, r *http.Request) {
	// Pages from before 2026-12-22 also send a password: it is not read.
	var in struct{ Email, Name string }
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	if err := h.S.SignUp(r.Context(), in.Email, in.Name, h.ClientIP(r)); err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusCreated, map[string]bool{"sent": true})
}

func (h *Handler) verify(w http.ResponseWriter, r *http.Request) {
	var in struct{ Token, Password string }
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	a, err := h.S.Verify(r.Context(), in.Token, in.Password)
	if err != nil {
		h.Fail(w, err)
		return
	}
	// A new address is a sign-in by mail: with TOTP, the code is asked.
	_, challenge, err := h.S.signedIn(r.Context(), a, a.Email)
	h.firstStep(w, r, a, challenge, err)
}

func (h *Handler) signIn(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email, Password string }
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	a, challenge, err := h.S.SignIn(r.Context(), in.Email, in.Password, h.ClientIP(r))
	h.firstStep(w, r, a, challenge, err)
}

func (h *Handler) signInTOTP(w http.ResponseWriter, r *http.Request) {
	var in struct{ Challenge, Code string }
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	a, err := h.S.SignInTOTP(r.Context(), in.Challenge, in.Code, h.ClientIP(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	h.signedIn(w, r, a)
}

func (h *Handler) sendLink(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email string }
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	if err := h.S.SendLink(r.Context(), in.Email, h.ClientIP(r)); err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]bool{"sent": true})
}

func (h *Handler) useLink(w http.ResponseWriter, r *http.Request) {
	var in struct{ Token string }
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	a, challenge, err := h.S.UseLink(r.Context(), in.Token)
	h.firstStep(w, r, a, challenge, err)
}

func (h *Handler) forgot(w http.ResponseWriter, r *http.Request) {
	var in struct{ Email string }
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	if err := h.S.Forgot(r.Context(), in.Email, h.ClientIP(r)); err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]bool{"sent": true})
}

func (h *Handler) reset(w http.ResponseWriter, r *http.Request) {
	var in struct{ Token, Password string }
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	if err := h.S.Reset(r.Context(), in.Token, in.Password); err != nil {
		h.Fail(w, err)
		return
	}
	h.setCookie(w, "", -1)
	JSON(w, http.StatusOK, map[string]bool{"reset": true})
}

func (h *Handler) signOut(w http.ResponseWriter, r *http.Request) {
	if c := h.cookie(r); c != "" {
		if err := h.S.EndSession(r.Context(), c); err != nil {
			h.Fail(w, err)
			return
		}
	}
	h.setCookie(w, "", -1)
	JSON(w, http.StatusOK, ok)
}

// ----- the account -----

func (h *Handler) account(w http.ResponseWriter, r *http.Request, who *Who) {
	JSON(w, http.StatusOK, h.S.View(who))
}

func (h *Handler) rename(w http.ResponseWriter, r *http.Request, who *Who) {
	var in struct{ Name string }
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	if err := h.S.Rename(r.Context(), who, in.Name); err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, h.S.View(who))
}

func (h *Handler) password(w http.ResponseWriter, r *http.Request, who *Who) {
	var in struct {
		Current, Password string
		RevokeTokens      bool `json:"revoke_tokens"`
	}
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	if err := h.S.ChangePassword(r.Context(), who, in.Current, in.Password, in.RevokeTokens); err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, ok)
}

func (h *Handler) email(w http.ResponseWriter, r *http.Request, who *Who) {
	var in struct{ Email, Password, Code string }
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	if err := h.S.ChangeEmail(r.Context(), who, in.Email, in.Password, in.Code); err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]bool{"sent": true})
}

func (h *Handler) deleteSelf(w http.ResponseWriter, r *http.Request, who *Who) {
	var in struct{ Password string }
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	if err := h.S.DeleteSelf(r.Context(), who, in.Password); err != nil {
		h.Fail(w, err)
		return
	}
	h.setCookie(w, "", -1)
	JSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (h *Handler) totpStart(w http.ResponseWriter, r *http.Request, who *Who) {
	var in struct{ Password string }
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	secret, uri, err := h.S.StartTOTP(r.Context(), who, in.Password)
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]string{"secret": secret, "uri": uri})
}

func (h *Handler) totpEnable(w http.ResponseWriter, r *http.Request, who *Who) {
	var in struct{ Code string }
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	codes, err := h.S.EnableTOTP(r.Context(), who, in.Code)
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string][]string{"recovery_codes": codes})
}

func (h *Handler) totpDisable(w http.ResponseWriter, r *http.Request, who *Who) {
	var in struct{ Password, Code string }
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	if err := h.S.DisableTOTP(r.Context(), who, in.Password, in.Code); err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, h.S.View(who))
}

func (h *Handler) confirm(w http.ResponseWriter, r *http.Request, who *Who) {
	var in struct{ Code string }
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	if err := h.S.Confirm(r.Context(), who, in.Code); err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, h.S.View(who))
}

func (h *Handler) sessions(w http.ResponseWriter, r *http.Request, who *Who) {
	list, err := h.S.Sessions(r.Context(), who)
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, list)
}

func (h *Handler) closeSession(w http.ResponseWriter, r *http.Request, who *Who) {
	if err := h.S.CloseSession(r.Context(), who, r.PathValue("id")); err != nil {
		h.Fail(w, err)
		return
	}
	if who.Session != nil && who.Session.ID == r.PathValue("id") {
		h.setCookie(w, "", -1)
	}
	JSON(w, http.StatusOK, ok)
}

func (h *Handler) tokens(w http.ResponseWriter, r *http.Request, who *Who) {
	list, err := h.S.Tokens(r.Context(), who)
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, list)
}

func (h *Handler) createToken(w http.ResponseWriter, r *http.Request, who *Who) {
	if who.Session == nil {
		h.Fail(w, Refuse(403, "session", "Un jeton se crée depuis une session."))
		return
	}
	var in struct {
		Name        string   `json:"name"`
		Permissions []string `json:"permissions"`
		Days        int      `json:"days"`
	}
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	t, err := h.S.CreateToken(r.Context(), who, in.Name, in.Permissions, in.Days)
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusCreated, t)
}

func (h *Handler) deleteToken(w http.ResponseWriter, r *http.Request, who *Who) {
	if err := h.S.DeleteToken(r.Context(), who, r.PathValue("id")); err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, ok)
}

func (h *Handler) becomeAuthor(w http.ResponseWriter, r *http.Request, who *Who) {
	var in struct {
		Name         string `json:"name"`
		TermsVersion string `json:"terms_version"`
	}
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	if err := h.S.BecomeAuthor(r.Context(), who, in.Name, in.TermsVersion); err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, h.S.View(who))
}

// ----- members -----

func (h *Handler) follows(w http.ResponseWriter, r *http.Request, who *Who) {
	list, err := h.S.Follows(r.Context(), who)
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, list)
}

func (h *Handler) follow(on bool) WhoFunc {
	return func(w http.ResponseWriter, r *http.Request, who *Who) {
		if err := h.S.SetFollow(r.Context(), who, r.PathValue("target"), on); err != nil {
			h.Fail(w, err)
			return
		}
		h.follows(w, r, who)
	}
}

func (h *Handler) stopFollow(w http.ResponseWriter, r *http.Request) {
	var in struct{ Token string }
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	f, err := h.S.StopByToken(r.Context(), in.Token)
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]any{"stopped": true, "target": f.Target, "name": f.Name})
}

func (h *Handler) ratings(w http.ResponseWriter, r *http.Request) {
	// Signed in or not: the account's own review comes with the others.
	who, _ := h.S.BySession(r.Context(), h.cookie(r))
	out, err := h.S.ModuleRatings(r.Context(), r.PathValue("id"), who)
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, out)
}

func (h *Handler) rate(w http.ResponseWriter, r *http.Request, who *Who) {
	var in struct {
		Stars int    `json:"stars"`
		Text  string `json:"text"`
	}
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	if err := h.S.Rate(r.Context(), who, r.PathValue("id"), in.Stars, in.Text); err != nil {
		h.Fail(w, err)
		return
	}
	out, err := h.S.ModuleRatings(r.Context(), r.PathValue("id"), who)
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, out)
}

func (h *Handler) unrate(w http.ResponseWriter, r *http.Request, who *Who) {
	if err := h.S.Unrate(r.Context(), who, r.PathValue("id")); err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, ok)
}

func (h *Handler) report(w http.ResponseWriter, r *http.Request, who *Who) {
	var in struct {
		Target struct {
			Kind string `json:"kind"`
			ID   string `json:"id"`
		} `json:"target"`
		Category string `json:"category"`
		Text     string `json:"text"`
	}
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	rep, err := h.S.CreateReport(r.Context(), who, in.Target.Kind, in.Target.ID, in.Category, in.Text)
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusCreated, rep)
}

func (h *Handler) myReports(w http.ResponseWriter, r *http.Request, who *Who) {
	list, err := h.S.MyReports(r.Context(), who)
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, list)
}

func (h *Handler) myReport(w http.ResponseWriter, r *http.Request, who *Who) {
	rep, err := h.S.MyReport(r.Context(), who, r.PathValue("id"))
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, rep)
}

func (h *Handler) sayOnReport(w http.ResponseWriter, r *http.Request, who *Who) {
	var in struct{ Text string }
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	rep, err := h.S.SayOnReport(r.Context(), who, r.PathValue("id"), in.Text)
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, rep)
}

// ----- the team -----

func (h *Handler) permissions(w http.ResponseWriter, r *http.Request, who *Who) {
	JSON(w, http.StatusOK, Permissions)
}

func page(r *http.Request) int {
	p, _ := strconv.Atoi(r.URL.Query().Get("page"))
	return p
}

func (h *Handler) adminAccounts(w http.ResponseWriter, r *http.Request, who *Who) {
	list, total, err := h.S.Accounts(r.Context(), r.URL.Query().Get("q"), page(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]any{"items": list, "total": total})
}

func (h *Handler) adminAccount(w http.ResponseWriter, r *http.Request, who *Who) {
	a, err := h.S.AdminAccountDetail(r.Context(), r.PathValue("id"))
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, a)
}

func (h *Handler) suspend(w http.ResponseWriter, r *http.Request, who *Who) {
	var in struct{ Reason string }
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	if err := h.S.Suspend(r.Context(), who, r.PathValue("id"), in.Reason); err != nil {
		h.Fail(w, err)
		return
	}
	h.adminAccount(w, r, who)
}

func (h *Handler) restore(w http.ResponseWriter, r *http.Request, who *Who) {
	if err := h.S.Restore(r.Context(), who, r.PathValue("id")); err != nil {
		h.Fail(w, err)
		return
	}
	h.adminAccount(w, r, who)
}

func (h *Handler) resetTOTP(w http.ResponseWriter, r *http.Request, who *Who) {
	if err := h.S.ResetTOTP(r.Context(), who, r.PathValue("id")); err != nil {
		h.Fail(w, err)
		return
	}
	h.adminAccount(w, r, who)
}

func (h *Handler) adminDelete(w http.ResponseWriter, r *http.Request, who *Who) {
	if err := h.S.AdminDelete(r.Context(), who, r.PathValue("id")); err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]bool{"deleted": true})
}

func (h *Handler) setRoles(w http.ResponseWriter, r *http.Request, who *Who) {
	var in struct {
		Roles []string `json:"roles"`
	}
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	if _, err := h.S.SetAccountRoles(r.Context(), who, r.PathValue("id"), in.Roles); err != nil {
		h.Fail(w, err)
		return
	}
	h.adminAccount(w, r, who)
}

func (h *Handler) roles(w http.ResponseWriter, r *http.Request, who *Who) {
	list, err := h.S.Roles(r.Context())
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, list)
}

type roleIn struct {
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Permissions []string `json:"permissions"`
}

func (h *Handler) createRole(w http.ResponseWriter, r *http.Request, who *Who) {
	var in roleIn
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	role, err := h.S.CreateRole(r.Context(), who, in.Name, in.Description, in.Permissions)
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusCreated, role)
}

func (h *Handler) updateRole(w http.ResponseWriter, r *http.Request, who *Who) {
	var in roleIn
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	role, err := h.S.UpdateRole(r.Context(), who, r.PathValue("id"), in.Name, in.Description, in.Permissions)
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, role)
}

func (h *Handler) deleteRole(w http.ResponseWriter, r *http.Request, who *Who) {
	if err := h.S.DeleteRole(r.Context(), who, r.PathValue("id")); err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, ok)
}

func (h *Handler) auditLog(w http.ResponseWriter, r *http.Request, who *Who) {
	list, total, err := h.S.AuditLog(r.Context(), page(r))
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, map[string]any{"items": list, "total": total})
}

func (h *Handler) staffReports(w http.ResponseWriter, r *http.Request, who *Who) {
	list, err := h.S.StaffReports(r.Context(), r.URL.Query().Get("state"))
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, list)
}

func (h *Handler) handleReport(w http.ResponseWriter, r *http.Request, who *Who) {
	var in struct{ State, Message string }
	if err := Decode(r, &in); err != nil {
		h.Fail(w, err)
		return
	}
	rep, err := h.S.HandleReport(r.Context(), who, r.PathValue("id"), in.State, in.Message)
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, rep)
}

func (h *Handler) adminRatings(w http.ResponseWriter, r *http.Request, who *Who) {
	var hidden *bool
	switch r.URL.Query().Get("hidden") {
	case "true", "1":
		v := true
		hidden = &v
	case "false", "0":
		v := false
		hidden = &v
	}
	list, err := h.S.AdminRatings(r.Context(), hidden)
	if err != nil {
		h.Fail(w, err)
		return
	}
	JSON(w, http.StatusOK, list)
}

func (h *Handler) hideRating(hide bool) WhoFunc {
	return func(w http.ResponseWriter, r *http.Request, who *Who) {
		var in struct{ Reason string }
		if hide {
			if err := Decode(r, &in); err != nil {
				h.Fail(w, err)
				return
			}
		}
		if err := h.S.HideRating(r.Context(), who, r.PathValue("id"), hide, in.Reason); err != nil {
			h.Fail(w, err)
			return
		}
		JSON(w, http.StatusOK, ok)
	}
}
