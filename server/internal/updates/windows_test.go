package updates

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/platform/winapp"
)

// winFixture is a Windows installation in version 1.0.0, with a file in the
// place of the services' setting: the rest is what runs there. It builds
// everywhere.
type winFixture struct {
	*fixture
	l       winapp.Layout
	service string // the version the services run
	stopped bool
}

func setupFile(t *testing.T, version string) []byte {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{winapp.Binary: "server " + version, "web/index.html": "page " + version} {
		p := filepath.Join(dir, "in", filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	stub := filepath.Join(dir, "stub")
	if err := os.WriteFile(stub, []byte("MZ a program"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "setup.exe")
	if err := winapp.Pack(out, stub, filepath.Join(dir, "in")); err != nil {
		t.Fatal(err)
	}
	return []byte(read(t, out))
}

func newWinFixture(t *testing.T, raw, sig, body []byte) *winFixture {
	t.Helper()
	f := &winFixture{fixture: newFixture(t, LayoutWin, raw, sig, body), service: "1.0.0"}
	f.l = winapp.Layout{Programs: filepath.Join(t.TempDir(), "Programs é"), Data: filepath.Dir(f.data)}
	if err := os.MkdirAll(f.l.App("1.0.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.l.App("1.0.0"), winapp.Binary), []byte("server 1.0.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	a := f.a
	a.Binary, a.Engine, a.Web = "", "", ""
	a.Keep = filepath.Join(t.TempDir(), "update")
	a.Place = func(file, version string) error {
		f.ran = append(f.ran, "place "+version)
		_, err := winapp.Place(f.l, file, version, func(dir string) error {
			if b, err := os.ReadFile(filepath.Join(dir, winapp.Binary)); err != nil || string(b) != "server "+version {
				return errors.New("another version inside")
			}
			return nil
		})
		return err
	}
	a.Switch = func(version string) error {
		if !f.stopped {
			t.Error("switched while the server runs")
		}
		if _, err := os.Stat(filepath.Join(f.l.App(version), winapp.Binary)); err != nil {
			t.Errorf("switched to a version that is not there: %v", err)
		}
		f.ran = append(f.ran, "switch "+version)
		f.service = version
		return nil
	}
	a.Installed = func(context.Context) (string, error) { return f.service, nil }
	a.Stop = func(context.Context) error { f.ran, f.stopped = append(f.ran, "stop"), true; return nil }
	a.Start = func(context.Context) error {
		f.ran, f.stopped = append(f.ran, "start"), false
		if f.service == "1.1.0" { // the new server migrates
			return os.WriteFile(filepath.Join(f.data, "protoflix.db"), []byte("base migrée"), 0o600)
		}
		return nil
	}
	return f
}

func winRelease(t *testing.T, version, inside string) *winFixture {
	t.Helper()
	body := setupFile(t, inside)
	pub, raw, sig := signedRelease(t, version, LayoutWin, body)
	f := newWinFixture(t, raw, sig, body)
	f.a.Keys = []ed25519.PublicKey{pub}
	return f
}

func (f *winFixture) base(t *testing.T) string { return read(t, filepath.Join(f.data, "protoflix.db")) }

func TestWindowsPutsTheReleaseBesideThenSwitches(t *testing.T) {
	f := winRelease(t, "1.1.0", "1.1.0")
	if err := f.a.Main(context.Background()); err != nil {
		t.Fatal(err)
	}
	if want := []string{"place 1.1.0", "stop", "switch 1.1.0", "start", "healthy 1.1.0"}; !slices.Equal(f.ran, want) {
		t.Errorf("ran %v, want %v", f.ran, want)
	}
	if got := read(t, filepath.Join(f.l.App("1.1.0"), "web", "index.html")); got != "page 1.1.0" {
		t.Errorf("web: %q", got)
	}
	r, err := ReadResult(filepath.Join(f.data, FolderName))
	if err != nil || !r.OK || r.To != "1.1.0" || pending(f.fixture) {
		t.Errorf("result %+v %v", r, err)
	}
	if _, err := os.Stat(f.a.Work); !errors.Is(err, os.ErrNotExist) {
		t.Error("the copy of the database stays")
	}
}

func TestWindowsGoesBackWithTheDatabase(t *testing.T) {
	f := winRelease(t, "1.1.0", "1.1.0")
	f.healthy["1.1.0"] = false
	if err := f.a.Main(context.Background()); err == nil {
		t.Fatal("no error")
	}
	if f.service != "1.0.0" || f.stopped || f.base(t) != "ancienne base" || pending(f.fixture) {
		t.Errorf("service %s, stopped %v, base %q: %v", f.service, f.stopped, f.base(t), f.ran)
	}
	if r, _ := ReadResult(filepath.Join(f.data, FolderName)); r.OK || !r.RolledBack {
		t.Errorf("result %+v", r)
	}
}

// What the signed list does not announce, or does not run, stops nothing.
func TestWindowsRefusesWithoutStopping(t *testing.T) {
	for name, f := range map[string]*winFixture{
		"another version inside": winRelease(t, "1.1.0", "1.2.0"),
		"changed on the disk": func() *winFixture {
			f := winRelease(t, "1.1.0", "1.1.0")
			p := filepath.Join(f.data, FolderName, downloadFile)
			b := []byte(read(t, p))
			b[len(b)/2] ^= 1
			os.WriteFile(p, b, 0o600)
			return f
		}(),
		"already in service": func() *winFixture {
			f := winRelease(t, "1.1.0", "1.1.0")
			f.service = "1.1.0"
			return f
		}(),
		"signed by another": func() *winFixture {
			f := winRelease(t, "1.1.0", "1.1.0")
			other, _ := keys(t)
			f.a.Keys = []ed25519.PublicKey{other}
			return f
		}(),
	} {
		before := f.service
		if err := f.a.Main(context.Background()); err == nil {
			t.Errorf("%s: installed", name)
		}
		if slices.Contains(f.ran, "stop") || f.service != before || f.base(t) != "ancienne base" {
			t.Errorf("%s: %v", name, f.ran)
		}
		if _, err := os.Stat(f.l.App("1.1.0")); err == nil && name != "already in service" {
			t.Errorf("%s: its folder stays", name)
		}
	}
}

// Power lost at each point after the server was stopped.
func TestWindowsInterrupted(t *testing.T) {
	for _, c := range []struct {
		name          string
		switched      bool
		answers       bool
		service, base string
	}{
		{"before the switch", false, true, "1.0.0", "ancienne base"},
		{"switched, answers", true, true, "1.1.0", "base migrée"},
		{"switched, does not answer", true, false, "1.0.0", "ancienne base"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := winRelease(t, "1.1.0", "1.1.0")
			f.healthy["1.1.0"] = c.answers
			f.stopped = true
			if err := f.a.Place(filepath.Join(f.data, FolderName, downloadFile), "1.1.0"); err != nil {
				t.Fatal(err)
			}
			if err := errors.Join(f.a.saveCurrent(), f.a.writeJournal("1.1.0")); err != nil {
				t.Fatal(err)
			}
			if c.switched {
				if err := errors.Join(f.a.Switch("1.1.0"), f.a.Start(context.Background())); err != nil {
					t.Fatal(err)
				}
			}
			if did, err := f.a.Recover(context.Background()); !did || err != nil {
				t.Fatal(did, err)
			}
			if f.service != c.service || f.base(t) != c.base || f.stopped || pending(f.fixture) {
				t.Errorf("service %s, base %q, stopped %v: %v", f.service, f.base(t), f.stopped, f.ran)
			}
			// The next update goes back to what is in service, not to the one before.
			if f.a.Version != c.service {
				t.Errorf("the next update would go back to %s, with %s in service", f.a.Version, c.service)
			}
		})
	}
}

// Servers installed before Windows' files existed read the same list.
func TestWindowsFilesDoNotDisturbTheOthers(t *testing.T) {
	src := newSource(t, "1.1.0", []byte("setup"))
	src.as = LayoutWin
	for layout, want := range map[string]bool{LayoutWin: true, LayoutDeb: false, LayoutTar: false, LayoutDocker: false} {
		svc := New(Options{Dir: t.TempDir(), Version: "1.0.0", Keys: []ed25519.PublicKey{src.pub}, Layout: layout, AllowLocal: true})
		svc.Configure(Settings{Enabled: true, URL: src.srv.URL + "/latest.json"})
		_, err := svc.Check(context.Background())
		if want != (err == nil) || (!want && !errors.Is(err, ErrNoArtifact)) {
			t.Errorf("%s: %v", layout, err)
		}
	}
}

// Nothing watches for the request there: the server starts the updater.
func TestWindowsAsksTheUpdater(t *testing.T) {
	src := newSource(t, "1.1.0", []byte("setup"))
	src.as = LayoutWin
	asked, fail := 0, error(nil)
	now := time.Now()
	svc := New(Options{Dir: t.TempDir(), Version: "1.0.0", Keys: []ed25519.PublicKey{src.pub}, Layout: LayoutWin, AllowLocal: true,
		Now: func() time.Time { return now },
		Ask: func() error {
			asked++
			return fail
		}})
	svc.Configure(Settings{Enabled: true, URL: src.srv.URL + "/latest.json"})
	ctx := context.Background()
	if _, err := svc.Check(ctx); err != nil {
		t.Fatal(err)
	}
	click := func() {
		t.Helper()
		if _, err := svc.Apply(false); err != nil {
			t.Fatal(err)
		}
		svc.tick(ctx)
	}
	fail = errors.New("access denied")
	click()
	request := filepath.Join(svc.o.Dir, requestFile)
	if st := svc.Status(); asked != 1 || st.State != StateAvailable || !strings.Contains(st.LastError, "access denied") {
		t.Fatalf("asked %d, %+v", asked, st)
	}
	if _, err := os.Stat(request); err == nil {
		t.Fatal("a request nobody was asked to take stays")
	}
	fail = nil
	click()
	if st := svc.Status(); asked != 2 || st.State != StateApplying {
		t.Fatalf("asked %d, %+v", asked, st)
	}
	var r Request
	if err := json.Unmarshal([]byte(read(t, request)), &r); err != nil || len(r.Manifest) == 0 {
		t.Fatalf("request: %v", err)
	}
	// It was ending when it was asked: once more, then given up.
	svc.tick(ctx)
	if asked != 3 {
		t.Fatalf("asked %d", asked)
	}
	now = now.Add(askedWait + time.Second)
	svc.tick(ctx)
	if st := svc.Status(); st.State != StateAvailable || !strings.Contains(st.LastError, "ProtoFlixUpdate") {
		t.Fatalf("%+v", st)
	}
}

func junction(link, to string) error {
	out, err := exec.Command("cmd", "/c", "mklink", "/J", link, to).CombinedOutput()
	if err != nil {
		return errors.New(string(out))
	}
	return nil
}

// The server's account turned its emptied folder into a link: not followed.
func TestWindowsDataFolderIsNotALink(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows only: elsewhere, an administrator may link this folder")
	}
	f := winRelease(t, "1.1.0", "1.1.0")
	link := filepath.Join(t.TempDir(), "data")
	if err := junction(link, f.data); err != nil {
		t.Fatal(err)
	}
	f.a.DataDir = link
	if err := f.a.Main(context.Background()); err == nil || !strings.Contains(err.Error(), "link") {
		t.Fatalf("got %v", err)
	}
	if len(f.ran) != 0 {
		t.Errorf("ran %v", f.ran)
	}
}
