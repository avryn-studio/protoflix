package federation

import (
	"crypto/ed25519"
	"crypto/rand"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"
)

func newKey(t *testing.T) ed25519.PrivateKey {
	t.Helper()
	_, k, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return k
}

func TestSignedRequestVerifiesOnceAndOnlyAsSent(t *testing.T) {
	k := newKey(t)
	now := time.Unix(1_800_000_000, 0)
	body := []byte(`{"item":"itm_x"}`)
	h := http.Header{}
	Sign(h, k, "POST", "/api/v1/federation/peer/copies", "lnk_A", body, now)
	nonces := NewNonceCache(100)

	sg, err := Verify(h, "POST", "/api/v1/federation/peer/copies", body, now.Add(time.Minute))
	if err != nil || sg.Link != "lnk_A" || !sg.Key.Equal(k.Public()) {
		t.Fatalf("Verify = %+v, %v", sg, err)
	}
	// The caller keeps the nonce once the key is the link's: seen twice, refused.
	if !nonces.Use("lnk/"+sg.Nonce, now) || nonces.Use("lnk/"+sg.Nonce, now) {
		t.Fatal("a nonce seen twice passed")
	}
	cases := []struct {
		name         string
		method, uri  string
		body         []byte
		at           time.Time
		tamperHeader func(http.Header)
		want         error
	}{
		{"other body", "POST", "/api/v1/federation/peer/copies", []byte(`{"item":"itm_y"}`), now, nil, ErrBadSignature},
		{"other path", "POST", "/api/v1/federation/peer/catalog", body, now, nil, ErrBadSignature},
		{"other method", "PUT", "/api/v1/federation/peer/copies", body, now, nil, ErrBadSignature},
		{"other link", "POST", "/api/v1/federation/peer/copies", body, now, func(h http.Header) { h.Set(HeaderLink, "lnk_B") }, ErrBadSignature},
		{"too late", "POST", "/api/v1/federation/peer/copies", body, now.Add(6 * time.Minute), nil, ErrStale},
		{"too early", "POST", "/api/v1/federation/peer/copies", body, now.Add(-6 * time.Minute), nil, ErrStale},
		{"another key", "POST", "/api/v1/federation/peer/copies", body, now, func(h http.Header) {
			h.Set(HeaderKey, h.Get(HeaderKey)[:10]+"AAAA"+h.Get(HeaderKey)[14:])
		}, ErrBadSignature},
		{"unsigned", "POST", "/api/v1/federation/peer/copies", body, now, func(h http.Header) { h.Del(HeaderSignature) }, ErrUnsigned},
	}
	for _, c := range cases {
		h2 := http.Header{}
		Sign(h2, k, "POST", "/api/v1/federation/peer/copies", "lnk_A", body, now)
		if c.tamperHeader != nil {
			c.tamperHeader(h2)
		}
		if _, err := Verify(h2, c.method, c.uri, c.body, c.at); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
}

func TestAnswerSignature(t *testing.T) {
	k := newKey(t)
	h := http.Header{}
	SignAnswer(h, k, "nonce1", []byte(`{"ok":true}`))
	if err := VerifyAnswer(h, k.Public().(ed25519.PublicKey), "nonce1", []byte(`{"ok":true}`)); err != nil {
		t.Fatal(err)
	}
	if VerifyAnswer(h, k.Public().(ed25519.PublicKey), "nonce2", []byte(`{"ok":true}`)) == nil {
		t.Fatal("an answer to another request passed")
	}
	if VerifyAnswer(h, newKey(t).Public().(ed25519.PublicKey), "nonce1", []byte(`{"ok":true}`)) == nil {
		t.Fatal("an answer signed by another key passed")
	}
}

func TestNonceCacheBounded(t *testing.T) {
	c := NewNonceCache(2)
	now := time.Now()
	if !c.Use("a", now) || !c.Use("b", now) {
		t.Fatal("fresh nonces refused")
	}
	if c.Use("c", now) {
		t.Fatal("a full cache must refuse rather than forget a nonce early")
	}
	if !c.Use("c", now.Add(11*time.Minute)) {
		t.Fatal("a new window has room")
	}
	if c.Use("a", now.Add(12*time.Minute)) {
		t.Fatal("a nonce of the window before is still known")
	}
	if !c.Use("a", now.Add(23*time.Minute)) {
		t.Fatal("old nonces are forgotten two windows later")
	}
}

func TestInvitationCode(t *testing.T) {
	k := newKey(t)
	c := Code{KeyHash: KeyHash(k.Public().(ed25519.PublicKey)), Secret: make([]byte, 16), Invite: make([]byte, 16),
		Addresses: []string{"https://films.example.test", "http://192.168.1.20:8096"}}
	s := c.Encode()
	if !strings.HasPrefix(s, "pfl1.") || len(s) > 160 {
		t.Fatalf("code %q (%d characters): too long to send in a message", s, len(s))
	}
	// A whole message pasted, the code broken over lines, will do.
	msg := "Alice vous invite. Collez ce code :\n" + s[:30] + "\n" + s[30:] + "\nMerci"
	if _, err := ParseCode("Collez :\n" + s + "\nMerci et à bientôt"); err != nil {
		t.Fatalf("a code on its line of a message: %v", err)
	}
	got, err := ParseCode(msg)
	if err != nil || len(got.Addresses) != 2 || got.Addresses[1] != "http://192.168.1.20:8096" || string(got.KeyHash) != string(c.KeyHash) {
		t.Fatalf("ParseCode = %+v, %v", got, err)
	}
	for _, bad := range []string{"", "pfl2." + s[5:], "pfl1.!!!", s[:len(s)-3],
		Code{KeyHash: c.KeyHash, Secret: c.Secret, Invite: c.Invite, Addresses: []string{"ftp://a"}}.Encode(),
		Code{KeyHash: c.KeyHash, Secret: c.Secret, Invite: c.Invite, Addresses: []string{"https://u:p@a"}}.Encode(),
		Code{KeyHash: c.KeyHash, Secret: c.Secret, Invite: c.Invite}.Encode()} {
		if _, err := ParseCode(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestAddressScopes(t *testing.T) {
	for addr, want := range map[string]string{
		"http://192.168.1.20:8096": ScopeLocal, "http://127.0.0.1:8096": ScopeLocal, "http://100.101.102.103": ScopeVPN,
		"http://[fd00::1]:8096": ScopeLocal, "https://203.0.113.7": ScopePublic, "https://[2001:db8::1]": ScopePublic,
	} {
		if got := addressScope(t.Context(), addr, nil); got != want {
			t.Errorf("%s: %s, want %s", addr, got, want)
		}
	}
}

func TestCopyPathsStayInside(t *testing.T) {
	for _, ok := range []string{"Film.mkv", "Saison 01/Episode 1.mkv"} {
		if _, err := cleanDest(ok); err != nil {
			t.Errorf("%q refused: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "../x.mkv", "/etc/passwd", "a/../../x", "a\\b.mkv", ".hidden", "a//b", "./a", "C:/x"} {
		if _, err := cleanDest(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
	if got := folderName(`Le "Film": partie 1/2`, ptr(int64(2020))); got != "Le Film partie 1 2 (2020)" {
		t.Errorf("folderName = %q", got)
	}
}

func ptr[T any](v T) *T { return &v }

func TestLevels(t *testing.T) {
	if !LevelCopy.AtLeast(LevelPlay) || LevelView.AtLeast(LevelPlay) || !LevelPlay.AtLeast(LevelView) || LevelNone.AtLeast(LevelView) {
		t.Fatal("levels out of order")
	}
	if Level("admin").Valid() {
		t.Fatal("unknown level valid")
	}
}
