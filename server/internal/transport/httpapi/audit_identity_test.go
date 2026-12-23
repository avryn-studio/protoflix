package httpapi

import (
	"bytes"
	"context"
	"crypto/tls"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/platform/totp"
)

// quickAdmin signs the administrator in on a TV, sets a quick code, locks, and opens the session
// again by that code: what someone who saw the four digits gets.
func quickAdmin(t *testing.T, e *jobsEnv) map[string]string {
	t.Helper()
	_, _, adminID, _ := e.tokens()
	ctx := context.Background()
	meta := identity.RequestMeta{ClientIP: netip.MustParseAddr("192.168.1.2"), Network: identity.NetworkLocal}
	g, err := e.svc.Login(ctx, "a@example.test", "correct horse battery", identity.DeviceInfo{Name: "tv", Client: "test"}, "", meta)
	if err != nil {
		t.Fatal(err)
	}
	p, err := e.svc.Authenticate(ctx, g.Token, meta)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.SetQuickCode(ctx, p, "2468"); err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Logout(ctx, p, false); err != nil {
		t.Fatal(err)
	}
	u, err := e.svc.Unlock(ctx, g.DeviceSecret, adminID, "quick_code", "2468", meta)
	if err != nil {
		t.Fatal(err)
	}
	h := map[string]string{"Authorization": "Bearer " + u.Token}
	expect(t, e.do(req{method: "GET", path: "/api/v1/accounts", header: h}), http.StatusForbidden, "forbidden")
	return h
}

func bearerOf(t *testing.T, w interface{ Bytes() []byte }) map[string]string {
	t.Helper()
	var g struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(w.Bytes(), &g)
	if g.Token == "" {
		t.Fatalf("no session: %s", w.Bytes())
	}
	return map[string]string{"Authorization": "Bearer " + g.Token}
}

// Audit V1, 1.5: a session opened by quick code must not hand a full administrator session to
// another device, by a sign-in link or by approving a pairing.
func TestAQuickCodeSessionCannotPassOnAdministration(t *testing.T) {
	e := newJobsEnv(t)
	quick := quickAdmin(t, e)

	_, token := createSignInLink(t, e.idEnv, quick)
	w := e.do(req{method: "POST", path: "/api/v1/auth/sign-in-links/redeem", body: redeem(token), origin: self})
	expect(t, w, http.StatusCreated, "")
	phone := bearerOf(t, w.Body)
	expect(t, e.do(req{method: "GET", path: "/api/v1/accounts", header: phone}), http.StatusForbidden, "forbidden")

	code, poll := startPairing(t, e.idEnv)
	expect(t, e.do(req{method: "POST", path: "/api/v1/me/pairings", body: `{"code":"` + code + `"}`, header: quick}), http.StatusOK, "")
	w = e.do(req{method: "POST", path: "/api/v1/auth/pairings/poll", body: `{"poll_token":"` + poll + `"}`, origin: self})
	expect(t, w, http.StatusCreated, "")
	tv := bearerOf(t, w.Body)
	expect(t, e.do(req{method: "GET", path: "/api/v1/accounts", header: tv}), http.StatusForbidden, "forbidden")
}

// Audit V1, 1.4: over HTTPS only the __Host- cookies count. A cookie without the prefix can be
// set by a sibling subdomain or over plain HTTP, and would fix a session the browser never chose.
func TestOverHTTPSOnlyHostCookiesCount(t *testing.T) {
	e := newIDEnv(t)
	auth := nativeSession(t, e)
	token := strings.TrimPrefix(auth["Authorization"], "Bearer ")
	get := func(name string) int {
		r := httptest.NewRequest("GET", "https://"+serverHost+"/api/v1/me", nil)
		r.RemoteAddr = homeAddr
		r.TLS = &tls.ConnectionState{}
		r.AddCookie(&http.Cookie{Name: name, Value: token})
		w := httptest.NewRecorder()
		e.h.ServeHTTP(w, r)
		return w.Code
	}
	if c := get("__Host-protoflix_session"); c != http.StatusOK {
		t.Fatalf("__Host- cookie over HTTPS: %d", c)
	}
	if c := get("protoflix_session"); c != http.StatusUnauthorized {
		t.Fatalf("unprefixed cookie over HTTPS: %d, want 401", c)
	}
}

// Audit V1, 1.12: an app's error that quotes a media address or a header leaves no token in the logs.
func TestClientErrorsHideTokens(t *testing.T) {
	in := `unexpected end of stream on http://h:8097/api/v1/media/s/AbC_d-9/file?x=1&token=s3cr3t "Bearer abc.def"`
	got := hideSecrets(in)
	for _, secret := range []string{"AbC_d-9", "s3cr3t", "abc.def"} {
		if strings.Contains(got, secret) {
			t.Fatalf("%q kept %q", got, secret)
		}
	}
	if !strings.Contains(got, "/media/s/…/file") {
		t.Fatalf("the place is gone: %q", got)
	}
}

// Audit V1, 1.1 (the owner's decision, 2026-11-29): another administrator's account is the business
// of the owner alone, who created the server. A second administrator cannot reset its password, nor
// demote, disable, restrict or delete it to get there.
func TestOnlyTheOwnerActsOnAnotherAdministrator(t *testing.T) {
	e := newJobsEnv(t)
	owner, second, ownerID, secondID := e.tokens()
	ownerPath, secondPath := "/api/v1/accounts/"+id.Encode(id.Account, ownerID), "/api/v1/accounts/"+id.Encode(id.Account, secondID)
	expect(t, e.do(req{method: "PATCH", path: secondPath, body: `{"role":"admin","password":"correct horse battery"}`, header: owner}), http.StatusOK, "")

	expect(t, e.do(req{method: "POST", path: ownerPath + "/password-resets", header: second}), http.StatusForbidden, "forbidden")
	expect(t, e.do(req{method: "PATCH", path: ownerPath, body: `{"role":"adult"}`, header: second}), http.StatusForbidden, "forbidden")
	expect(t, e.do(req{method: "PATCH", path: ownerPath, body: `{"state":"disabled"}`, header: second}), http.StatusForbidden, "forbidden")
	expect(t, e.do(req{method: "PUT", path: ownerPath + "/policy", header: second,
		body: `{"all_libraries":true,"age_limit":"none","remote_access":false,"remote_max_quality":"original","quick_code_allowed":true}`}), http.StatusForbidden, "forbidden")
	expect(t, e.do(req{method: "DELETE", path: ownerPath, header: map[string]string{"Authorization": second["Authorization"],
		"X-Confirm-Delete": id.Encode(id.Account, ownerID)}}), http.StatusForbidden, "forbidden")

	// The list says who the owner is, once.
	w := e.do(req{method: "GET", path: "/api/v1/accounts", header: second})
	expect(t, w, http.StatusOK, "")
	var list []struct {
		ID    string `json:"id"`
		Owner bool   `json:"owner"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &list)
	owners := 0
	for _, a := range list {
		if a.Owner {
			owners++
			if a.ID != id.Encode(id.Account, ownerID) {
				t.Fatalf("owner = %s", a.ID)
			}
		}
	}
	if owners != 1 {
		t.Fatalf("%d owners in %s", owners, w.Body)
	}

	// The owner still can, and a second administrator still manages itself.
	expect(t, e.do(req{method: "POST", path: secondPath + "/password-resets", header: owner, body: `{"password":"correct horse battery"}`}), http.StatusCreated, "")
	expect(t, e.do(req{method: "GET", path: "/api/v1/accounts", header: second}), http.StatusOK, "")
}

func testBox(t *testing.T) *secretbox.Box {
	t.Helper()
	box, err := secretbox.New(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	return box
}

// ADR 0060: double authentication, from turning it on to signing in with it, and the ways around it
// that must stay closed.
func TestDoubleAuthentication(t *testing.T) {
	e := newJobsEnv(t)
	admin, member, adminID, memberID := e.tokens()
	_ = memberID
	pw := `{"password":"correct horse battery"}`

	// Turning it on needs the password, then a first right code; the codes of secours come once.
	expect(t, e.do(req{method: "POST", path: "/api/v1/me/second-factor", body: `{"password":"nope"}`, header: admin}), http.StatusUnauthorized, "invalid_credentials")
	w := e.do(req{method: "POST", path: "/api/v1/me/second-factor", body: pw, header: admin})
	expect(t, w, http.StatusCreated, "")
	var enrol struct {
		Secret string `json:"secret"`
		URI    string `json:"otpauth_uri"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &enrol)
	if enrol.Secret == "" || !strings.HasPrefix(enrol.URI, "otpauth://totp/ProtoFlix:") {
		t.Fatalf("enrolment: %s", w.Body)
	}
	expect(t, e.do(req{method: "POST", path: "/api/v1/me/second-factor/confirm", body: `{"code":"000000"}`, header: admin}), http.StatusUnauthorized, "second_factor_invalid")
	// The clock of the test service is the real one: a code of the step before, now and after works.
	code := func() string { c, _ := totp.Code(enrol.Secret, time.Now()); return c }
	w = e.do(req{method: "POST", path: "/api/v1/me/second-factor/confirm", body: `{"code":"` + code() + `"}`, header: admin})
	expect(t, w, http.StatusOK, "")
	var rec struct {
		Codes []string `json:"recovery_codes"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &rec)
	if len(rec.Codes) != 10 {
		t.Fatalf("recovery codes: %s", w.Body)
	}
	if w := e.do(req{method: "GET", path: "/api/v1/me", header: admin}); !strings.Contains(w.Body.String(), `"second_factor":true`) {
		t.Fatalf("me: %s", w.Body)
	}

	// The password alone opens no session: a challenge waits for the code.
	login := `{"email":"a@example.test","password":"correct horse battery","session_mode":"token","device":{"name":"Pixel","client":"protoflix-mobile"}}`
	challenge := func() string {
		t.Helper()
		w := e.do(req{method: "POST", path: "/api/v1/auth/login", body: login, origin: self})
		expect(t, w, http.StatusUnauthorized, "second_factor_required")
		if strings.Contains(w.Body.String(), `"token"`) {
			t.Fatalf("a session with the challenge: %s", w.Body)
		}
		var c struct {
			Challenge string `json:"challenge"`
		}
		_ = json.Unmarshal(w.Body.Bytes(), &c)
		if len(c.Challenge) < 40 {
			t.Fatalf("challenge: %s", w.Body)
		}
		return c.Challenge
	}
	answer := func(ch, code string) *httptest.ResponseRecorder {
		return e.do(req{method: "POST", path: "/api/v1/auth/second-factor", origin: self,
			body: `{"challenge":"` + ch + `","code":"` + code + `","session_mode":"token"}`})
	}
	ch := challenge()
	expect(t, answer(ch, "123456"), http.StatusUnauthorized, "second_factor_invalid")
	expect(t, answer("forged", code()), http.StatusUnauthorized, "second_factor_expired")
	// The code just used to turn it on does not serve twice; a recovery code does, once.
	expect(t, answer(ch, code()), http.StatusUnauthorized, "second_factor_invalid")
	w = answer(ch, strings.ToUpper(rec.Codes[0]))
	expect(t, w, http.StatusCreated, "")
	phone := bearerOf(t, w.Body)
	expect(t, e.do(req{method: "GET", path: "/api/v1/accounts", header: phone}), http.StatusOK, "")
	expect(t, answer(ch, rec.Codes[1]), http.StatusUnauthorized, "second_factor_expired") // the challenge is spent
	expect(t, answer(challenge(), rec.Codes[0]), http.StatusUnauthorized, "second_factor_invalid")

	// An administrator's reset code changes the password but still asks for the code.
	w = e.do(req{method: "POST", path: "/api/v1/accounts/" + id.Encode(id.Account, adminID) + "/password-resets", header: admin,
		body: `{"password":"correct horse battery"}`})
	expect(t, w, http.StatusCreated, "")
	var reset struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &reset)
	w = e.do(req{method: "POST", path: "/api/v1/auth/password-resets/redeem", origin: self,
		body: `{"code":"` + reset.Code + `","password":"a brand new passphrase","session_mode":"token","device":{"name":"Pixel","client":"protoflix-mobile"}}`})
	expect(t, w, http.StatusUnauthorized, "second_factor_required")

	// The member cannot turn it off for the admin; the admin turns it off with the password.
	expect(t, e.do(req{method: "DELETE", path: "/api/v1/accounts/" + id.Encode(id.Account, adminID) + "/second-factor", header: member}), http.StatusForbidden, "forbidden")
	expect(t, e.do(req{method: "POST", path: "/api/v1/me/second-factor/disable", body: `{"password":"a brand new passphrase"}`, header: phone}), http.StatusUnauthorized, "unauthenticated") // the reset closed every session
}

// ADR 0060: five wrong codes end a challenge, and the throttle then holds the address and the account.
func TestASecondFactorChallengeEndsAfterFiveWrongCodes(t *testing.T) {
	e := newJobsEnv(t)
	admin, _, _, _ := e.tokens()
	w := e.do(req{method: "POST", path: "/api/v1/me/second-factor", body: `{"password":"correct horse battery"}`, header: admin})
	var enrol struct {
		Secret string `json:"secret"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &enrol)
	c, _ := totp.Code(enrol.Secret, time.Now())
	expect(t, e.do(req{method: "POST", path: "/api/v1/me/second-factor/confirm", body: `{"code":"` + c + `"}`, header: admin}), http.StatusOK, "")
	w = e.do(req{method: "POST", path: "/api/v1/auth/login", origin: self,
		body: `{"email":"a@example.test","password":"correct horse battery","session_mode":"token","device":{"name":"Pixel","client":"protoflix-mobile"}}`})
	var ch struct {
		Challenge string `json:"challenge"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &ch)
	answer := func() *httptest.ResponseRecorder {
		return e.do(req{method: "POST", path: "/api/v1/auth/second-factor", origin: self,
			body: `{"challenge":"` + ch.Challenge + `","code":"999999","session_mode":"token"}`})
	}
	for range 4 {
		expect(t, answer(), http.StatusUnauthorized, "second_factor_invalid")
	}
	expect(t, answer(), http.StatusUnauthorized, "second_factor_expired")
	// The address had five failures free; the sixth guess counts, the seventh waits.
	expect(t, answer(), http.StatusUnauthorized, "second_factor_expired")
	expect(t, answer(), http.StatusTooManyRequests, "rate_limited")
}

// Audit V1, 2.6: every API answer has the defences that cost nothing; HSTS only over HTTPS.
func TestEveryAnswerHasTheBaseHeaders(t *testing.T) {
	e := newIDEnv(t)
	get := func(tlsOn bool) http.Header {
		r := httptest.NewRequest("GET", "http://"+serverHost+"/api/v1/server/info", nil)
		r.RemoteAddr = homeAddr
		if tlsOn {
			r.TLS = &tls.ConnectionState{}
		}
		w := httptest.NewRecorder()
		e.h.ServeHTTP(w, r)
		return w.Result().Header
	}
	h := get(false)
	if h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") != apiCSP || h.Get("Referrer-Policy") != "same-origin" {
		t.Fatalf("headers: %v", h)
	}
	if h.Get("Strict-Transport-Security") != "" {
		t.Fatal("HSTS over plain HTTP")
	}
	if get(true).Get("Strict-Transport-Security") == "" {
		t.Fatal("no HSTS over HTTPS")
	}
}

// Audit V1, 2.8: an account holds a bounded number of event streams, and gets them back as they close.
func TestEventStreamsAreBounded(t *testing.T) {
	var c streamCount
	a, b := id.New(), id.New()
	var releases []func()
	for range maxStreamsPerAccount {
		rel, ok := c.take(a)
		if !ok {
			t.Fatal("refused under the limit")
		}
		releases = append(releases, rel)
	}
	if _, ok := c.take(a); ok {
		t.Fatal("one stream too many for an account")
	}
	if _, ok := c.take(b); !ok {
		t.Fatal("another account is refused")
	}
	releases[0]()
	if _, ok := c.take(a); !ok {
		t.Fatal("a closed stream was not given back")
	}
}

// Audit V1, 2.2: a job on an account's private space (a scan of its folder, a download into it) shows to
// that account alone, administrators included, in the list as by id.
func TestPrivateJobsStayWithTheirAccount(t *testing.T) {
	e := newJobsEnv(t)
	admin, adult, _, adultID := e.tokens()
	ctx := context.Background()
	privateLib := id.Encode(id.Library, id.New())
	e.q.SetPrivacy(func(_ context.Context, j jobs.Job) (*id.ID, error) {
		if j.Subject != nil && j.Subject.LibraryID == privateLib {
			return &adultID, nil
		}
		return nil, nil
	})
	priv, _, _ := e.q.Enqueue(ctx, jobs.EnqueueRequest{Type: "library.scan", Label: "Analyse de /srv/prive/x", Owner: &adultID,
		Subject: &jobs.Subject{Kind: "source", ID: "src_x", LibraryID: privateLib}})
	shared, _, _ := e.q.Enqueue(ctx, jobs.EnqueueRequest{Type: "library.scan", Label: "Analyse de Films"})
	ids := func(h map[string]string) string {
		w := e.do(req{method: "GET", path: "/api/v1/jobs", header: h})
		expect(t, w, http.StatusOK, "")
		return w.Body.String()
	}
	privID, sharedID := id.Encode(id.Job, priv.ID), id.Encode(id.Job, shared.ID)
	if got := ids(admin); strings.Contains(got, privID) || !strings.Contains(got, sharedID) {
		t.Fatalf("admin's list: %s", got)
	}
	if got := ids(adult); !strings.Contains(got, privID) {
		t.Fatalf("the owner's list: %s", got)
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/jobs/" + privID, header: admin}), http.StatusNotFound, "not_found")
	expect(t, e.do(req{method: "POST", path: "/api/v1/jobs/" + privID + "/cancel", header: admin}), http.StatusNotFound, "not_found")
	expect(t, e.do(req{method: "GET", path: "/api/v1/jobs/" + privID, header: adult}), http.StatusOK, "")
}
