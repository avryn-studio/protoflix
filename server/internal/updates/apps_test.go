package updates

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/clientapps"
)

// appSource is a channel with one app, the TV's, signed by its key.
type appSource struct {
	srv      *httptest.Server
	pub      ed25519.PublicKey
	priv     ed25519.PrivateKey
	manifest AppManifest
	apk      []byte
	// sign signs the manifest's bytes: SignApp with priv unless a test says otherwise.
	sign func([]byte) []byte
}

func newAppSource(t *testing.T, apkFile string, code int64) *appSource {
	t.Helper()
	apk, err := os.ReadFile(filepath.Join("testdata", apkFile))
	if err != nil {
		t.Fatal(err)
	}
	s := &appSource{apk: apk}
	s.pub, s.priv = keys(t)
	s.sign = func(b []byte) []byte { return SignApp(b, s.priv) }
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := json.Marshal(s.manifest)
		switch r.URL.Path {
		case "/stable/apps/android-tv.json":
			_, _ = w.Write(raw)
		case "/stable/apps/android-tv.json.sig":
			_, _ = w.Write(s.sign(raw))
		case "/stable/apps/android-tv/app.apk":
			_, _ = w.Write(s.apk)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(s.srv.Close)
	s.manifest = AppManifest{Platform: "android-tv", Package: "dev.protoflix.tv", VersionCode: code, VersionName: "0.2." + itoa(code),
		MinServer: "1.0.0", ReleasedAt: time.Now().Add(-time.Hour), Expires: time.Now().Add(ManifestLife),
		APK: Artifact{URL: s.srv.URL + "/stable/apps/android-tv/app.apk", SHA256: sum(apk), Size: int64(len(apk))}, Signer: certA}
	return s
}

func itoa(n int64) string { b, _ := json.Marshal(n); return string(b) }

// carry puts a build of the TV app in a package's folder.
func carry(t *testing.T, dir string, code int64) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "android-tv.apk"), []byte("carried"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := clientapps.WriteMeta(filepath.Join(dir, "android-tv.json"), code, "carried"); err != nil {
		t.Fatal(err)
	}
}

// appService is a server of version 1.0.0 whose package carries the TV app at code 10, and which
// expects the TV app to be signed by the fixtures' key a. Layout "": it cannot update itself, and
// takes the apps all the same.
func (s *appSource) service(t *testing.T, policy string) (*Service, string) {
	t.Helper()
	clients := t.TempDir()
	carry(t, clients, 10)
	svc := New(Options{Dir: t.TempDir(), Version: "1.0.0", Keys: []ed25519.PublicKey{s.pub}, AllowLocal: true,
		ClientsDir: clients, AppSigners: map[string]string{"android-tv": certA, "android-mobile": certB}})
	svc.Configure(Settings{Enabled: true, Policy: policy, URL: s.srv.URL + "/stable/latest.json"})
	return svc, clients
}

func tvStatus(t *testing.T, svc *Service) AppStatus {
	t.Helper()
	for _, a := range svc.Status().Apps {
		if a.Platform == "android-tv" {
			return a
		}
	}
	t.Fatal("no TV app in the status")
	return AppStatus{}
}

func served(t *testing.T, svc *Service) *clientapps.Local {
	t.Helper()
	b, err := clientapps.Served(svc.o.ClientsDir, svc.takenDir(), "android-tv")
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAutoTakesANewerApp(t *testing.T) {
	src := newAppSource(t, "app-a.apk", 19)
	svc, _ := src.service(t, PolicyAuto)
	svc.tick(context.Background())
	b := served(t, svc)
	if !b.Taken || b.VersionCode != 19 || b.VersionName != "0.2.19" {
		t.Fatalf("served %+v; status %+v", b, tvStatus(t, svc))
	}
	if got, err := os.ReadFile(b.APK); err != nil || string(got) != string(src.apk) {
		t.Fatalf("file: %v", err)
	}
	if st := tvStatus(t, svc); st.State != AppIdle || st.Latest != nil || st.Served == nil || st.Served.Source != "channel" {
		t.Fatalf("status %+v", st)
	}
}

func TestNotifyWaitsForTheClick(t *testing.T) {
	src := newAppSource(t, "app-a.apk", 19)
	svc, _ := src.service(t, PolicyNotify)
	svc.tick(context.Background())
	if st := tvStatus(t, svc); st.State != AppAvailable || st.Latest == nil || st.Latest.VersionCode != 19 || st.Served.Source != "package" {
		t.Fatalf("before the click: %+v", st)
	}
	if served(t, svc).Taken {
		t.Fatal("taken without a click")
	}
	if _, err := svc.TakeApp("android-tv"); err != nil {
		t.Fatal(err)
	}
	svc.lastCheck = time.Now() // the click, not the daily check
	svc.tick(context.Background())
	if b := served(t, svc); !b.Taken || b.VersionCode != 19 {
		t.Fatalf("after the click: %+v", b)
	}
	if _, err := svc.TakeApp("android-mobile"); !errors.Is(err, ErrNoSuchApp) {
		t.Fatalf("unknown app: %v", err)
	}
}

func TestAppRefusals(t *testing.T) {
	for name, c := range map[string]struct {
		apk     string
		prepare func(*appSource)
		want    string // in the status error
	}{
		"manifest signed by another key": {"app-a.apk", func(s *appSource) {
			_, other := keys(t)
			s.sign = func(b []byte) []byte { return SignApp(b, other) }
		}, "signature does not match"},
		"server release signature": {"app-a.apk", func(s *appSource) {
			s.sign = func(b []byte) []byte { return Sign(b, s.priv) }
		}, "signature does not match"},
		"apk signed by another certificate":  {"app-b.apk", nil, "another certificate"},
		"manifest names another certificate": {"app-b.apk", func(s *appSource) { s.manifest.Signer = certB }, "another certificate"},
		"apk changed": {"app-a.apk", func(s *appSource) {
			s.apk = append([]byte(nil), s.apk...)
			s.apk[50] ^= 1
		}, "not what the manifest announces"},
		"manifest expired": {"app-a.apk", func(s *appSource) { s.manifest.Expires = time.Now().Add(-time.Minute) }, "out of date"},
		"another app's":    {"app-a.apk", func(s *appSource) { s.manifest.Package = "dev.protoflix.mobile" }, "not the manifest"},
		"unsigned apk":     {"app-unsigned.apk", nil, "no signing block"},
	} {
		t.Run(name, func(t *testing.T) {
			src := newAppSource(t, c.apk, 19)
			if c.prepare != nil {
				c.prepare(src)
			}
			svc, _ := src.service(t, PolicyAuto)
			svc.tick(context.Background())
			if b := served(t, svc); b.Taken || b.VersionCode != 10 {
				t.Fatalf("taken: %+v", b)
			}
			if st := tvStatus(t, svc); !strings.Contains(st.Error, c.want) {
				t.Fatalf("status %+v, want %q", st, c.want)
			}
		})
	}
}

func TestAppAskingForANewerServerIsNotTaken(t *testing.T) {
	src := newAppSource(t, "app-a.apk", 19)
	src.manifest.MinServer = "1.2.0"
	svc, _ := src.service(t, PolicyAuto)
	svc.tick(context.Background())
	st := tvStatus(t, svc)
	if st.State != AppNeedsServer || st.Latest == nil || st.Latest.MinServer != "1.2.0" || served(t, svc).Taken {
		t.Fatalf("status %+v", st)
	}
	if _, err := svc.TakeApp("android-tv"); !errors.Is(err, ErrAppNeedsServer) {
		t.Fatalf("click: %v", err)
	}
	// Once the server is new enough, it is.
	svc.o.Version = "1.2.0"
	svc.lastCheck = time.Time{}
	svc.tick(context.Background())
	if b := served(t, svc); !b.Taken || b.VersionCode != 19 {
		t.Fatalf("after the server's update: %+v", b)
	}
}

func TestAppNeverGoesBack(t *testing.T) {
	// Older than the package's.
	src := newAppSource(t, "app-a.apk", 9)
	svc, _ := src.service(t, PolicyAuto)
	svc.tick(context.Background())
	if b := served(t, svc); b.Taken || b.VersionCode != 10 {
		t.Fatalf("older than the package's: %+v", b)
	}
	if st := tvStatus(t, svc); st.State != AppIdle || st.Latest != nil {
		t.Fatalf("status %+v", st)
	}
	// Taken at 19, then the channel goes back to 15: 19 stays.
	src.manifest.VersionCode, src.manifest.VersionName = 19, "0.2.19"
	svc.lastCheck = time.Time{}
	svc.tick(context.Background())
	src.manifest.VersionCode, src.manifest.VersionName = 15, "0.2.15"
	svc.lastCheck = time.Time{}
	svc.tick(context.Background())
	if b := served(t, svc); !b.Taken || b.VersionCode != 19 {
		t.Fatalf("after the channel went back: %+v", b)
	}
	if _, err := svc.TakeApp("android-tv"); !errors.Is(err, ErrNoSuchApp) {
		t.Fatalf("click on an older build: %v", err)
	}
}

func TestPackageCatchingUpClearsTheTakenBuild(t *testing.T) {
	src := newAppSource(t, "app-a.apk", 19)
	svc, clients := src.service(t, PolicyAuto)
	svc.tick(context.Background())
	if !served(t, svc).Taken {
		t.Fatal("not taken")
	}
	carry(t, clients, 20) // a release of the server brought 20
	if b := served(t, svc); b.Taken || b.VersionCode != 20 {
		t.Fatalf("served %+v", b)
	}
	svc.lastCheck = time.Time{}
	svc.tick(context.Background())
	if _, _, err := clientapps.Taken(svc.takenDir(), "android-tv"); !errors.Is(err, clientapps.ErrNone) {
		t.Fatalf("taken build left: %v", err)
	}
}

func TestAppsStayOffWhenDisabled(t *testing.T) {
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true }))
	defer srv.Close()
	pub, _ := keys(t)
	clients := t.TempDir()
	carry(t, clients, 10)
	svc := New(Options{Dir: t.TempDir(), Version: "1.0.0", Keys: []ed25519.PublicKey{pub}, AllowLocal: true, ClientsDir: clients})
	svc.Configure(Settings{Enabled: false, Policy: PolicyAuto, URL: srv.URL + "/stable/latest.json"})
	svc.tick(context.Background())
	if _, err := svc.Check(context.Background()); !errors.Is(err, ErrDisabled) {
		t.Fatalf("check: %v", err)
	}
	if hit {
		t.Fatal("the source was asked")
	}
}

func TestAppManifestURL(t *testing.T) {
	if got := AppManifestURL("https://updates.protoflix.club/stable/latest.json", "android-tv"); got != "https://updates.protoflix.club/stable/apps/android-tv.json" {
		t.Fatal(got)
	}
}
