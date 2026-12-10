package club

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/identity"
)

// ----- the test world -----

type mails struct {
	mu   sync.Mutex
	sent []struct{ to, subject, body string }
}

func (m *mails) Send(to, subject, body string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent = append(m.sent, struct{ to, subject, body string }{to, subject, body})
	return nil
}

func (m *mails) count() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.sent)
}

// last gives the last mail to an address, and the token after key= in it.
func (w *world) last(to, key string) (string, string) {
	w.t.Helper()
	w.s.WaitMail()
	w.mail.mu.Lock()
	defer w.mail.mu.Unlock()
	for i := len(w.mail.sent) - 1; i >= 0; i-- {
		if m := w.mail.sent[i]; m.to == to {
			tok := ""
			if key != "" {
				if x := regexp.MustCompile(regexp.QuoteMeta(key) + `=([A-Za-z0-9_.-]+)`).FindStringSubmatch(m.body); x != nil {
					tok = x[1]
				}
			}
			return m.body, tok
		}
	}
	w.t.Fatalf("no mail to %s", to)
	return "", ""
}

type clock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

type world struct {
	t     *testing.T
	s     *Service
	h     *Handler
	srv   *httptest.Server
	mail  *mails
	clock *clock
}

var cheap = identity.Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}

func newService(t *testing.T) (*Service, *mails, *clock) {
	t.Helper()
	c := &clock{t: time.Date(2026, 11, 10, 12, 0, 0, 0, time.UTC)}
	m := &mails{}
	key := bytes.Repeat([]byte{7}, 32)
	s, err := New(t.Context(), Options{Dir: t.TempDir(), SiteURL: "https://protoflix.club", Mailer: m, Now: c.now, Key: key,
		Hasher: identity.NewHasher(cheap, 4)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s, m, c
}

func newWorld(t *testing.T) *world {
	s, m, c := newService(t)
	w := &world{t: t, s: s, mail: m, clock: c}
	w.srv = httptest.NewUnstartedServer(nil)
	w.h = &Handler{S: s, Origins: []string{"http://" + w.srv.Listener.Addr().String()}, Insecure: true}
	w.srv.Config.Handler = w.h.Routes()
	w.srv.Start()
	t.Cleanup(w.srv.Close)
	return w
}

type client struct {
	w      *world
	c      *http.Client
	origin string
	bearer string
}

func (w *world) client() *client {
	jar, _ := cookiejar.New(nil)
	return &client{w: w, c: &http.Client{Jar: jar}, origin: w.srv.URL}
}

// do sends a request; out, when not nil, receives the JSON answer.
func (c *client) do(method, path string, body any, out any) int {
	c.w.t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, c.w.srv.URL+path, r)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.origin != "" {
		req.Header.Set("Origin", c.origin)
	}
	if c.bearer != "" {
		req.Header.Set("Authorization", "Bearer "+c.bearer)
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) Firefox/140.0")
	res, err := c.c.Do(req)
	if err != nil {
		c.w.t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	if out != nil {
		if err := json.Unmarshal(b, out); err != nil {
			c.w.t.Fatalf("%s %s: %d %s", method, path, res.StatusCode, b)
		}
	}
	return res.StatusCode
}

type apiError struct {
	Error struct{ Code, Message string } `json:"error"`
}

// fail expects an error with a status and a code.
func (c *client) fail(method, path string, body any, status int, code string) {
	c.w.t.Helper()
	var e apiError
	if got := c.do(method, path, body, &e); got != status || e.Error.Code != code {
		c.w.t.Fatalf("%s %s: %d %q, want %d %q (%s)", method, path, got, e.Error.Code, status, code, e.Error.Message)
	}
}

func (c *client) okay(method, path string, body any, out any) {
	c.w.t.Helper()
	if out == nil {
		out = new(any)
	}
	if got := c.do(method, path, body, out); got >= 300 {
		c.w.t.Fatalf("%s %s: %d %v", method, path, got, out)
	}
}

const pw = "correct horse battery"

// member makes a verified account and signs it in.
func (w *world) member(email, name string) (*client, *Account) {
	w.t.Helper()
	a, err := w.s.CreateVerified(w.t.Context(), email, pw, name)
	if err != nil {
		w.t.Fatal(err)
	}
	c := w.client()
	c.okay("POST", "/api/account/signin", map[string]string{"email": email, "password": pw}, nil)
	return c, a
}

func (w *world) grant(accountID string, roles ...string) {
	w.t.Helper()
	err := w.s.db.WithTx(w.t.Context(), func(tx *sql.Tx) error {
		for _, r := range roles {
			if _, err := tx.Exec(`INSERT INTO account_roles (account_id, role_id) VALUES (?, ?)`, accountID, r); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		w.t.Fatal(err)
	}
}

// code gives the TOTP code of the next step: a code is never accepted twice.
func (w *world) code(secret string) string {
	w.clock.add(totpStep * time.Second)
	c, err := TOTPCode(secret, w.clock.now())
	if err != nil {
		w.t.Fatal(err)
	}
	return c
}

// enableTOTP turns TOTP on through the API and gives the secret and the codes.
func (w *world) enableTOTP(c *client) (string, []string) {
	w.t.Helper()
	var start struct{ Secret, URI string }
	// A session alone does not set up TOTP: the password is asked (audit V1, 9.1).
	if got := c.do("POST", "/api/account/totp/start", map[string]string{"password": "pas le bon"}, nil); got != 403 {
		w.t.Fatalf("totp/start with a wrong password: %d", got)
	}
	c.okay("POST", "/api/account/totp/start", map[string]string{"password": pw}, &start)
	if !strings.HasPrefix(start.URI, "otpauth://totp/ProtoFlix:") || !strings.Contains(start.URI, "issuer=ProtoFlix") {
		w.t.Fatalf("uri %s", start.URI)
	}
	var codes struct {
		RecoveryCodes []string `json:"recovery_codes"`
	}
	c.okay("POST", "/api/account/totp/enable", map[string]string{"code": w.code(start.Secret)}, &codes)
	if len(codes.RecoveryCodes) != 10 {
		w.t.Fatalf("codes %v", codes)
	}
	return start.Secret, codes.RecoveryCodes
}

// staff makes a member of the team with TOTP, signed in and confirmed.
func (w *world) staff(email string, roles ...string) (*client, *Account, string) {
	w.t.Helper()
	c, a := w.member(email, strings.Split(email, "@")[0])
	w.grant(a.ID, roles...)
	secret, _ := w.enableTOTP(c)
	c.okay("POST", "/api/account/confirm", map[string]string{"code": w.code(secret)}, nil)
	return c, a, secret
}

// ----- TOTP -----

func TestTOTPVectors(t *testing.T) {
	// RFC 6238, appendix B, SHA-1: the last 6 of the 8 digits.
	secret := []byte("12345678901234567890")
	for _, v := range []struct {
		at   int64
		code string
	}{{59, "94287082"}, {1111111109, "07081804"}, {1111111111, "14050471"}, {1234567890, "89005924"}, {2000000000, "69279037"}, {20000000000, "65353130"}} {
		if got := hotp(secret, uint64(v.at/30)); got != v.code[2:] {
			t.Errorf("T=%d: %s, want %s", v.at, got, v.code[2:])
		}
	}
	b := b32.EncodeToString(secret)
	if c, _ := TOTPCode(b, time.Unix(59, 0)); c != "287082" {
		t.Errorf("TOTPCode %s", c)
	}
	now := time.Unix(1111111111, 0)
	cur := totpStepAt(now)
	for d, want := range map[int64]bool{-2: false, -1: true, 0: true, 1: true, 2: false} {
		code := hotp(secret, uint64(cur+d))
		if got := totpMatch(secret, code, now, 0) != 0; got != want {
			t.Errorf("skew %d: %v", d, got)
		}
	}
	// A code is not taken again, nor one older than the last used.
	if totpMatch(secret, hotp(secret, uint64(cur)), now, cur) != 0 || totpMatch(secret, hotp(secret, uint64(cur-1)), now, cur) != 0 {
		t.Error("replay")
	}
	if totpMatch(secret, "12345", now, 0) != 0 {
		t.Error("short code")
	}
}

func TestSealBinds(t *testing.T) {
	s, _, _ := newService(t)
	sealed := s.seal("acc_a", []byte("secret"))
	if got, err := s.unseal("acc_a", sealed); err != nil || string(got) != "secret" {
		t.Fatal(got, err)
	}
	if _, err := s.unseal("acc_b", sealed); err == nil {
		t.Error("a secret opened for another account")
	}
}

// ----- signing up and in -----

func TestSignUpVerifySignIn(t *testing.T) {
	w := newWorld(t)
	c := w.client()
	c.fail("GET", "/api/account", nil, 401, "signed_out")
	c.fail("POST", "/api/account/signup", map[string]string{"email": "ada@example.org", "password": "short", "name": "Ada"}, 400, "password")
	c.fail("POST", "/api/account/signup", map[string]string{"email": "ada@example.org", "password": "ada@example.org", "name": "Ada"}, 400, "password")
	var sent map[string]bool
	if got := c.do("POST", "/api/account/signup", map[string]string{"email": "Ada@Example.org", "password": pw, "name": "Ada"}, &sent); got != 201 || !sent["sent"] {
		t.Fatal(got, sent)
	}
	_, tok := w.last("ada@example.org", "verifier")
	// Not verified: no sign-in, and the same refusal as an unknown address.
	c.fail("POST", "/api/account/signin", map[string]string{"email": "ada@example.org", "password": pw}, 401, "credentials")
	var acc AccountView
	c.okay("POST", "/api/account/verify", map[string]string{"token": tok}, &acc)
	if acc.Email != "ada@example.org" || !acc.EmailVerified || acc.Staff || acc.TOTP || acc.Author != nil || acc.Roles == nil {
		t.Fatalf("%+v", acc)
	}
	c.okay("GET", "/api/account", nil, &acc)
	c.fail("POST", "/api/account/verify", map[string]string{"token": tok}, 400, "link")

	// The same answer for an address that exists; the address hears of it.
	before := w.mail.count()
	c.okay("POST", "/api/account/signup", map[string]string{"email": "ada@example.org", "password": pw, "name": "Ada"}, &sent)
	if body, _ := w.last("ada@example.org", ""); w.mail.count() != before+1 || !strings.Contains(body, "déjà un compte") {
		t.Error(body)
	}

	// Generic refusals.
	o := w.client()
	var a, b apiError
	o.do("POST", "/api/account/signin", map[string]string{"email": "nobody@example.org", "password": pw}, &a)
	o.do("POST", "/api/account/signin", map[string]string{"email": "ada@example.org", "password": "wrong password!"}, &b)
	if a != b || a.Error.Code != "credentials" {
		t.Errorf("%+v %+v", a, b)
	}
	o.okay("POST", "/api/account/signin", map[string]string{"email": "ADA@example.org", "password": pw}, &acc)
	// The session list knows both, and which is this one.
	var ses []Session
	o.okay("GET", "/api/account/sessions", nil, &ses)
	if len(ses) != 2 || ses[0].Device != "Firefox sur Linux" {
		t.Fatalf("%+v", ses)
	}
	cur := 0
	for _, x := range ses {
		if x.Current {
			cur++
		}
	}
	if cur != 1 {
		t.Error("current", ses)
	}
	o.okay("POST", "/api/account/signout", nil, nil)
	o.fail("GET", "/api/account", nil, 401, "signed_out")
}

func TestSignUpSquatter(t *testing.T) {
	w := newWorld(t)
	// Someone signs up first with an address that is not theirs.
	w.client().okay("POST", "/api/account/signup", map[string]string{"email": "eve@example.org", "password": "squatter password", "name": "Eve"}, nil)
	// The holder of the address signs up in turn, and follows the link they got.
	w.client().okay("POST", "/api/account/signup", map[string]string{"email": "eve@example.org", "password": "holder password", "name": "Ève"}, nil)
	_, tok := w.last("eve@example.org", "verifier")
	c := w.client()
	var acc AccountView
	c.okay("POST", "/api/account/verify", map[string]string{"token": tok}, &acc)
	if acc.Name != "Ève" {
		t.Error(acc.Name)
	}
	w.client().fail("POST", "/api/account/signin", map[string]string{"email": "eve@example.org", "password": "squatter password"}, 401, "credentials")
	w.client().okay("POST", "/api/account/signin", map[string]string{"email": "eve@example.org", "password": "holder password"}, nil)
}

func TestSessionRotationAndExpiry(t *testing.T) {
	w := newWorld(t)
	c, a := w.member("bob@example.org", "Bob")
	first := c.c.Jar.Cookies(mustURL(w.srv.URL))[0].Value
	c.okay("POST", "/api/account/signin", map[string]string{"email": "bob@example.org", "password": pw}, nil)
	second := c.c.Jar.Cookies(mustURL(w.srv.URL))[0].Value
	if first == second {
		t.Fatal("the session was not rotated")
	}
	if who, _ := w.s.BySession(t.Context(), first); who != nil {
		t.Error("the old session still works")
	}
	// Idle 7 days: gone.
	w.clock.add(6 * 24 * time.Hour)
	c.okay("GET", "/api/account", nil, nil)
	w.clock.add(7*24*time.Hour + time.Minute)
	c.fail("GET", "/api/account", nil, 401, "signed_out")

	// Active, but 30 days old: gone.
	c.okay("POST", "/api/account/signin", map[string]string{"email": "bob@example.org", "password": pw}, nil)
	for range 5 {
		w.clock.add(6 * 24 * time.Hour)
		c.okay("GET", "/api/account", nil, nil)
	}
	w.clock.add(1 * 24 * time.Hour)
	c.fail("GET", "/api/account", nil, 401, "signed_out")

	// A member of the team: 12 hours.
	c.okay("POST", "/api/account/signin", map[string]string{"email": "bob@example.org", "password": pw}, nil)
	w.grant(a.ID, "moderator")
	w.clock.add(11 * time.Hour)
	c.okay("GET", "/api/account", nil, nil)
	w.clock.add(2 * time.Hour)
	c.fail("GET", "/api/account", nil, 401, "signed_out")
}

func TestCookieSecure(t *testing.T) {
	s, _, _ := newService(t)
	h := &Handler{S: s, Origins: []string{"https://protoflix.club"}}
	srv := httptest.NewServer(h.Routes())
	defer srv.Close()
	if _, err := s.CreateVerified(t.Context(), "c@example.org", pw, "C"); err != nil {
		t.Fatal(err)
	}
	req, _ := http.NewRequest("POST", srv.URL+"/api/account/signin", strings.NewReader(`{"email":"c@example.org","password":"`+pw+`"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://protoflix.club")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	sc := res.Header.Get("Set-Cookie")
	for _, want := range []string{"__Host-pf_session=", "Path=/", "HttpOnly", "Secure", "SameSite=Strict"} {
		if !strings.Contains(sc, want) {
			t.Errorf("Set-Cookie %q lacks %s", sc, want)
		}
	}
	if strings.Contains(sc, "Domain") {
		t.Error("a __Host- cookie has no domain")
	}
}

func TestOriginAndJSON(t *testing.T) {
	w := newWorld(t)
	c, _ := w.member("o@example.org", "O")
	c.origin = ""
	c.fail("PATCH", "/api/account", map[string]string{"name": "X"}, 403, "origin")
	c.origin = "https://evil.example"
	c.fail("PATCH", "/api/account", map[string]string{"name": "X"}, 403, "origin")
	c.fail("POST", "/api/account/signup", map[string]string{"email": "z@example.org"}, 403, "origin")
	c.origin = w.srv.URL
	// A form, even from the site, is not JSON.
	req, _ := http.NewRequest("PATCH", w.srv.URL+"/api/account", strings.NewReader("name=X"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Origin", w.srv.URL)
	res, err := c.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 415 {
		t.Errorf("a form: %d", res.StatusCode)
	}
	// Reading needs no origin.
	c.origin = ""
	c.okay("GET", "/api/account", nil, nil)
	// A token is not a cookie: no origin is asked, but it opens only the team's routes.
	c.bearer = "pfc_nothing"
	c.fail("GET", "/api/account", nil, 401, "token")
	c.fail("GET", "/api/admin/roles", nil, 401, "token")
}

func TestSignInLimits(t *testing.T) {
	w := newWorld(t)
	if _, err := w.s.CreateVerified(t.Context(), "l@example.org", pw, "L"); err != nil {
		t.Fatal(err)
	}
	c := w.client()
	for range maxFailuresPerAccount {
		c.fail("POST", "/api/account/signin", map[string]string{"email": "l@example.org", "password": "wrong password!"}, 401, "credentials")
	}
	c.fail("POST", "/api/account/signin", map[string]string{"email": "l@example.org", "password": pw}, 429, "rate_limited")
	w.clock.add(failureWindow)
	c.okay("POST", "/api/account/signin", map[string]string{"email": "l@example.org", "password": pw}, nil)
	// 30 by address IP, whatever the account.
	for i := range maxFailuresPerIP {
		c.do("POST", "/api/account/signin", map[string]string{"email": "n" + itoa(i) + "@example.org", "password": "wrong password!"}, nil)
	}
	c.fail("POST", "/api/account/signin", map[string]string{"email": "l@example.org", "password": pw}, 429, "rate_limited")
	// Links: 5 an hour by address.
	for range maxLinksPerHour {
		c.okay("POST", "/api/account/link", map[string]string{"email": "l@example.org"}, nil)
	}
	c.fail("POST", "/api/account/link", map[string]string{"email": "l@example.org"}, 429, "rate_limited")
}

func TestLinkForgotAndPassword(t *testing.T) {
	w := newWorld(t)
	c, _ := w.member("m@example.org", "Marie")
	// A link for an unknown address: the same answer, no mail.
	n := w.mail.count()
	w.client().okay("POST", "/api/account/link", map[string]string{"email": "ghost@example.org"}, nil)
	w.s.WaitMail()
	if w.mail.count() != n {
		t.Error("a mail to an unknown address")
	}
	x := w.client()
	x.okay("POST", "/api/account/link", map[string]string{"email": "m@example.org"}, nil)
	_, tok := w.last("m@example.org", "lien")
	w.clock.add(linkLife + time.Second)
	x.fail("POST", "/api/account/link/use", map[string]string{"token": tok}, 400, "link")
	x.okay("POST", "/api/account/link", map[string]string{"email": "m@example.org"}, nil)
	_, tok = w.last("m@example.org", "lien")
	var acc AccountView
	x.okay("POST", "/api/account/link/use", map[string]string{"token": tok}, &acc)
	if acc.Email != "m@example.org" {
		t.Error(acc)
	}
	x.fail("POST", "/api/account/link/use", map[string]string{"token": tok}, 400, "link")

	// Changing the password ends the other sessions.
	c.fail("POST", "/api/account/password", map[string]string{"current": "wrong password!", "password": "new password 2"}, 403, "password")
	c.okay("POST", "/api/account/password", map[string]string{"current": pw, "password": "new password 2"}, nil)
	c.okay("GET", "/api/account", nil, nil)
	x.fail("GET", "/api/account", nil, 401, "signed_out")

	// Forgot: a refused password does not cost the link; a reset ends every session.
	w.client().okay("POST", "/api/account/forgot", map[string]string{"email": "m@example.org"}, nil)
	_, tok = w.last("m@example.org", "oubli")
	w.client().fail("POST", "/api/account/forgot/reset", map[string]string{"token": tok, "password": "short"}, 400, "password")
	w.client().okay("POST", "/api/account/forgot/reset", map[string]string{"token": tok, "password": "third password 3"}, nil)
	c.fail("GET", "/api/account", nil, 401, "signed_out")
	w.client().okay("POST", "/api/account/signin", map[string]string{"email": "m@example.org", "password": "third password 3"}, nil)
}

func TestEmailChange(t *testing.T) {
	w := newWorld(t)
	c, _ := w.member("old@example.org", "Old")
	w.member("taken@example.org", "Taken")
	c.okay("POST", "/api/account/email", map[string]string{"email": "taken@example.org", "password": pw}, nil)
	c.okay("POST", "/api/account/email", map[string]string{"email": "new@example.org", "password": pw}, nil)
	_, tok := w.last("new@example.org", "verifier")
	if body, _ := w.last("old@example.org", ""); !strings.Contains(body, "new@example.org") {
		t.Error("the old address is not told")
	}
	var acc AccountView
	c.okay("POST", "/api/account/verify", map[string]string{"token": tok}, &acc)
	if acc.Email != "new@example.org" {
		t.Error(acc.Email)
	}
}

func TestTOTPSignIn(t *testing.T) {
	w := newWorld(t)
	c, _ := w.member("t@example.org", "Tom")
	secret, codes := w.enableTOTP(c)
	var acc AccountView
	c.okay("GET", "/api/account", nil, &acc)
	if !acc.TOTP {
		t.Fatal("TOTP is off")
	}
	x := w.client()
	var step struct {
		TOTPRequired bool `json:"totp_required"`
		Challenge    string
	}
	x.okay("POST", "/api/account/signin", map[string]string{"email": "t@example.org", "password": pw}, &step)
	if !step.TOTPRequired || step.Challenge == "" {
		t.Fatal(step)
	}
	x.fail("GET", "/api/account", nil, 401, "signed_out")
	x.fail("POST", "/api/account/signin/totp", map[string]string{"challenge": step.Challenge, "code": "000000"}, 400, "code")
	code := w.code(secret)
	x.okay("POST", "/api/account/signin/totp", map[string]string{"challenge": step.Challenge, "code": code}, &acc)
	x.okay("GET", "/api/account", nil, nil)
	// The same code, again: refused.
	y := w.client()
	y.okay("POST", "/api/account/signin", map[string]string{"email": "t@example.org", "password": pw}, &step)
	y.fail("POST", "/api/account/signin/totp", map[string]string{"challenge": step.Challenge, "code": code}, 400, "code")
	// A recovery code, once.
	y.okay("POST", "/api/account/signin/totp", map[string]string{"challenge": step.Challenge, "code": strings.ToUpper(codes[0])}, nil)
	z := w.client()
	z.okay("POST", "/api/account/signin", map[string]string{"email": "t@example.org", "password": pw}, &step)
	z.fail("POST", "/api/account/signin/totp", map[string]string{"challenge": step.Challenge, "code": codes[0]}, 400, "code")
	// A challenge allows few attempts.
	for range maxChallengeAttempts - 1 {
		z.do("POST", "/api/account/signin/totp", map[string]string{"challenge": step.Challenge, "code": "111111"}, nil)
	}
	z.fail("POST", "/api/account/signin/totp", map[string]string{"challenge": step.Challenge, "code": w.code(secret)}, 400, "challenge")
	// The link by mail asks for the code too.
	w.clock.add(failureWindow)
	z.okay("POST", "/api/account/link", map[string]string{"email": "t@example.org"}, nil)
	_, tok := w.last("t@example.org", "lien")
	z.okay("POST", "/api/account/link/use", map[string]string{"token": tok}, &step)
	if !step.TOTPRequired {
		t.Error("a link bypasses TOTP")
	}
	// Turning it off: the password and a code.
	c.fail("POST", "/api/account/totp/disable", map[string]string{"password": pw, "code": "123456"}, 400, "code")
	c.okay("POST", "/api/account/totp/disable", map[string]string{"password": pw, "code": w.code(secret)}, &acc)
	if acc.TOTP {
		t.Error("still on")
	}
}

// ----- the team -----

func TestStaffNeedsTOTPAndConfirmation(t *testing.T) {
	w := newWorld(t)
	c, a := w.member("s@example.org", "Sam")
	w.grant(a.ID, "admin")
	var acc AccountView
	c.okay("GET", "/api/account", nil, &acc)
	if !acc.Staff || len(acc.Permissions) != 10 { // with error_reports.read (ADR 0053) and stats.view
		t.Fatalf("%+v", acc)
	}
	c.fail("GET", "/api/admin/accounts", nil, 403, "totp_required")
	secret, _ := w.enableTOTP(c)
	c.fail("POST", "/api/account/totp/disable", map[string]string{"password": pw, "code": w.code(secret)}, 403, "totp_staff")
	var list struct {
		Items []AdminAccount
		Total int
	}
	c.okay("GET", "/api/admin/accounts", nil, &list)
	if list.Total != 1 {
		t.Error(list)
	}
	c.fail("POST", "/api/admin/roles", map[string]any{"name": "X", "permissions": []string{}}, 403, "permission")
	_, m := w.member("m@example.org", "Mo")
	c.fail("PUT", "/api/admin/accounts/"+m.ID+"/roles", map[string]any{"roles": []string{"moderator"}}, 403, "confirm_required")
	c.fail("POST", "/api/account/confirm", map[string]string{"code": "000000"}, 400, "code")
	c.okay("POST", "/api/account/confirm", map[string]string{"code": w.code(secret)}, &acc)
	if acc.ConfirmedUntil == nil {
		t.Error("not confirmed")
	}
	c.okay("PUT", "/api/admin/accounts/"+m.ID+"/roles", map[string]any{"roles": []string{"moderator"}}, nil)
	w.clock.add(confirmLife + time.Second)
	c.fail("PUT", "/api/admin/accounts/"+m.ID+"/roles", map[string]any{"roles": []string{}}, 403, "confirm_required")

	// A member is told which permission it lacks.
	mc, _ := w.member("p@example.org", "Pat")
	var e apiError
	if mc.do("GET", "/api/admin/audit", nil, &e); e.Error.Code != "permission" {
		t.Error(e)
	}
	// The journal says what happened.
	c.okay("POST", "/api/account/confirm", map[string]string{"code": w.code(secret)}, nil)
	var audit struct {
		Items []AuditEntry
		Total int
	}
	c.okay("GET", "/api/admin/audit", nil, &audit)
	if audit.Total == 0 || audit.Items[0].Action != "account.roles" || audit.Items[0].Actor.ID != a.ID {
		t.Errorf("%+v", audit)
	}
	var perms []Permission
	c.okay("GET", "/api/admin/permissions", nil, &perms)
	if len(perms) != 11 || perms[0].Label == "" {
		t.Error(perms)
	}
}

func TestEscalation(t *testing.T) {
	w := newWorld(t)
	owner, ownerAcc, _ := w.staff("owner@example.org", OwnerRole)
	admin, adminAcc, _ := w.staff("admin@example.org", "admin")
	_, member := w.member("member@example.org", "Member")
	roles := func(c *client, id string, r ...string) (int, string) {
		var e apiError
		got := c.do("PUT", "/api/admin/accounts/"+id+"/roles", map[string]any{"roles": r}, &e)
		return got, e.Error.Code
	}
	// An admin gives what it holds, not the owner's role, not roles.manage.
	if got, _ := roles(admin, member.ID, "reviewer", "moderator"); got != 200 {
		t.Fatal(got)
	}
	if got, code := roles(admin, member.ID, OwnerRole); got != 403 || code != "escalation" {
		t.Error("admin gave owner", got, code)
	}
	// Nobody changes their own roles.
	if got, code := roles(admin, adminAcc.ID, "admin", "reviewer"); got != 403 || code != "self" {
		t.Error("self", got, code)
	}
	// An admin does not act on the owner.
	if got, code := roles(admin, ownerAcc.ID); got != 403 || code != "escalation" {
		t.Error("admin on owner", got, code)
	}
	admin.fail("POST", "/api/admin/accounts/"+ownerAcc.ID+"/suspend", map[string]string{"reason": "x"}, 403, "escalation")
	// The owner role is locked.
	owner.fail("PUT", "/api/admin/roles/owner", map[string]any{"name": "X", "permissions": []string{}}, 403, "locked")
	owner.fail("DELETE", "/api/admin/roles/owner", nil, 403, "locked")
	// The last owner stays.
	_, second := w.member("second@example.org", "Second")
	if got, _ := roles(owner, second.ID, OwnerRole); got != 200 {
		t.Fatal("owner gives owner", got)
	}
	if got, _ := roles(owner, second.ID); got != 200 {
		t.Fatal("owner takes owner", got)
	}
	who, _ := w.s.WhoOf(t.Context(), ownerAcc)
	if _, err := w.s.SetAccountRoles(t.Context(), &Who{Account: &Account{ID: "x"}, Perms: who.Perms, Roles: who.Roles}, ownerAcc.ID, nil); err == nil || err.(*Error).Code != "last_owner" {
		t.Errorf("the last owner went: %v", err)
	}
	// A role with every permission is not the owner's: it acts on no owner, and the last one stays
	// (audit V1, 9.1).
	all := &Who{Account: &Account{ID: "x"}, Perms: who.Perms}
	if err := w.s.AdminDelete(t.Context(), all, ownerAcc.ID); err == nil || err.(*Error).Code != "owner" {
		t.Errorf("an owner deleted by a non-owner: %v", err)
	}
	if err := w.s.AdminDelete(t.Context(), &Who{Account: &Account{ID: "x"}, Perms: who.Perms, Roles: who.Roles}, ownerAcc.ID); err == nil || err.(*Error).Code != "last_owner" {
		t.Errorf("the last owner deleted: %v", err)
	}

	// A role manager without audit.read cannot make a role with it, nor change one
	// that has it.
	var mgr Role
	owner.okay("POST", "/api/admin/roles", map[string]any{"name": "Gestion", "description": "Rôles", "permissions": []string{PermRolesManage, PermRolesAssign, PermAccountsRead}}, &mgr)
	rm, _, _ := w.staff("rm@example.org", mgr.ID)
	rm.fail("POST", "/api/admin/roles", map[string]any{"name": "Trop", "permissions": []string{PermAudit}}, 403, "escalation")
	rm.fail("PUT", "/api/admin/roles/admin", map[string]any{"name": "Administrateur", "permissions": []string{PermReview}}, 403, "escalation")
	rm.fail("DELETE", "/api/admin/roles/admin", nil, 403, "escalation")
	var small Role
	rm.okay("POST", "/api/admin/roles", map[string]any{"name": "Lecture", "permissions": []string{PermAccountsRead}}, &small)
	rm.fail("PUT", "/api/admin/roles/"+small.ID, map[string]any{"name": "Lecture", "permissions": []string{PermAccountsRead, PermReports}}, 403, "escalation")
	rm.fail("POST", "/api/admin/roles", map[string]any{"name": "Inconnue", "permissions": []string{"everything"}}, 400, "invalid")
	rm.fail("POST", "/api/admin/roles", map[string]any{"name": "Lecture", "permissions": []string{}}, 409, "taken")
	// And cannot give the admin role, which holds more than it.
	if got, code := roles(rm, member.ID, "admin"); got != 403 || code != "escalation" {
		t.Error(got, code)
	}
	var list []Role
	owner.okay("GET", "/api/admin/roles", nil, &list)
	if len(list) != 6 || list[0].ID != OwnerRole || !list[0].Locked || list[0].Members != 1 {
		t.Errorf("%+v", list)
	}
	owner.okay("DELETE", "/api/admin/roles/"+small.ID, nil, nil)
}

func TestTokensAndSuspension(t *testing.T) {
	w := newWorld(t)
	owner, _, _ := w.staff("owner@example.org", OwnerRole)
	rev, revAcc, _ := w.staff("rev@example.org", "reviewer")
	rev.fail("POST", "/api/account/tokens", map[string]any{"name": "pfrepo", "permissions": []string{PermAudit}, "days": 30}, 403, "escalation")
	rev.fail("POST", "/api/account/tokens", map[string]any{"name": "pfrepo", "permissions": []string{PermReview}, "days": 400}, 400, "invalid")
	var tok Token
	rev.okay("POST", "/api/account/tokens", map[string]any{"name": "pfrepo", "permissions": []string{PermReview, PermPublish}, "days": 30}, &tok)
	if !strings.HasPrefix(tok.Token, TokenPrefix) {
		t.Fatal(tok)
	}
	var list []Token
	rev.okay("GET", "/api/account/tokens", nil, &list)
	if len(list) != 1 || list[0].Token != "" {
		t.Fatal("the token is shown again", list)
	}
	// The token works without a cookie nor an origin, on the team's routes.
	b := w.client()
	b.origin, b.bearer = "", tok.Token
	b.okay("GET", "/api/admin/permissions", nil, nil)
	b.fail("GET", "/api/admin/accounts", nil, 403, "permission")
	who, _ := w.s.ByToken(t.Context(), tok.Token)
	if who == nil || !who.Can(PermReview) || who.Can(PermAudit) {
		t.Fatal(who)
	}
	// A token never does a sensitive action: those need a session confirmed.
	var ot Token
	owner.okay("POST", "/api/account/tokens", map[string]any{"name": "tout", "permissions": []string{PermRolesAssign, PermAccountsAdmin}, "days": 1}, &ot)
	ob := w.client()
	ob.origin, ob.bearer = "", ot.Token
	ob.fail("PUT", "/api/admin/accounts/"+revAcc.ID+"/roles", map[string]any{"roles": []string{}}, 403, "confirm_required")
	ob.fail("POST", "/api/account/tokens", map[string]any{"name": "x", "permissions": []string{PermRolesAssign}, "days": 1}, 403, "confirm_required")
	// It loses what its account loses.
	owner.okay("PUT", "/api/admin/accounts/"+revAcc.ID+"/roles", map[string]any{"roles": []string{"moderator"}}, nil)
	if who, _ := w.s.ByToken(t.Context(), tok.Token); who.Can(PermReview) {
		t.Error("the token kept a permission the account lost")
	}
	// Suspension ends sessions and tokens at once.
	owner.okay("POST", "/api/admin/accounts/"+revAcc.ID+"/suspend", map[string]string{"reason": "essai"}, nil)
	rev.fail("GET", "/api/account", nil, 401, "signed_out")
	b.fail("GET", "/api/admin/permissions", nil, 401, "token")
	w.client().fail("POST", "/api/account/signin", map[string]string{"email": "rev@example.org", "password": pw}, 403, "suspended")
	owner.okay("POST", "/api/admin/accounts/"+revAcc.ID+"/restore", nil, nil)
	w.client().okay("POST", "/api/account/signin", map[string]string{"email": "rev@example.org", "password": pw}, nil)
	// Expired.
	w.clock.add(31 * 24 * time.Hour)
	if who, _ := w.s.ByToken(t.Context(), tok.Token); who != nil {
		t.Error("an expired token")
	}
}

// ----- members -----

func TestRatingsReportsFollows(t *testing.T) {
	w := newWorld(t)
	ctx := t.Context()
	if err := w.s.AddCommunityModule(ctx, "x.rss", "Flux RSS"); err != nil {
		t.Fatal(err)
	}
	if err := w.s.Released(ctx, []Release{{Target: "metadata.tmdb", Name: "TMDB", Version: "1.0.0", Sequence: 1}}); err != nil {
		t.Fatal(err)
	}
	ann, annAcc := w.member("ann@example.org", "Ann")
	ben, _ := w.member("ben@example.org", "Ben")
	ann.okay("PUT", "/api/modules/x.rss/ratings/mine", map[string]any{"stars": 4, "text": "Bien."}, nil)
	ben.okay("PUT", "/api/modules/x.rss/ratings/mine", map[string]any{"stars": 2, "text": ""}, nil)
	ann.okay("PUT", "/api/modules/x.rss/ratings/mine", map[string]any{"stars": 5, "text": "Très bien."}, nil)
	ann.fail("PUT", "/api/modules/x.rss/ratings/mine", map[string]any{"stars": 6}, 400, "stars")
	ann.fail("PUT", "/api/modules/x.nope/ratings/mine", map[string]any{"stars": 3}, 404, "not_found")
	ann.fail("PUT", "/api/modules/metadata.tmdb/ratings/mine", map[string]any{"stars": 3}, 400, "not_community")
	ann.fail("PUT", "/api/modules/x.rss/ratings/mine", map[string]any{"stars": 3, "text": strings.Repeat("é", 1001)}, 400, "text")
	var r Ratings
	w.client().okay("GET", "/api/modules/x.rss/ratings", nil, &r)
	if r.Count != 2 || *r.Average != 3.5 || r.Distribution != [5]int{0, 1, 0, 0, 1} || r.Mine != nil {
		t.Fatalf("%+v", r)
	}
	// An author does not rate its own module.
	_ = w.s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.Exec(`INSERT INTO module_owners (module, account_id) VALUES ('x.rss', ?)`, annAcc.ID)
		return err
	})
	ann.fail("PUT", "/api/modules/x.rss/ratings/mine", map[string]any{"stars": 1}, 403, "own_module")

	// Ben reports Ann's review; the team hides it, Ann sees why.
	var annID string
	for _, it := range r.Items {
		if it.Name == "Ann" {
			annID = it.ID
		}
	}
	var rep Report
	ben.okay("POST", "/api/reports", map[string]any{"target": map[string]string{"kind": "rating", "id": annID}, "category": "misleading", "text": "Faux."}, &rep)
	if rep.State != "open" || rep.Target.Name != "Avis de Ann sur Flux RSS" {
		t.Fatalf("%+v", rep)
	}
	ben.fail("POST", "/api/reports", map[string]any{"target": map[string]string{"kind": "module", "id": "x.rss"}, "category": "nope", "text": "x"}, 400, "category")
	mod, _, _ := w.staff("mod@example.org", "moderator")
	var staff []StaffReport
	mod.okay("GET", "/api/admin/reports?state=open", nil, &staff)
	if len(staff) != 1 || staff[0].Reporter == nil || staff[0].Reporter.Name != "Ben" {
		t.Fatalf("%+v", staff)
	}
	mod.okay("POST", "/api/admin/reports/"+rep.ID, map[string]string{"state": "resolved", "message": "Avis masqué."}, nil)
	if body, _ := w.last("ben@example.org", ""); !strings.Contains(body, "Avis masqué.") || !strings.Contains(body, "traité") {
		t.Error(body)
	}
	mod.okay("POST", "/api/admin/ratings/"+annID+"/hide", map[string]string{"reason": "Hors sujet"}, nil)
	ann.okay("GET", "/api/modules/x.rss/ratings", nil, &r)
	if r.Count != 1 || r.Mine == nil || !r.Mine.Hidden || r.Mine.HiddenReason != "Hors sujet" {
		t.Fatalf("%+v", r)
	}
	var hidden []AdminRating
	mod.okay("GET", "/api/admin/ratings?hidden=true", nil, &hidden)
	if len(hidden) != 1 || hidden[0].ID != annID {
		t.Error(hidden)
	}
	ben.okay("POST", "/api/account/reports/"+rep.ID+"/messages", map[string]string{"text": "Merci."}, &rep)
	if len(rep.Messages) != 2 || rep.Messages[0].From != "staff" || rep.Messages[1].From != "member" || rep.State != "resolved" {
		t.Errorf("%+v", rep)
	}
	ann.fail("GET", "/api/account/reports/"+rep.ID, nil, 404, "not_found")

	// Follows, and a release mail with a link that stops it.
	ben.okay("PUT", "/api/account/follows/x.rss", nil, nil)
	ben.okay("PUT", "/api/account/follows/protoflix", nil, nil)
	ben.fail("PUT", "/api/account/follows/x.nope", nil, 404, "not_found")
	var fl []Follow
	ben.okay("GET", "/api/account/follows", nil, &fl)
	if len(fl) != 2 || fl[1].Name != "Flux RSS" {
		t.Fatal(fl)
	}
	// The first version seen fills the catalogue; the next one is news.
	_ = w.s.Released(ctx, []Release{{Target: "x.rss", Name: "Flux RSS", Version: "1.0.0", Sequence: 1}})
	n := w.mail.count()
	_ = w.s.Released(ctx, []Release{{Target: "x.rss", Name: "Flux RSS", Version: "1.0.0", Sequence: 1}})
	w.s.WaitMail()
	if w.mail.count() != n {
		t.Error("a mail for no news")
	}
	_ = w.s.Released(ctx, []Release{{Target: "x.rss", Name: "Flux RSS", Version: "1.1.0", Sequence: 2}})
	body, stop := w.last("ben@example.org", "arreter")
	if !strings.Contains(body, "Flux RSS 1.1.0") || stop == "" {
		t.Fatal(body)
	}
	w.client().fail("POST", "/api/account/follows/stop", map[string]string{"token": stop + "0"}, 400, "link")
	var st map[string]any
	w.client().okay("POST", "/api/account/follows/stop", map[string]string{"token": stop}, &st)
	ben.okay("GET", "/api/account/follows", nil, &fl)
	if len(fl) != 1 || fl[0].Target != "protoflix" {
		t.Error(fl)
	}

	// Ben leaves: his rating and follows go, his report stays without his name.
	ben.okay("POST", "/api/account/delete", map[string]string{"password": pw}, nil)
	mod.okay("GET", "/api/admin/reports", nil, &staff)
	if len(staff) != 1 || staff[0].Reporter != nil {
		t.Errorf("%+v", staff)
	}
	w.client().okay("GET", "/api/modules/x.rss/ratings", nil, &r)
	if r.Count != 0 {
		t.Error(r)
	}
	if n, _ := w.s.count(ctx, `SELECT count(*) FROM follows`); n != 0 {
		t.Error("follows", n)
	}
}

func TestReportLimit(t *testing.T) {
	w := newWorld(t)
	_ = w.s.AddCommunityModule(t.Context(), "x.a", "A")
	c, _ := w.member("r@example.org", "R")
	for range maxReportsPerDay {
		c.okay("POST", "/api/reports", map[string]any{"target": map[string]string{"kind": "module", "id": "x.a"}, "category": "other", "text": "x"}, nil)
	}
	c.fail("POST", "/api/reports", map[string]any{"target": map[string]string{"kind": "module", "id": "x.a"}, "category": "other", "text": "x"}, 429, "rate_limited")
}

func TestAuthorAndDeletion(t *testing.T) {
	w := newWorld(t)
	c, _ := w.member("au@example.org", "Au")
	var acc AccountView
	// Until third-party modules open (2.0), only the team becomes an author.
	c.fail("POST", "/api/account/author", map[string]string{"name": "Ada", "terms_version": "2026-11-10"}, 403, "authors_closed")
	w.s.o.AuthorsOpen = true
	c.fail("POST", "/api/account/author", map[string]string{"name": "Ada"}, 400, "terms")
	c.okay("POST", "/api/account/author", map[string]string{"name": "Ada", "terms_version": "2026-11-10"}, &acc)
	if acc.Author == nil || acc.Author.Name != "Ada" || acc.Author.TermsVersion != "2026-11-10" {
		t.Fatal(acc)
	}
	d, _ := w.member("d@example.org", "D")
	d.fail("POST", "/api/account/author", map[string]string{"name": "ADA", "terms_version": "1"}, 409, "taken")
	// The only owner does not leave.
	w.grant(acc.ID, OwnerRole)
	c.fail("POST", "/api/account/delete", map[string]string{"password": pw}, 409, "last_owner")
	d.fail("POST", "/api/account/delete", map[string]string{"password": "wrong password!"}, 403, "password")
	d.okay("POST", "/api/account/delete", map[string]string{"password": pw}, nil)
	d.fail("GET", "/api/account", nil, 401, "signed_out")
}

func TestHousekeeping(t *testing.T) {
	w := newWorld(t)
	w.client().okay("POST", "/api/account/signup", map[string]string{"email": "u@example.org", "password": pw, "name": "U"}, nil)
	w.clock.add(unverifiedLife + time.Minute)
	if err := w.s.Housekeep(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n, _ := w.s.count(t.Context(), `SELECT count(*) FROM accounts`); n != 0 {
		t.Error("an unverified address is kept")
	}
	// The journal is append-only.
	err := w.s.db.WithTx(t.Context(), func(tx *sql.Tx) error {
		if err := w.s.audit(context.Background(), tx, nil, "x", "", ""); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE audit SET action = 'y'`)
		return err
	})
	if err == nil {
		t.Error("the journal was changed")
	}
}

func TestDevice(t *testing.T) {
	for ua, want := range map[string]string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/140.0 Safari/537.36":               "Chrome sur Windows",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Safari/604.1": "Safari sur iPhone",
		"": "Navigateur",
	} {
		if got := device(ua); got != want {
			t.Errorf("%q: %s", ua, got)
		}
	}
}

func mustURL(s string) *url.URL {
	u, _ := url.Parse(s)
	return u
}

func TestSignupClosedAndVerifiedAccounts(t *testing.T) {
	ctx := context.Background()
	s, _, _ := newService(t)
	s.o.SignupClosed = true
	err := s.SignUp(ctx, "lea@exemple.test", "une phrase assez longue", "Léa", "203.0.113.9")
	var e *Error
	if !errors.As(err, &e) || e.Code != "signup_closed" {
		t.Fatalf("sign-up while closed: %v", err)
	}
	created, err := s.MakeAccount(ctx, "Lea@Exemple.test", "Léa")
	if err != nil || !created {
		t.Fatalf("MakeAccount: %v %v", created, err)
	}
	if again, err := s.MakeAccount(ctx, "lea@exemple.test", "Autre"); err != nil || again {
		t.Fatalf("second MakeAccount: %v %v", again, err)
	}
	// no password matches the one it was made with
	if _, _, err := s.SignIn(ctx, "lea@exemple.test", "", "203.0.113.9"); err == nil {
		t.Fatal("an empty password signed in")
	}
	if err := s.GrantOwner(ctx, "lea@exemple.test"); err != nil {
		t.Fatalf("GrantOwner on a made account: %v", err)
	}
}
