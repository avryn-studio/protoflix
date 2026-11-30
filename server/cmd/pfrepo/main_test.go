package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"protoflix/server/internal/modules"
	"protoflix/server/internal/modules/external"
	"protoflix/server/internal/modules/repo"
	"protoflix/server/internal/modules/store"
	"protoflix/server/internal/platform/outbound"
)

const platform = "linux/amd64"

// stub stands for the program: this test is about what reaches the disk.
type stub struct{ id string }

func (s stub) Manifest() modules.Manifest {
	return modules.Manifest{ID: s.id, Name: s.id, Category: "metadata", Support: "validated"}
}
func (s stub) Configure(context.Context, bool, map[string]any) {}
func (s stub) Check(context.Context) error                     { return nil }
func (s stub) Unavailable() string                             { return "" }
func (s stub) Purge(context.Context) error                     { return nil }
func (s stub) Close()                                          {}

type noCatalog struct{}

func (noCatalog) ClearSettings(context.Context, string) error { return nil }
func (noCatalog) Has(string) bool                             { return false }
func (noCatalog) Swap(context.Context, modules.Module) error  { return nil }

func tool(t *testing.T, args ...string) string {
	t.Helper()
	var out bytes.Buffer
	if err := run(args, &out); err != nil {
		t.Fatalf("pfrepo %s: %v", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(out.String())
}

func moduleFolder(t *testing.T, version, program string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "bin"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := `{"protocol":1,"id":"demo.mod","version":"` + version + `","name":"Demo","category":"metadata","support":"validated","program":"prog"}`
	if err := os.WriteFile(filepath.Join(dir, repo.ManifestName), []byte(manifest), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bin", "prog"), []byte(program), 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// The whole way, with keys made for this test: what the tool publishes is what a
// server accepts, from the repository and from a file.
func TestPublishedRepositoryIsAccepted(t *testing.T) {
	keys, repoDir := t.TempDir(), filepath.Join(t.TempDir(), "repo")
	key := func(name string) string { return filepath.Join(keys, name) }
	rootPub := tool(t, "keygen", "-o", key("root"))
	relPub := tool(t, "keygen", "-o", key("release"))
	ixPub := tool(t, "keygen", "-o", key("index"))

	if err := os.MkdirAll(repoDir, 0o755); err != nil {
		t.Fatal(err)
	}
	tool(t, "root", "-key", key("root"), "-version", "1", "-release", relPub, "-index", ixPub, "-repo", repoDir)
	tool(t, "release", "-key", key("release"), "-sequence", "1", "-module", platform+"="+moduleFolder(t, "1.0", "one"), "-repo", repoDir)
	tool(t, "index", "-key", key("index"), "-life", "1h", "-repo", repoDir)

	// Only what is served.
	srv := httptest.NewServer(http.FileServer(http.Dir(repoDir)))
	defer srv.Close()
	anchor, err := repo.ParseKey(rootPub)
	if err != nil {
		t.Fatal(err)
	}
	newStore := func(dir string) *store.Store {
		st, err := store.New(store.Options{DataDir: dir, OfficialURL: srv.URL, OfficialKey: anchor, Platform: platform,
			Client: outbound.New(outbound.Options{AnyHost: true, AllowPrivate: true, AllowHTTP: true, Stream: true, MaxBody: repo.MaxArchive}),
			Build:  func(d external.Definition, _ string, _ external.Options) store.Runner { return stub{id: d.ID} }})
		if err != nil {
			t.Fatal(err)
		}
		st.SetCatalog(noCatalog{})
		return st
	}
	ctx := context.Background()
	st := newStore(t.TempDir())
	ov, err := st.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Offers) != 1 || ov.Offers[0].ID != "demo.mod" {
		b, _ := json.Marshal(ov)
		t.Fatalf("overview: %s", b)
	}
	if err := st.Install(ctx, store.OfficialID, "demo.mod", ov.Offers[0].Sequence, ov.Offers[0].CapabilitiesDigest, false); err != nil {
		t.Fatal(err)
	}

	// Each new index goes up, and each new version too.
	tool(t, "release", "-key", key("release"), "-sequence", "2", "-module", platform+"="+moduleFolder(t, "2.0", "two"), "-repo", repoDir)
	tool(t, "index", "-key", key("index"), "-life", "1h", "-repo", repoDir)
	if ov, err = st.Check(ctx); err != nil {
		t.Fatal(err)
	}
	if len(ov.Offers) != 1 || !ov.Offers[0].Update || ov.Offers[0].Version != "2.0" {
		b, _ := json.Marshal(ov)
		t.Fatalf("update: %s", b)
	}
	if err := st.Install(ctx, store.OfficialID, "demo.mod", ov.Offers[0].Sequence, ov.Offers[0].CapabilitiesDigest, false); err != nil {
		t.Fatal(err)
	}

	// From a file, on a server with no repository.
	file := filepath.Join(t.TempDir(), "demo.pfmod")
	tool(t, "bundle", "-repo", repoDir, "-id", "demo.mod", "-sequence", "2", "-platform", platform, "-o", file)
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	other := newStore(t.TempDir())
	o, err := other.StageFile(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	if !o.Official || o.Version != "2.0" {
		t.Fatalf("offer %+v", o)
	}
	if _, err := other.InstallFile(ctx, o.Token, o.CapabilitiesDigest, false); err != nil {
		t.Fatal(err)
	}
}

func TestRevocationIsNeverForgotten(t *testing.T) {
	keys, repoDir := t.TempDir(), t.TempDir()
	key := func(name string) string { return filepath.Join(keys, name) }
	rootPub := tool(t, "keygen", "-o", key("root"))
	other := tool(t, "keygen", "-o", key("other"))
	stolen := tool(t, "keygen", "-o", key("stolen"))
	tool(t, "root", "-key", key("root"), "-version", "1", "-release", other, "-index", other, "-revoke", stolen, "-repo", repoDir)
	tool(t, "root", "-key", key("root"), "-version", "2", "-release", other, "-index", other, "-repo", repoDir)
	b, err := os.ReadFile(filepath.Join(repoDir, repo.RootFile))
	if err != nil {
		t.Fatal(err)
	}
	anchor, err := repo.ParseKey(rootPub)
	if err != nil {
		t.Fatal(err)
	}
	r, err := repo.OpenRoot(b, anchor, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(r.RevokedIDs()) != 1 {
		t.Errorf("revoked %v", r.RevokedKeys)
	}
}

func TestToolRefusesMistakesThatWouldLockServersOut(t *testing.T) {
	keys, repoDir := t.TempDir(), t.TempDir()
	key := func(name string) string { return filepath.Join(keys, name) }
	pub := tool(t, "keygen", "-o", key("root"))
	other := tool(t, "keygen", "-o", key("other"))
	tool(t, "keygen", "-o", key("release"))
	tool(t, "root", "-key", key("root"), "-version", "2", "-release", pub, "-index", pub, "-repo", repoDir)
	var out bytes.Buffer
	for name, args := range map[string][]string{
		"a root that does not go up":    {"root", "-key", key("root"), "-version", "2", "-release", pub, "-index", pub, "-repo", repoDir},
		"a root with another key":       {"root", "-key", key("other"), "-version", "3", "-release", other, "-index", other, "-repo", repoDir},
		"a key file that exists":        {"keygen", "-o", key("root")},
		"a folder that is not a module": {"release", "-key", key("release"), "-sequence", "1", "-module", platform + "=" + t.TempDir(), "-repo", repoDir},
	} {
		if err := run(args, &out); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	tool(t, "release", "-key", key("release"), "-sequence", "5", "-module", platform+"="+moduleFolder(t, "1.0", "x"), "-repo", repoDir)
	if err := run([]string{"release", "-key", key("release"), "-sequence", "5", "-module", platform + "=" + moduleFolder(t, "1.1", "y"), "-repo", repoDir}, &out); err == nil {
		t.Error("a sequence that does not go up: accepted")
	}
}
