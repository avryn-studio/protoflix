package main

import (
	"bytes"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/club"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/submissions"
)

type lastMail struct{ body string }

func (m *lastMail) Send(_, _, body string) error { m.body = body; return nil }

func TestCommunity(t *testing.T) {
	resolveHosts = false
	ctx := t.Context()
	c, err := club.New(ctx, club.Options{Dir: t.TempDir(), SiteURL: "https://protoflix.club", Mailer: &lastMail{}, Key: bytes.Repeat([]byte{3}, 32), AuthorsOpen: true,
		Hasher: identity.NewHasher(identity.Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}, 2)})
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	s := submissions.New(c, submissions.Options{})
	h := &club.Handler{S: c, Origins: []string{"https://protoflix.club"}}
	srv := httptest.NewServer(h.Routes())
	s.Routes(h)
	defer srv.Close()

	// A reviewer of the team, with TOTP and a personal token.
	rev, err := c.CreateVerified(ctx, "rev@example.org", "correct horse battery", "Rev")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.GrantOwner(ctx, "rev@example.org"); err != nil {
		t.Fatal(err)
	}
	who, _ := c.WhoOf(ctx, rev)
	secret, _, _ := c.StartTOTP(ctx, who, "correct horse battery")
	code, _ := club.TOTPCode(secret, time.Now())
	if _, err := c.EnableTOTP(ctx, who, code); err != nil {
		t.Fatal(err)
	}
	who, _ = c.WhoOf(ctx, rev)
	tok, err := c.CreateToken(ctx, who, "pfrepo", []string{club.PermReview, club.PermPublish}, 30)
	if err != nil {
		t.Fatal(err)
	}
	tokenFile := filepath.Join(t.TempDir(), "token")
	_ = os.WriteFile(tokenFile, []byte(tok.Token+"\n"), 0o600)

	// An author, and a submission, through the service itself.
	ada, err := c.CreateVerified(ctx, "ada@example.org", "correct horse battery", "Ada")
	if err != nil {
		t.Fatal(err)
	}
	author, _ := c.WhoOf(ctx, ada)
	if err := c.BecomeAuthor(ctx, author, "Ada", "2026-11-10"); err != nil {
		t.Fatal(err)
	}
	f, _ := os.Open(packExample(t, "x.rss"))
	sub, err := s.Submit(ctx, author, f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}

	cmd := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := run(append([]string{"community", "-url", srv.URL, "-token-file", tokenFile}, args...), &out)
		return out.String(), err
	}
	if out, err := cmd("list"); err != nil || !strings.Contains(out, sub.ID) || !strings.Contains(out, "x.rss 1.0.0") {
		t.Fatalf("list: %v %s", err, out)
	}
	sheet := filepath.Join(t.TempDir(), "sheet.md")
	if out, err := cmd("show", "-sheet", sheet, sub.ID); err != nil || !strings.Contains(out, "ada@example.org") {
		t.Fatalf("show: %v %s", err, out)
	}
	if b, _ := os.ReadFile(sheet); !strings.Contains(string(b), "# Relecture") {
		t.Error("sheet")
	}
	file := filepath.Join(t.TempDir(), "x.pfmod")
	if out, err := cmd("fetch", "-o", file, sub.ID); err != nil || !strings.Contains(out, "passed") {
		t.Fatalf("fetch: %v %s", err, out)
	}
	if _, err := cmd("refuse", sub.ID); err == nil {
		t.Error("a refusal without -m")
	}
	if _, err := cmd("say", "-m", "Une question.", sub.ID); err != nil {
		t.Fatal(err)
	}
	if out, err := cmd("accept", sub.ID); err != nil || !strings.Contains(out, "accept") {
		t.Fatalf("accept: %v %s", err, out)
	}
	if _, err := cmd("published", sub.ID); err != nil {
		t.Fatal(err)
	}
	if out, _ := cmd("list", "-state", "published"); !strings.Contains(out, sub.ID) {
		t.Errorf("published: %s", out)
	}
	if err := run([]string{"community", "-url", "http://example.org", "-token-file", tokenFile, "list"}, &bytes.Buffer{}); err == nil {
		t.Error("the token over plain http")
	}
	bad := filepath.Join(t.TempDir(), "bad")
	_ = os.WriteFile(bad, []byte("pfc_wrong-token-wrong-token-wrong-token"), 0o600)
	if err := run([]string{"community", "-url", srv.URL, "-token-file", bad, "list"}, &bytes.Buffer{}); err == nil || !strings.Contains(err.Error(), "401") {
		t.Errorf("a wrong token: %v", err)
	}
}

// Audit V1, 5.5: an author's text cannot drive the reviewer's terminal.
func TestAuthorsTextIsShownInert(t *testing.T) {
	in := "ok\x1b[2K\x1b]52;c;ZXZpbA==\x07 \u202efin\nligne"
	got := shown(in)
	if strings.ContainsAny(got, "\x1b\x07\u202e") || !strings.Contains(got, "\nligne") {
		t.Fatalf("%q", got)
	}
}
