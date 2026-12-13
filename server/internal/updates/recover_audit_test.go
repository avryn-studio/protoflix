package updates

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// Going back failed, the owner started the old server again and used it: the
// next start settles the update without putting the old copy over its base.
func TestABaseUsedSinceIsNeverReplaced(t *testing.T) {
	for _, installed := range []string{"1.0.0", "1.2.0"} {
		f := interrupted(t)
		os.WriteFile(f.a.Binary, []byte("ancien binaire"), 0o755)
		db := filepath.Join(f.data, "protoflix.db")
		os.WriteFile(db, []byte("trois semaines de plus"), 0o600)
		f.a.Installed = func(context.Context) (string, error) { return installed, nil }
		if did, err := f.a.Recover(context.Background()); !did || err != nil {
			t.Fatal(installed, did, err)
		}
		if got := read(t, db); got != "trois semaines de plus" || pending(f) {
			t.Fatalf("%s: base %q, journal %v", installed, got, pending(f))
		}
	}
}

// The old server does not answer either: its copy comes back, and the base
// replaced is kept beside.
func TestARecoveryKeepsTheBaseItReplaces(t *testing.T) {
	f := interrupted(t)
	f.healthy["1.1.0"] = false
	if _, err := f.a.Recover(context.Background()); err != nil {
		t.Fatal(err)
	}
	db := filepath.Join(f.data, "protoflix.db")
	if read(t, db) != "ancienne base" || read(t, db+asideSuffix) != "base migrée" {
		t.Fatal("the replaced base is not beside")
	}
}

// apt refuses (broken by another package): nothing is stopped.
func TestARefusingAptStopsNothing(t *testing.T) {
	body := []byte("un paquet")
	pub, raw, sig := signedRelease(t, "1.1.0", LayoutDeb, body)
	f := newFixture(t, LayoutDeb, raw, sig, body)
	f.a.Keys = []ed25519.PublicKey{pub}
	run := f.a.Run
	f.a.Run = func(ctx context.Context, name string, args ...string) error {
		_ = run(ctx, name, args...)
		if name == "apt-get" {
			return errors.New("unmet dependencies")
		}
		return nil
	}
	if err := f.a.Main(context.Background()); err == nil {
		t.Fatal("no error")
	}
	if slices.ContainsFunc(f.ran, func(c string) bool { return strings.HasPrefix(c, "systemctl") }) {
		t.Fatalf("the server was touched: %v", f.ran)
	}
}

// apt fails once the server is stopped, and again on the way back: the old
// version, still in place, is started.
func TestAFailingAptLeavesTheOldServerRunning(t *testing.T) {
	body := []byte("un paquet")
	pub, raw, sig := signedRelease(t, "1.1.0", LayoutDeb, body)
	f := newFixture(t, LayoutDeb, raw, sig, body)
	f.a.Keys = []ed25519.PublicKey{pub}
	f.a.Keep = filepath.Join(t.TempDir(), "keep")
	f.a.Installed = func(context.Context) (string, error) { return "1.0.0", nil }
	if err := os.MkdirAll(f.a.Keep, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := f.a.keepDeb(f.a.Binary, "1.0.0"); err != nil {
		t.Fatal(err)
	}
	run := f.a.Run
	f.a.Run = func(ctx context.Context, name string, args ...string) error {
		_ = run(ctx, name, args...)
		if name == "apt-get" && args[0] != "-s" {
			return errors.New("the lock is held")
		}
		return nil
	}
	if err := f.a.Main(context.Background()); err == nil {
		t.Fatal("no error")
	}
	if n := len(f.ran); f.ran[n-1] != "healthy 1.0.0" || f.ran[n-2] != "systemctl start protoflix.service" || pending(f) {
		t.Fatalf("pending %v: %v", pending(f), f.ran)
	}
}

// Refused while this server still runs: the page says why, and the button works again.
func TestAnUpdateRefusedEarlyIsSaid(t *testing.T) {
	src := newSource(t, "1.1.0", []byte("paquet"))
	svc := src.service(t)
	if _, err := svc.Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Apply(false); err != nil {
		t.Fatal(err)
	}
	svc.tick(context.Background())
	os.Remove(filepath.Join(svc.o.Dir, requestFile)) // taken
	svc.tick(context.Background())
	if st := svc.Status(); st.State != StateApplying {
		t.Fatalf("%+v", st)
	}
	b, _ := json.Marshal(Result{From: "1.0.0", To: "1.1.0", Error: "docker: pull: timeout", FinishedAt: time.Now().Add(time.Second)})
	os.WriteFile(filepath.Join(svc.o.Dir, resultFile), b, 0o644)
	svc.tick(context.Background())
	if st := svc.Status(); st.State != StateAvailable || st.LastError != "docker: pull: timeout" {
		t.Fatalf("%+v", st)
	}
	if _, err := svc.Apply(false); err != nil {
		t.Fatalf("a second click: %v", err)
	}
}

// cutImage leaves the containers as a power cut would.
func cutImage(t *testing.T, saved bool) (*fixture, *fakeDocker, imageJournal) {
	t.Helper()
	f, d := imageFixture(t, newDigest)
	old := strings.Repeat("a", 64)
	j := imageJournal{From: "1.0.0", To: "1.1.0", Old: old, Name: "protoflix-server-1", Saved: saved, UID: -1, GID: -1}
	if err := f.a.writeImageJournal(j); err != nil {
		t.Fatal(err)
	}
	d.containers[old].Running = false
	if saved {
		if err := f.a.saveDB(); err != nil {
			t.Fatal(err)
		}
		d.containers[old].Name += previousSuffix
	}
	return f, d, j
}

func withNew(f *fixture, d *fakeDocker, t *testing.T) {
	t.Helper()
	c := *d.containers[strings.Repeat("a", 64)]
	c.ID, c.Name, c.Image = strings.Repeat("c", 64), "/protoflix-server-1", "sha256:new"
	d.containers[c.ID] = &c
	if err := os.WriteFile(filepath.Join(f.data, "protoflix.db"), []byte("base migrée"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestAnInterruptedImageUpdateIsFinished(t *testing.T) {
	ctx := context.Background()
	db := func(f *fixture) string { return read(t, filepath.Join(f.data, "protoflix.db")) }
	check := func(f *fixture, d *fakeDocker, image, base string) {
		t.Helper()
		if err := f.a.recoverImage(ctx); err != nil {
			t.Fatal(err)
		}
		c, ok := d.byName("protoflix-server-1")
		if !ok || !c.Running || c.Image != image || len(d.containers) != 2 || db(f) != base || f.a.imagePending() {
			t.Fatalf("server %+v, %d containers, base %q, pending %v", c, len(d.containers), db(f), f.a.imagePending())
		}
	}
	t.Run("stopped, nothing copied yet", func(t *testing.T) {
		f, d, _ := cutImage(t, false)
		check(f, d, "sha256:old", "ancienne base")
	})
	t.Run("renamed, no new one yet", func(t *testing.T) {
		f, d, _ := cutImage(t, true)
		check(f, d, "sha256:old", "ancienne base")
	})
	t.Run("the new one answers", func(t *testing.T) {
		f, d, _ := cutImage(t, true)
		withNew(f, d, t)
		check(f, d, "sha256:new", "base migrée")
	})
	t.Run("the new one does not answer", func(t *testing.T) {
		f, d, _ := cutImage(t, true)
		withNew(f, d, t)
		orig := f.a.Healthy
		f.a.Healthy = func(ctx context.Context, v string) error {
			if c, _ := d.byName("protoflix-server-1"); c.Image == "sha256:new" {
				return errors.New("does not answer")
			}
			return orig(ctx, v)
		}
		check(f, d, "sha256:old", "ancienne base")
	})
}

// A container left by an older updater that died: it goes, the update goes on.
func TestALeftoverContainerDoesNotBlockUpdates(t *testing.T) {
	f, d := imageFixture(t, newDigest)
	c := *d.containers[strings.Repeat("a", 64)]
	c.ID, c.Name, c.Running = strings.Repeat("c", 64), c.Name+previousSuffix, false
	d.containers[c.ID] = &c
	if err := f.a.Main(context.Background()); err != nil {
		t.Fatal(err)
	}
	if s, ok := d.byName("protoflix-server-1"); !ok || s.Image != "sha256:new" {
		t.Fatalf("%+v", s)
	}
}
