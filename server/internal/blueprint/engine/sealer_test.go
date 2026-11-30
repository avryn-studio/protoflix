package engine

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/blueprint/build"
)

type sealingHost struct {
	fakeHost
	*LocalSealer
}

// A secret the module keeps: sealed by the host, never in clear on disk, read
// back by the next run; a host that seals nothing keeps none.
func TestAKeptSecretIsSealed(t *testing.T) {
	b := pageGraph(func(b *build.B) {
		b.Var("token", "secret", "module", nil)
		b.N("held", "var.get", M{"name": "token"}, nil)
		b.N("is", "secret.is_set", nil, M{"secret": "←held.value"})
		b.N("if", "flow.if", nil, M{"condition": "←is.result"})
		b.N("key", "settings.get", M{"key": "key"}, nil)
		b.N("keep", "var.set", M{"name": "token"}, M{"value": "←key.value"})
		b.N("new", "ui.text", nil, M{"text": "new"})
		b.N("ret_new", "return.page", nil, M{"blocks": "←new.blocks"})
		b.N("sig", "secret.hmac", M{"algo": "sha1"}, M{"secret": "←held.value", "text": "challenge"})
		b.N("same", "secret.matches", M{"pattern": "[0-9a-f]{40}"}, M{"secret": "←sig.secret"})
		b.N("t", "text.format", M{"template": "held {b}"}, M{"b": "←same.result"})
		b.N("txt", "ui.text", nil, M{"text": "←t.text"})
		b.N("ret", "return.page", nil, M{"blocks": "←txt.blocks"})
		b.Then("ev", "if.false", "keep", "ret_new")
		b.Then("if.true", "ret")
	})
	prog := compile(t, b, pageEnv)
	dir := t.TempDir()
	h := &sealingHost{LocalSealer: NewLocalSealer()}
	e := New(prog, Options{Host: h, Dir: dir})
	e.SetSettings(map[string]any{"key": "app-token-in-clear"})
	for i, want := range []string{"new", "held true"} {
		page, err := render(t, e)
		if err != nil {
			t.Fatal(err)
		}
		if got := page["blocks"].([]any)[0].(map[string]any)["text"]; got != want {
			t.Fatalf("run %d: %v", i, got)
		}
	}
	filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if b, _ := os.ReadFile(p); bytes.Contains(b, []byte("app-token-in-clear")) {
			t.Errorf("%s holds the secret in clear", p)
		}
		return nil
	})
	// Another key (another server, another module): as if nothing were kept.
	other := New(prog, Options{Host: &sealingHost{LocalSealer: NewLocalSealer()}, Dir: dir})
	page, err := render(t, other)
	if err != nil || page["blocks"].([]any)[0].(map[string]any)["text"] != "new" {
		t.Fatalf("another key: %v %v", page, err)
	}
	unsealed := New(prog, Options{Host: &fakeHost{}, Dir: t.TempDir()})
	unsealed.SetSettings(map[string]any{"key": "app-token-in-clear"})
	if _, err := render(t, unsealed); err == nil {
		t.Fatal("a host without sealing kept a secret")
	}
	// Never one per person.
	bad := build.New()
	bad.Var("token", "secret", "subject", nil)
	bad.N("ev", "event.check", nil, nil)
	bad.N("ret", "return.check", M{"state": "ok"}, nil)
	bad.Then("ev", "ret")
	g, _ := blueprint.ParseBytes(bad.JSON())
	if _, err := blueprint.Check(g, pageEnv); err == nil {
		t.Fatal("a secret kept per person")
	}
}

func TestHMAC(t *testing.T) {
	for algo, want := range map[string]string{
		"sha1":   "de7c9b85b8b78aa6bc8a7a36f70a90701c9db4d9",
		"sha256": "f7bc83f430538424b13298e6aa6fb143ef4d59a14946175997479dbc2d1a3cd8",
	} {
		b := pageGraph(func(b *build.B) {
			b.N("k", "settings.get", M{"key": "key"}, nil)
			b.N("sig", "secret.hmac", M{"algo": algo}, M{"secret": "←k.value", "text": "The quick brown fox jumps over the lazy dog"})
			b.N("same", "secret.matches", M{"pattern": want}, M{"secret": "←sig.secret"})
			b.N("t", "text.format", M{"template": "{b}"}, M{"b": "←same.result"})
			b.N("txt", "ui.text", nil, M{"text": "←t.text"})
			b.N("ret", "return.page", nil, M{"blocks": "←txt.blocks"})
			b.Then("ev", "ret")
		})
		e := New(compile(t, b, pageEnv), Options{Host: &fakeHost{}, Dir: t.TempDir()})
		e.SetSettings(map[string]any{"key": "key"})
		page, err := render(t, e)
		if err != nil || page["blocks"].([]any)[0].(map[string]any)["text"] != "true" {
			t.Errorf("%s: %v %v", algo, page, err)
		}
	}
}
