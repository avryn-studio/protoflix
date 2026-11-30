package updates

import (
	"archive/tar"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// containerFixture: the updater container, the image in imageVersion, the
// app volume holding volumeVersion ("" for nothing), a request for a release.
func containerFixture(t *testing.T, imageVersion, volumeVersion, version string) *fixture {
	t.Helper()
	return containerFixtureEngine(t, imageVersion, volumeVersion, version, true)
}

// containerFixtureEngine: engine says whether the release's archive carries
// the engine launcher, as those from before 2026-11-30 do not. A volume
// release carries one.
func containerFixtureEngine(t *testing.T, imageVersion, volumeVersion, version string, engine bool) *fixture {
	t.Helper()
	entries := []tar.Header{{Name: "protoflix-" + version + "/", Typeflag: tar.TypeDir, Mode: 0o755},
		{Name: "protoflix-" + version + "/protoflix", Typeflag: tar.TypeReg, Mode: 0o755},
		{Name: "protoflix-" + version + "/install.sh", Typeflag: tar.TypeReg, Mode: 0o755},
		{Name: "protoflix-" + version + "/web/index.html", Typeflag: tar.TypeReg},
		{Name: "protoflix-" + version + "/clients/tv.apk", Typeflag: tar.TypeReg},
		{Name: "protoflix-" + version + "/ffmpeg/bin/ffmpeg", Typeflag: tar.TypeReg, Mode: 0o755},
		{Name: "protoflix-" + version + "/ffmpeg/lib/libx265.so.199", Typeflag: tar.TypeReg}}
	if engine {
		entries = append(entries, tar.Header{Name: "protoflix-" + version + "/protoflix-engine", Typeflag: tar.TypeReg, Mode: 0o755})
	}
	body := tarball(t, entries, "version "+version)
	pub, raw, sig := signedRelease(t, version, LayoutTar, body)
	f := newFixture(t, LayoutDocker, raw, sig, body)
	app := filepath.Join(t.TempDir(), "app")
	if volumeVersion != "" {
		rel := filepath.Join(app, ReleaseDir)
		if err := os.MkdirAll(filepath.Join(rel, "web"), 0o755); err != nil {
			t.Fatal(err)
		}
		os.WriteFile(filepath.Join(rel, "protoflix"), []byte("version "+volumeVersion), 0o755)
		os.WriteFile(filepath.Join(rel, "protoflix-engine"), []byte("version "+volumeVersion), 0o755)
		os.WriteFile(filepath.Join(rel, "web", "index.html"), []byte("version "+volumeVersion), 0o644)
		if err := writeRelease(rel, volumeVersion); err != nil {
			t.Fatal(err)
		}
	} else if err := os.MkdirAll(app, 0o755); err != nil {
		t.Fatal(err)
	}
	a := newContainerApplier(app, f.data, imageVersion, []ed25519.PublicKey{pub})
	a.Work, a.Owner, a.Now = f.a.Work, nil, time.Now
	f.with(a, t)
	a.Stop = func(context.Context) error { f.ran = append(f.ran, "hold"); return nil }
	a.Start = func(context.Context) error {
		f.ran = append(f.ran, "lift")
		if f.onInst != nil { // the new version's start: it migrates
			f.onInst()
			f.onInst = nil
		}
		return nil
	}
	f.healthy = map[string]bool{imageVersion: true, volumeVersion: true, version: true}
	return f
}

func (f *fixture) app() string { return f.a.appDir() }

func TestContainerInstallsIntoTheVolume(t *testing.T) {
	f := containerFixture(t, "1.0.0", "", "1.1.0")
	if f.a.Version != "1.0.0" {
		t.Fatalf("runs %s", f.a.Version)
	}
	if err := f.a.Main(context.Background()); err != nil {
		t.Fatal(err)
	}
	if res, err := ReadResult(filepath.Join(f.data, FolderName)); err != nil || !res.OK || res.To != "1.1.0" {
		t.Fatalf("%+v %v", res, err)
	}
	if got := ReadRelease(f.app()); got != "1.1.0" {
		t.Errorf("volume holds %q", got)
	}
	for _, p := range []string{"protoflix", "protoflix-engine", "web/index.html", "clients/tv.apk", "ffmpeg/bin/ffmpeg", "ffmpeg/lib/libx265.so.199"} {
		if got := read(t, filepath.Join(f.app(), ReleaseDir, p)); got != "version 1.1.0" {
			t.Errorf("%s: %q", p, got)
		}
	}
	for _, p := range []string{"install.sh", "../" + ReleaseDir + ".next", "../" + ReleaseDir + ".old"} {
		if _, err := os.Stat(filepath.Join(f.app(), ReleaseDir, p)); err == nil {
			t.Errorf("%s in the volume", p)
		}
	}
	if want := []string{"hold", "lift", "healthy 1.1.0"}; !slices.Equal(f.ran, want) {
		t.Errorf("%v, want %v", f.ran, want)
	}
	if f.a.current() != "1.1.0" {
		t.Errorf("then runs %s", f.a.current())
	}
}

func TestContainerGoesBackToTheImage(t *testing.T) {
	f := containerFixture(t, "1.0.0", "", "1.1.0")
	f.healthy["1.1.0"] = false
	f.onInst = func() { os.WriteFile(filepath.Join(f.data, "protoflix.db"), []byte("base migrée"), 0o600) }
	if err := f.a.Main(context.Background()); err == nil {
		t.Fatal("no error")
	}
	if res, _ := ReadResult(filepath.Join(f.data, FolderName)); !res.RolledBack {
		t.Fatalf("%+v", res)
	}
	if _, err := os.Stat(filepath.Join(f.app(), ReleaseDir)); !errors.Is(err, os.ErrNotExist) {
		t.Error("the volume still holds the release: the image's version would not run")
	}
	if got := read(t, filepath.Join(f.data, "protoflix.db")); got != "ancienne base" {
		t.Errorf("database: %q", got)
	}
	if f.ran[len(f.ran)-1] != "healthy 1.0.0" {
		t.Errorf("%v", f.ran)
	}
}

func TestContainerGoesBackToTheVolumeRelease(t *testing.T) {
	f := containerFixture(t, "1.0.0", "1.1.0", "1.2.0")
	if f.a.Version != "1.1.0" {
		t.Fatalf("runs %s", f.a.Version)
	}
	f.healthy["1.2.0"] = false
	if err := f.a.Main(context.Background()); err == nil {
		t.Fatal("no error")
	}
	if got := ReadRelease(f.app()); got != "1.1.0" {
		t.Errorf("volume holds %q", got)
	}
	for _, exe := range []string{"protoflix", "protoflix-engine"} {
		p := filepath.Join(f.app(), ReleaseDir, exe)
		if got := read(t, p); got != "version 1.1.0" {
			t.Errorf("%s: %q", exe, got)
		}
		if st, _ := os.Stat(p); runtime.GOOS != "windows" && st.Mode().Perm() != 0o755 {
			t.Errorf("%s mode %v", exe, st.Mode())
		}
	}
	if _, err := os.Stat(filepath.Join(f.app(), ReleaseDir, "clients")); err == nil {
		t.Error("the failed release's files stay")
	}
}

// An archive from before the engine launcher still installs, and leaves none
// of the release it replaces: the server falls back to itself.
func TestContainerArchiveWithoutTheEngine(t *testing.T) {
	f := containerFixtureEngine(t, "1.0.0", "1.1.0", "1.2.0", false)
	if err := f.a.Main(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := ReadRelease(f.app()); got != "1.2.0" {
		t.Errorf("volume holds %q", got)
	}
	if _, err := os.Stat(filepath.Join(f.app(), ReleaseDir, "protoflix-engine")); !errors.Is(err, os.ErrNotExist) {
		t.Error("the engine launcher of 1.1.0 stays beside the server of 1.2.0")
	}
}

// An image newer than the volume runs: going back from a failed update is
// emptying the volume, not restoring its older release.
func TestContainerImageNewerThanTheVolume(t *testing.T) {
	f := containerFixture(t, "1.3.0", "1.1.0", "1.4.0")
	if f.a.Version != "1.3.0" {
		t.Fatalf("runs %s", f.a.Version)
	}
	f.healthy["1.4.0"] = false
	f.a.Main(context.Background())
	if ReadRelease(f.app()) != "" {
		t.Error("the old release came back")
	}
}

func TestHoldWaitsForTheLauncher(t *testing.T) {
	f := containerFixture(t, "1.0.0", "", "1.1.0")
	a := newContainerApplier(f.app(), f.data, "1.0.0", nil)
	held := filepath.Join(f.data, FolderName, heldFile)
	os.WriteFile(held, nil, 0o600) // left from an earlier hold: not an answer
	go func() {
		for {
			if _, err := os.Stat(filepath.Join(f.app(), holdFile)); err == nil {
				time.Sleep(50 * time.Millisecond)
				os.WriteFile(held, nil, 0o600)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
	}()
	start := time.Now()
	if err := a.hold(context.Background()); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) < 40*time.Millisecond {
		t.Error("took the stale answer")
	}
	if err := a.lift(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.app(), holdFile)); err == nil {
		t.Error("still held")
	}
}

func TestLauncherRunsTheNewest(t *testing.T) {
	app := t.TempDir()
	l := Launcher{App: app, Image: "/usr/local/bin/protoflix", ImageVersion: "1.1.0", Args: []string{"serve"}, Logf: t.Logf}
	if c := l.command(); c.Path != l.Image {
		t.Errorf("empty volume: %s", c.Path)
	}
	rel := filepath.Join(app, ReleaseDir)
	os.MkdirAll(rel, 0o755)
	writeRelease(rel, "1.0.0")
	if c := l.command(); c.Path != l.Image {
		t.Errorf("older volume: %s", c.Path)
	}
	writeRelease(rel, "1.2.0")
	c := l.command()
	if c.Path != filepath.Join(rel, "protoflix") || !slices.Contains(c.Env, "PROTOFLIX_WEB_DIR="+filepath.Join(rel, "web")) {
		t.Errorf("newer volume: %s %v", c.Path, c.Env[len(c.Env)-1])
	}
}

func TestContainerTakesTheArchive(t *testing.T) {
	if ArtifactKind(LayoutDocker) != LayoutTar || ArtifactKind(LayoutDeb) != LayoutDeb {
		t.Error(ArtifactKind(LayoutDocker))
	}
	b, _ := json.Marshal(installedRelease{Version: "1.0.0"})
	if !strings.Contains(string(b), `"version":"1.0.0"`) {
		t.Error(string(b))
	}
}
