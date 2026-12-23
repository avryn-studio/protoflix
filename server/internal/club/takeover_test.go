package club

import (
	"database/sql"
	"strings"
	"testing"
)

// links gives every link token mailed to an address, the oldest first.
func (w *world) links(to, key string) []string {
	w.t.Helper()
	w.s.WaitMail()
	w.mail.mu.Lock()
	defer w.mail.mu.Unlock()
	var out []string
	for _, m := range w.mail.sent {
		if _, after, ok := strings.Cut(m.body, key+"="); ok && m.to == to {
			out = append(out, strings.Fields(after)[0])
		}
	}
	return out
}

// Somebody signs up again with an address still waiting for its confirmation. Both links reach the
// address's holder: whichever they follow, the stranger's password must not open the account
// (audit 2026-12, D2).
func TestASecondSignUpDoesNotTakeAPendingAccount(t *testing.T) {
	const stranger, holder = "stranger password", "holder password"
	for i, which := range []string{"the holder's link", "the stranger's link"} {
		t.Run(which, func(t *testing.T) {
			w := newWorld(t)
			w.client().okay("POST", "/api/account/signup", map[string]string{"email": "eve@example.org", "password": holder, "name": "Ève"}, nil)
			w.client().okay("POST", "/api/account/signup", map[string]string{"email": "eve@example.org", "password": stranger, "name": "X"}, nil)
			links := w.links("eve@example.org", "verifier")
			if len(links) != 2 {
				t.Fatalf("%d links", len(links))
			}
			w.client().okay("POST", "/api/account/verify", map[string]string{"token": links[i], "password": holder}, nil)
			w.client().fail("POST", "/api/account/signin", map[string]string{"email": "eve@example.org", "password": stranger}, 401, "credentials")
			w.client().okay("POST", "/api/account/signin", map[string]string{"email": "eve@example.org", "password": holder}, nil)
			// The other link ended with the first.
			w.client().fail("POST", "/api/account/verify", map[string]string{"token": links[1-i], "password": stranger}, 400, "link")
		})
	}
}

// The password is chosen once the link is open; asking for it, or refusing one, does not cost the link.
func TestTheLinkAsksForThePassword(t *testing.T) {
	w := newWorld(t)
	c := w.client()
	c.okay("POST", "/api/account/signup", map[string]string{"email": "ada@example.org", "name": "Ada"}, nil)
	_, tok := w.last("ada@example.org", "verifier")
	c.fail("POST", "/api/account/verify", map[string]string{"token": tok}, 400, "password_required")
	c.fail("POST", "/api/account/verify", map[string]string{"token": tok, "password": "short"}, 400, "password")
	c.fail("GET", "/api/account", nil, 401, "signed_out")
	c.okay("POST", "/api/account/verify", map[string]string{"token": tok, "password": pw}, nil)
	c.okay("GET", "/api/account", nil, nil)
	// A link past its time says so at once, before a password is typed.
	c.okay("POST", "/api/account/signup", map[string]string{"email": "late@example.org", "name": "Late"}, nil)
	_, tok = w.last("late@example.org", "verifier")
	w.clock.add(verifyLife)
	c.fail("POST", "/api/account/verify", map[string]string{"token": tok}, 400, "link")
}

// With TOTP on, a password alone does not move the account to another address (audit 2026-12, D3).
func TestAChangeOfAddressAsksForTheCode(t *testing.T) {
	w := newWorld(t)
	c, _ := w.member("old@example.org", "Old")
	secret, codes := w.enableTOTP(c)
	n := w.mail.count()
	to := func(code string) map[string]string {
		return map[string]string{"email": "new@example.org", "password": pw, "code": code}
	}
	c.fail("POST", "/api/account/email", map[string]string{"email": "new@example.org", "password": pw}, 400, "code")
	c.fail("POST", "/api/account/email", to("000000"), 400, "code")
	w.s.WaitMail()
	if len(w.links("new@example.org", "verifier")) != 0 || w.mail.count() > n+1 { // +1: "TOTP is on", still on its way
		t.Error("a link left without the code")
	}
	// A code is not spent on an address that is not one.
	code := w.code(secret)
	c.fail("POST", "/api/account/email", map[string]string{"email": "new", "password": pw, "code": code}, 400, "email")
	c.okay("POST", "/api/account/email", to(code), nil)
	c.okay("POST", "/api/account/email", to(codes[0]), nil)
	if got := len(w.links("new@example.org", "verifier")); got != 2 {
		t.Errorf("%d links", got)
	}
	// Wrong codes are counted: a stolen password gives no endless guesses.
	for range maxFailuresPerAccount {
		c.do("POST", "/api/account/email", to("000000"), nil)
	}
	c.fail("POST", "/api/account/email", to(w.code(secret)), 429, "rate_limited")
}

// A new password offers to end the personal tokens, and the mail says what became of them
// (audit 2026-12, D3).
func TestAPasswordChangeCanEndTokens(t *testing.T) {
	w := newWorld(t)
	c, _, _ := w.staff("rev@example.org", "reviewer")
	other, _, _ := w.staff("other@example.org", "reviewer")
	var tok, kept Token
	body := map[string]any{"name": "pfrepo", "permissions": []string{PermReview}, "days": 30}
	c.okay("POST", "/api/account/tokens", body, &tok)
	other.okay("POST", "/api/account/tokens", body, &kept)
	works := func(x Token) bool {
		who, _ := w.s.ByToken(t.Context(), x.Token)
		return who != nil
	}
	c.okay("POST", "/api/account/password", map[string]any{"current": pw, "password": "new password 2"}, nil)
	if mail, _ := w.last("rev@example.org", ""); !works(tok) || !strings.Contains(mail, "restent valables") {
		t.Errorf("not asked: works %v, mail %q", works(tok), mail)
	}
	c.okay("POST", "/api/account/password", map[string]any{"current": "new password 2", "password": "new password 3", "revoke_tokens": true}, nil)
	if mail, _ := w.last("rev@example.org", ""); works(tok) || !strings.Contains(mail, "ne servent plus") {
		t.Errorf("asked: works %v, mail %q", works(tok), mail)
	}
	if !works(kept) {
		t.Error("another account lost its token")
	}
	c.okay("GET", "/api/account", nil, nil)
}

// A link mailed by the version before still holds the hash of a password typed at sign-up: that
// password never opens the account, and the link still works.
func TestALinkFromBeforeAsksForThePasswordToo(t *testing.T) {
	w := newWorld(t)
	c := w.client()
	c.okay("POST", "/api/account/signup", map[string]string{"email": "eve@example.org", "name": "Ève"}, nil)
	_, tok := w.last("eve@example.org", "verifier")
	old, err := w.s.hasher.Hash(t.Context(), "stranger password")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.s.db.WithTx(t.Context(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(`UPDATE accounts SET password_hash = ?`, old); err != nil {
			return err
		}
		_, err := tx.Exec(`UPDATE links SET data = json_object('name', 'Ève', 'password_hash', ?)`, old)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	c.fail("POST", "/api/account/verify", map[string]string{"token": tok}, 400, "password_required")
	c.okay("POST", "/api/account/verify", map[string]string{"token": tok, "password": pw}, nil)
	w.client().fail("POST", "/api/account/signin", map[string]string{"email": "eve@example.org", "password": "stranger password"}, 401, "credentials")
	w.client().okay("POST", "/api/account/signin", map[string]string{"email": "eve@example.org", "password": pw}, nil)
}
