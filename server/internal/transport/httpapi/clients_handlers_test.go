package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/clientapps"
	"protoflix/server/internal/identity"
)

func clientsFor(t *testing.T, dir string) *clientsAPI {
	t.Helper()
	return &clientsAPI{authAPI: &authAPI{log: slog.New(slog.NewTextHandler(io.Discard, nil))}, dir: dir}
}

func writeClient(t *testing.T, dir string, apk []byte, code int, name string) {
	t.Helper()
	meta := `{"version":3,"elements":[{"type":"SINGLE","versionCode":` + itoa(code) + `,"versionName":"` + name + `","outputFile":"app-release.apk"}]}`
	if err := os.WriteFile(filepath.Join(dir, androidTVMeta), []byte(meta), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, androidTVApk), apk, 0o644); err != nil {
		t.Fatal(err)
	}
}

func itoa(n int) string { b, _ := json.Marshal(n); return string(b) }

func TestAndroidTVClientIsDescribedAndServed(t *testing.T) {
	dir := t.TempDir()
	apk := []byte("PK\x03\x04 not a real package, but bytes all the same")
	writeClient(t, dir, apk, 7, "0.2.0")
	a := clientsFor(t, dir)

	w := httptest.NewRecorder()
	a.handleAndroidTV(w, httptest.NewRequest("GET", "/api/v1/clients/android-tv", nil), identity.Principal{})
	if w.Code != http.StatusOK {
		t.Fatalf("info: %d %s", w.Code, w.Body)
	}
	var got ClientBuild
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(apk)
	want := ClientBuild{Platform: "android-tv", VersionCode: 7, VersionName: "0.2.0", SizeBytes: int64(len(apk)), SHA256: hex.EncodeToString(sum[:]), URL: "/api/v1/clients/android-tv/apk"}
	if got != want {
		t.Fatalf("info = %+v, want %+v", got, want)
	}

	w = httptest.NewRecorder()
	a.handleAndroidTVApk(w, httptest.NewRequest("GET", "/api/v1/clients/android-tv/apk", nil), identity.Principal{})
	if w.Code != http.StatusOK || w.Body.String() != string(apk) || w.Header().Get("Content-Type") != "application/vnd.android.package-archive" {
		t.Fatalf("apk: %d %q %q", w.Code, w.Header().Get("Content-Type"), w.Body)
	}

	// A resumed download asks for the rest.
	r := httptest.NewRequest("GET", "/api/v1/clients/android-tv/apk", nil)
	r.Header.Set("Range", "bytes=4-")
	w = httptest.NewRecorder()
	a.handleAndroidTVApk(w, r, identity.Principal{})
	if w.Code != http.StatusPartialContent || w.Body.String() != string(apk[4:]) {
		t.Fatalf("range: %d %q", w.Code, w.Body)
	}
}

func TestAndroidTVClientFollowsANewPackage(t *testing.T) {
	dir := t.TempDir()
	writeClient(t, dir, []byte("first"), 1, "0.1.0")
	a := clientsFor(t, dir)
	if b, err := a.androidTV(); err != nil || b.VersionCode != 1 {
		t.Fatalf("first = %+v, %v", b, err)
	}
	writeClient(t, dir, []byte("second, longer"), 2, "0.2.0")
	later := time.Now().Add(time.Minute)
	if err := os.Chtimes(filepath.Join(dir, androidTVApk), later, later); err != nil {
		t.Fatal(err)
	}
	if b, err := a.androidTV(); err != nil || b.VersionCode != 2 || b.SizeBytes != int64(len("second, longer")) {
		t.Fatalf("second = %+v, %v", b, err)
	}
}

func TestNoAndroidTVClientIsNotFound(t *testing.T) {
	for name, prepare := range map[string]func(dir string){
		"empty folder": func(string) {},
		"no metadata":  func(dir string) { _ = os.WriteFile(filepath.Join(dir, androidTVApk), []byte("x"), 0o644) },
		"broken metadata": func(dir string) {
			writeClient(t, dir, []byte("x"), 1, "a")
			_ = os.WriteFile(filepath.Join(dir, androidTVMeta), []byte("{"), 0o644)
		},
		"no version":       func(dir string) { writeClient(t, dir, []byte("x"), 0, "a") },
		"folder is absent": func(dir string) { _ = os.RemoveAll(dir) },
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			prepare(dir)
			a := clientsFor(t, dir)
			for _, h := range []func(http.ResponseWriter, *http.Request, identity.Principal){a.handleAndroidTV, a.handleAndroidTVApk} {
				w := httptest.NewRecorder()
				h(w, httptest.NewRequest("GET", "/api/v1/clients/android-tv", nil), identity.Principal{})
				if w.Code != http.StatusNotFound || code(t, w) != "not_found" {
					t.Fatalf("%d %s", w.Code, w.Body)
				}
			}
		})
	}
}

// The phone app is carried the same way, beside the TV's and apart from it.
func TestPhoneAppIsCarriedApart(t *testing.T) {
	dir := t.TempDir()
	writeClient(t, dir, []byte("tv"), 4, "0.2.2")
	a := clientsFor(t, dir)
	info := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		a.handleInfo("android-mobile")(w, httptest.NewRequest("GET", "/api/v1/clients/android-mobile", nil), identity.Principal{})
		return w
	}
	if w := info(); w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), "no Android app") {
		t.Fatalf("no phone app: %d %s", w.Code, w.Body)
	}
	meta := `{"version":3,"elements":[{"type":"SINGLE","versionCode":2,"versionName":"0.2.0","outputFile":"x.apk"}]}`
	if err := os.WriteFile(filepath.Join(dir, "android-mobile.json"), []byte(meta), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "android-mobile.apk"), []byte("phone"), 0o644); err != nil {
		t.Fatal(err)
	}
	var got ClientBuild
	if err := json.Unmarshal(info().Body.Bytes(), &got); err != nil || got.Platform != "android-mobile" || got.VersionCode != 2 ||
		got.URL != "/api/v1/clients/android-mobile/apk" {
		t.Fatalf("phone: %v %+v", err, got)
	}
	w := httptest.NewRecorder()
	a.handleApk("android-mobile")(w, httptest.NewRequest("GET", got.URL, nil), identity.Principal{})
	if w.Body.String() != "phone" || !strings.Contains(w.Header().Get("Content-Disposition"), "protoflix-android-mobile.apk") {
		t.Fatalf("apk: %q %q", w.Body, w.Header().Get("Content-Disposition"))
	}
	if tv, _ := a.androidTV(); tv == nil || tv.VersionCode != 4 {
		t.Fatalf("tv: %+v", tv)
	}
}

// A build taken from the channel (ADR 0063) is served when it is newer than the package's, and
// only then.
func TestTakenBuildIsServedWhenNewer(t *testing.T) {
	dir, taken := t.TempDir(), t.TempDir()
	writeClient(t, dir, []byte("carried"), 10, "0.2.10")
	a := clientsFor(t, dir)
	a.taken = taken
	put := func(code int64, body string) {
		d := clientapps.TakenDir(taken, "android-tv", code)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(d, clientapps.TakenAPK), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := clientapps.WriteMeta(filepath.Join(d, clientapps.TakenMeta), code, "taken"); err != nil {
			t.Fatal(err)
		}
	}
	apk := func() string {
		w := httptest.NewRecorder()
		a.handleAndroidTVApk(w, httptest.NewRequest("GET", "/api/v1/clients/android-tv/apk", nil), identity.Principal{})
		return w.Body.String()
	}
	put(9, "older")
	if b, _ := a.androidTV(); b == nil || b.VersionCode != 10 || apk() != "carried" {
		t.Fatalf("older taken build served: %+v", b)
	}
	put(12, "newer")
	if b, _ := a.androidTV(); b == nil || b.VersionCode != 12 || b.SizeBytes != 5 || apk() != "newer" {
		t.Fatalf("newer taken build not served: %+v", b)
	}
	writeClient(t, dir, []byte("carried, newest"), 13, "0.2.13")
	if b, _ := a.androidTV(); b == nil || b.VersionCode != 13 || apk() != "carried, newest" {
		t.Fatalf("newer package not served: %+v", b)
	}
}
