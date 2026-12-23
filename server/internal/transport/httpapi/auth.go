package httpapi

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"net/netip"
	"net/url"
	"protoflix/server/internal/federation"
	"protoflix/server/internal/welcome"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/logging"
	"protoflix/server/internal/remote"
)

// Cookie and header names (ADR 0009). Over HTTPS cookies use the __Host-
// prefix (Secure, host-only, Path=/). Over plain HTTP on a home network
// (a common self-hosting setup without TLS) browsers refuse Secure
// cookies, so the unprefixed names are used instead; this is documented as
// a risk: on plain HTTP the session travels in clear on the LAN.
const (
	cookieSession = "protoflix_session"
	cookieDevice  = "protoflix_device"
	cookieCSRF    = "protoflix_csrf"

	headerCSRF         = "X-CSRF-Token"
	headerDeviceSecret = "X-Device-Secret"

	deviceCookieMaxAge = 400 * 24 * time.Hour // browsers cap cookie lifetime at 400 days
)

type principalKey struct{}

// authAPI carries what the identity handlers need.
type authAPI struct {
	svc       *identity.Service
	log       *slog.Logger
	proxies   []netip.Prefix
	localNets []netip.Prefix
	notLocal  []netip.Addr
	// plainFromOutside: passwords accepted from outside over plain HTTP (withPassword)
	plainFromOutside bool
	allowedOrigins   map[string]bool
	warnProxy        sync.Once
	clearWarnedAt    atomic.Int64 // unix seconds: the last warning of a password sent in clear from outside
	privateUsage     func(ctx context.Context, account id.ID) int64
	welcome          *welcome.Service // nil: no welcome on invitations
	casts            *remote.Service  // nil: no title is lent to a TV (cast_pass.go)
}

func (a *authAPI) meta(r *http.Request) identity.RequestMeta {
	addr, known := resolveClient(r, a.proxies)
	ip, _ := netip.ParseAddr(addr)
	ip = ip.Unmap()
	n := identity.NetworkRemote
	direct := known && !a.undeclaredProxy(r)
	gateway := direct && slices.Contains(a.notLocal, ip)
	if direct && !gateway {
		for _, p := range a.localNets {
			if p.Contains(ip) {
				n = identity.NetworkLocal
				break
			}
		}
	}
	return identity.RequestMeta{ClientIP: ip, Network: n, ContainerGateway: gateway}
}

// undeclaredProxy reports a request forwarded by a machine that is not a
// declared proxy. Its peer address says nothing about the real client, which
// must not count as being on the home network: a stranger could otherwise
// claim a new server, or escape the rules for remote access.
func (a *authAPI) undeclaredProxy(r *http.Request) bool {
	if peerTrusted(r, a.proxies) {
		return false
	}
	for _, h := range []string{"X-Forwarded-For", "X-Real-Ip", "Forwarded", "X-Forwarded-Proto", "X-Forwarded-Host"} {
		if r.Header.Get(h) != "" {
			a.warnProxy.Do(func() {
				a.log.WarnContext(r.Context(), "request forwarded by a proxy that is not declared: its clients count as remote until PROTOFLIX_TRUSTED_PROXIES lists it")
			})
			return true
		}
	}
	return false
}

// withPassword guards a route that receives a password (or another secret
// typed by a person): from outside the home over plain HTTP, anyone on the way
// (a hotel Wi-Fi, a 4G operator) would read it. Refused unless the
// administrator allows it, before the body is read (audit V1, 10.3, the
// owner's choice of 2026-12-10); allowed, it is said in the log.
func (a *authAPI) withPassword(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if a.plainPasswordRefused(w, r) {
			return
		}
		h(w, r)
	}
}

// plainPasswordRefused answers 403 https_required, and reports true, for a password from outside
// the home over plain HTTP that the administrator has not allowed. For a route where only some
// requests carry a password (unlocking a remembered account: password or quick code).
func (a *authAPI) plainPasswordRefused(w http.ResponseWriter, r *http.Request) bool {
	meta := a.meta(r)
	if meta.Network != identity.NetworkRemote || a.isHTTPS(r) {
		return false
	}
	if !a.plainFromOutside {
		writeProblem(w, r, apierror.New(http.StatusForbidden, apierror.CodeHTTPSRequired,
			"From outside the home, a password goes only over HTTPS: put the server behind HTTPS, or ask its administrator."))
		return true
	}
	a.warnClear(r, meta)
	return false
}

// warnClear says, at most once an hour, that a password came from outside the home over plain HTTP:
// anyone on the way (a hotel Wi-Fi, a 4G operator) read it (audit V1, 10.3).
func (a *authAPI) warnClear(r *http.Request, meta identity.RequestMeta) {
	if meta.Network != identity.NetworkRemote || a.isHTTPS(r) {
		return
	}
	now := time.Now().Unix()
	last := a.clearWarnedAt.Load()
	if now-last < 3600 || !a.clearWarnedAt.CompareAndSwap(last, now) {
		return
	}
	a.log.WarnContext(r.Context(), "a password came from outside the home over plain HTTP: anyone on its way could read it; put the server behind HTTPS (a reverse proxy, or the TLS of your box)",
		slog.String("route", r.Pattern))
}

// isHTTPS reports whether the client reached us over TLS, directly or
// through a trusted proxy.
func (a *authAPI) isHTTPS(r *http.Request) bool {
	if r.TLS != nil {
		return true
	}
	return peerTrusted(r, a.proxies) && strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https")
}

func cookieName(base string, secure bool) string {
	if secure {
		return "__Host-" + base
	}
	return base
}

// readCookie reads one of our cookies. Over HTTPS only the __Host- name counts: a cookie without
// the prefix can be set by a sibling subdomain or over plain HTTP, and would fix a session the
// browser never chose (audit V1, 1.4). Over plain HTTP both are read, as before.
func (a *authAPI) readCookie(r *http.Request, base string) string {
	names := []string{"__Host-" + base, base}
	if a.isHTTPS(r) {
		names = names[:1]
	}
	for _, name := range names {
		if c, err := r.Cookie(name); err == nil && c.Value != "" {
			return c.Value
		}
	}
	return ""
}

func (a *authAPI) setCookie(w http.ResponseWriter, r *http.Request, base, value string, expires time.Time, httpOnly bool) {
	secure := a.isHTTPS(r)
	c := &http.Cookie{Name: cookieName(base, secure), Value: value, Path: "/", Secure: secure,
		HttpOnly: httpOnly, SameSite: http.SameSiteLaxMode}
	if expires.IsZero() {
		c.MaxAge = -1
	} else {
		c.Expires = expires
	}
	http.SetCookie(w, c)
}

// bearerToken returns the token of an "Authorization: Bearer" header.
func bearerToken(r *http.Request) (string, bool) {
	h := r.Header.Get("Authorization")
	if len(h) > 7 && strings.EqualFold(h[:7], "bearer ") {
		return strings.TrimSpace(h[7:]), true
	}
	return "", false
}

func (a *authAPI) deviceSecret(r *http.Request) string {
	if s := r.Header.Get(headerDeviceSecret); s != "" {
		return s
	}
	return a.readCookie(r, cookieDevice)
}

// authed wraps a handler that needs an authenticated caller.
func (a *authAPI) authed(h func(http.ResponseWriter, *http.Request, identity.Principal)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, isBearer := bearerToken(r)
		if !isBearer {
			token = a.readCookie(r, cookieSession)
		}
		p, err := a.svc.Authenticate(r.Context(), token, a.meta(r))
		if err != nil {
			a.writeError(w, r, err)
			return
		}
		ctx := context.WithValue(withPrincipalLog(r.Context(), p), principalKey{}, p)
		h(w, r.WithContext(ctx), p)
	}
}

// withPrincipalLog marks the logs of the request with its caller: the
// account and session ids (opaque, the ones the API shows), never a name.
func withPrincipalLog(ctx context.Context, p identity.Principal) context.Context {
	var as []slog.Attr
	if p.AccountID != (id.ID{}) {
		as = append(as, slog.String(logging.KeyAccountID, id.Encode(id.Account, p.AccountID)))
	}
	if p.SessionID != (id.ID{}) {
		as = append(as, slog.String(logging.KeySessionID, id.Encode(id.Session, p.SessionID)))
	}
	if p.Peer != "" {
		as = append(as, slog.String("peer", p.Peer))
	}
	return logging.With(ctx, as...)
}

// withCSRF protects cookie-authenticated browsers against cross-site
// requests. Requests carrying an Authorization header (native clients) are
// not exposed to CSRF and pass. Browser requests with an unsafe method must:
//  1. come from an allowed origin (Origin, or Referer when Origin is absent);
//  2. when a session cookie is present, echo the CSRF cookie in X-CSRF-Token
//     (double submit).
func (a *authAPI) withCSRF(mux *http.ServeMux, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
			next.ServeHTTP(w, r)
			return
		}
		// Linked servers sign each request and send no cookie (ADR 0050).
		if _, isBearer := bearerToken(r); isBearer || !strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/api/v1/federation/peer/") {
			next.ServeHTTP(w, r)
			return
		}
		reject := func(p apierror.Problem) {
			// Record the matched route so logs and metrics name it, not "unmatched".
			_, r.Pattern = mux.Handler(r)
			writeProblem(w, r, p)
		}
		// An app come home through the boxes (ADR 0067) names the server's address, in http, as its origin, while
		// the request counts as HTTPS: it is no browser, and was proven by its device's key.
		if !federation.ViaAway(r.Context()) && !a.originAllowed(r) {
			reject(apierror.New(http.StatusForbidden, "csrf_rejected", "Cross-site request rejected"))
			return
		}
		if a.readCookie(r, cookieSession) != "" {
			want := a.readCookie(r, cookieCSRF)
			got := r.Header.Get(headerCSRF)
			if want == "" || subtle.ConstantTimeCompare([]byte(got), []byte(want)) != 1 {
				reject(apierror.New(http.StatusForbidden, "csrf_rejected", "Missing or invalid CSRF token"))
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

func (a *authAPI) originAllowed(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		ref, err := url.Parse(r.Header.Get("Referer"))
		if err != nil || ref.Host == "" {
			return false // a browser always sends one of them on unsafe requests
		}
		origin = ref.Scheme + "://" + ref.Host
	}
	if a.allowedOrigins[origin] {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	host := r.Host
	if peerTrusted(r, a.proxies) {
		if fh := r.Header.Get("X-Forwarded-Host"); fh != "" {
			host = fh
		}
	}
	scheme := "http"
	if a.isHTTPS(r) {
		scheme = "https"
	}
	return strings.EqualFold(u.Host, host) && u.Scheme == scheme
}

// newCSRFToken returns a random double-submit token.
func newCSRFToken() string {
	b := make([]byte, 24)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// ---------- errors ----------

var identityStatus = map[string]int{
	"unauthenticated":           http.StatusUnauthorized,
	"session_expired":           http.StatusUnauthorized,
	"session_locked":            http.StatusUnauthorized,
	"invalid_credentials":       http.StatusUnauthorized,
	"forbidden":                 http.StatusForbidden,
	"confirmation_required":     http.StatusPreconditionRequired,
	"cannot_delete_self":        http.StatusConflict,
	"remote_access_denied":      http.StatusForbidden,
	"quick_code_not_allowed":    http.StatusForbidden,
	"password_required":         http.StatusForbidden,
	"not_found":                 http.StatusNotFound,
	"device_unknown":            http.StatusNotFound,
	"setup_done":                http.StatusConflict,
	"setup_token_invalid":       http.StatusForbidden,
	"email_taken":               http.StatusConflict,
	"last_admin":                http.StatusConflict,
	"invitation_expired":        http.StatusGone,
	"sign_in_link_expired":      http.StatusGone,
	"sign_in_link_used":         http.StatusGone,
	"password_reset_invalid":    http.StatusGone,
	"quick_code_locked":         http.StatusLocked,
	"second_factor_required":    http.StatusUnauthorized,
	"second_factor_invalid":     http.StatusUnauthorized,
	"second_factor_expired":     http.StatusUnauthorized,
	"second_factor_enabled":     http.StatusConflict,
	"second_factor_not_enabled": http.StatusConflict,
	"second_factor_unreadable":  http.StatusConflict,
	"rate_limited":              http.StatusTooManyRequests,
	"validation_failed":         http.StatusUnprocessableEntity,
}

// writeError maps domain errors to problem+json. Unknown errors become a
// 500 whose detail stays in the server log only.
func (a *authAPI) writeError(w http.ResponseWriter, r *http.Request, err error) {
	writeDomainError(w, r, a.log, err)
}

// CodedError is implemented by domain errors of any package (identity,
// livetv…) that carry a stable API code and an HTTP status. Domain
// packages implement it without importing net/http: status is an int.
type CodedError interface {
	error
	ErrorCode() string
	HTTPStatus() int
}

// codeLibraryReadOnly: a write into a library folder the server may not
// write (EROFS).
const codeLibraryReadOnly = "library_read_only"

// writeDomainError maps domain errors to problem+json. Unknown errors become
// a 500 whose detail stays in the server log only.
func writeDomainError(w http.ResponseWriter, r *http.Request, log *slog.Logger, err error) {
	// A password sign-in waiting for its code (ADR 0060): the problem carries the challenge to answer.
	var ch *identity.SecondFactorChallenge
	if errors.As(err, &ch) {
		p := apierror.New(http.StatusUnauthorized, apierror.Code(identity.ErrSecondFactorRequired.Code), identity.ErrSecondFactorRequired.Message)
		p.CorrelationID = CorrelationID(r.Context())
		w.Header().Set("Content-Type", "application/problem+json")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(p.Status)
		_ = json.NewEncoder(w).Encode(struct {
			apierror.Problem
			Challenge string    `json:"challenge"`
			ExpiresAt time.Time `json:"expires_at"`
		}{p, ch.Token, ch.ExpiresAt})
		return
	}
	var ce CodedError
	if errors.As(err, &ce) {
		var ra interface{ RetryAfter() time.Duration }
		if errors.As(err, &ra) && ra.RetryAfter() > 0 {
			w.Header().Set("Retry-After", fmt.Sprint(int(math.Ceil(ra.RetryAfter().Seconds()))))
		}
		if ce.HTTPStatus() >= 500 {
			// The server's side failed (a transcoder missing, a source
			// unreachable): the user sees the code, the admin needs the line.
			logRequestError(r, log, slog.LevelWarn, "request failed", err, ce.HTTPStatus(), ce.ErrorCode())
		}
		writeProblem(w, r, apierror.New(ce.HTTPStatus(), apierror.Code(ce.ErrorCode()), ce.Error()))
		return
	}
	var ie *identity.Error
	if errors.As(err, &ie) {
		status, ok := identityStatus[ie.Code]
		if !ok {
			status = http.StatusBadRequest
		}
		p := apierror.New(status, apierror.Code(ie.Code), ie.Message)
		p.Errors, p.ErrorCodes = ie.Fields, ie.FieldCodes
		if ie.RetryAfter > 0 {
			w.Header().Set("Retry-After", fmt.Sprint(int(math.Ceil(ie.RetryAfter.Seconds()))))
		}
		writeProblem(w, r, p)
		return
	}
	if errors.Is(err, context.Canceled) {
		return // client went away
	}
	if errors.Is(err, syscall.EROFS) {
		// A library folder the server may not write: the unit's
		// ProtectSystem=strict without a ReadWritePaths= for it, or a disk
		// mounted read-only. Said as such, not as a 500 (audit V1, 10.1);
		// the path stays in the log, for the admin.
		logRequestError(r, log, slog.LevelWarn, "request failed: folder read-only for the server", err, http.StatusConflict, codeLibraryReadOnly)
		writeProblem(w, r, apierror.New(http.StatusConflict, codeLibraryReadOnly, "The server may not write to this library's folder"))
		return
	}
	logRequestError(r, log, slog.LevelError, "request failed", err, http.StatusInternalServerError, string(apierror.CodeInternal))
	writeProblem(w, r, apierror.New(http.StatusInternalServerError, apierror.CodeInternal, "Internal server error"))
}

// logRequestError writes the line an admin needs to trace an error a user
// saw: the correlation_id shown in the answer (from the context, with the
// caller's account and session), the route and its ids, the status, the
// code, and the error with its causes. The line's call site is the handler
// that gave up, not the helpers between it and here.
func logRequestError(r *http.Request, log *slog.Logger, level slog.Level, msg string, err error, status int, code string) {
	if log == nil || !log.Enabled(r.Context(), level) {
		return
	}
	attrs := []slog.Attr{
		slog.String("method", r.Method),
		slog.String("route", routeOf(r.Pattern)),
		slog.Int("status", status),
		slog.String("code", code),
	}
	attrs = append(attrs, routeIDs(r)...)
	attrs = append(attrs, slog.Any(logging.KeyError, err)) // + error_types, error_class (logging)
	rec := slog.NewRecord(time.Now(), level, msg, handlerPC())
	rec.AddAttrs(attrs...)
	_ = log.Handler().Handle(r.Context(), rec)
}

// handlerPC is the first caller outside the error helpers of this package.
func handlerPC() uintptr {
	var pcs [12]uintptr
	n := runtime.Callers(3, pcs[:]) // runtime.Callers, handlerPC, logRequestError
	frames := runtime.CallersFrames(pcs[:n])
	first := uintptr(0)
	for {
		f, more := frames.Next()
		if first == 0 {
			first = f.PC
		}
		if !errorHelper(f.Function) {
			return f.PC
		}
		if !more {
			return first
		}
	}
}

func errorHelper(fn string) bool {
	for _, s := range []string{".writeDomainError", ".writeError", ".logRequestError", ".fail", ".writeJobError", ".noClient", ".reply", ".respondInstalled"} {
		if strings.HasSuffix(fn, s) {
			return true
		}
	}
	return false
}

// routeIDs returns the route's id parameters ({itemId}, {libraryId}…). Only
// names ending in "Id" or "ID": other parameters may be tokens or codes.
func routeIDs(r *http.Request) []slog.Attr {
	var out []slog.Attr
	pat := r.Pattern
	for {
		i := strings.IndexByte(pat, '{')
		if i < 0 {
			return out
		}
		j := strings.IndexByte(pat[i:], '}')
		if j < 0 {
			return out
		}
		name := strings.TrimSuffix(pat[i+1:i+j], "...")
		pat = pat[i+j+1:]
		if !(strings.HasSuffix(name, "Id") || strings.HasSuffix(name, "ID") || name == "id") {
			continue
		}
		if v := r.PathValue(name); v != "" {
			out = append(out, slog.String("route."+name, truncate(v, 64)))
		}
	}
}

func writeProblem(w http.ResponseWriter, r *http.Request, p apierror.Problem) {
	apierror.Write(w, CorrelationID(r.Context()), p)
}

// ---------- JSON input ----------

const maxJSONBody = 64 << 10

// decodeJSON reads one JSON object, rejecting unknown fields, trailing data
// and bodies over 64 KiB.
func decodeJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	return decodeJSONUpTo(w, r, v, maxJSONBody)
}

func decodeJSONUpTo(w http.ResponseWriter, r *http.Request, v any, limit int64) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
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

func jsonErrorDetail(err error) string {
	var mbe *http.MaxBytesError
	if errors.As(err, &mbe) {
		return "body too large"
	}
	msg := err.Error()
	if len(msg) > 200 {
		msg = msg[:200]
	}
	return msg
}

func badRequest(detail string) apierror.Problem {
	p := apierror.New(http.StatusBadRequest, apierror.CodeBadRequest, "Bad request")
	p.Detail = detail
	return p
}

func notFoundProblem() apierror.Problem {
	return apierror.New(http.StatusNotFound, apierror.CodeNotFound, "Resource not found")
}
