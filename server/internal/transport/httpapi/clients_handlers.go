package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/apierror"
)

// The native clients this server carries in its package, next to the web
// interface: a client learns which version is here and fetches it from its
// own server, never from elsewhere, so it is never out of step with the API
// it talks to. Android TV (ADR 0023) and the phone app (ADR 0033); the stores
// may come later.

const (
	androidTVApk  = "android-tv.apk"
	androidTVMeta = "android-tv.json" // the build's own output-metadata.json, as Gradle writes it
)

// carried is one app of the package: its file, its build's metadata, and how
// it is named to people.
type carried struct {
	apk, meta, name string
}

var carriedApps = map[string]carried{
	"android-tv":     {androidTVApk, androidTVMeta, "Android TV"},
	"android-mobile": {"android-mobile.apk", "android-mobile.json", "Android"},
}

// ClientBuild is a client the server can hand out.
type ClientBuild struct {
	Platform    string `json:"platform"`
	VersionCode int64  `json:"version_code"`
	VersionName string `json:"version_name"`
	SizeBytes   int64  `json:"size_bytes"`
	SHA256      string `json:"sha256"`
	URL         string `json:"url"`
}

type clientsAPI struct {
	*authAPI
	dir string

	mu     sync.Mutex
	cached map[string]cachedBuild
}

type cachedBuild struct {
	build *ClientBuild
	stamp time.Time
}

func (a *clientsAPI) register(mux *http.ServeMux) {
	// Written out, one per app: the contract test reads the routes from here.
	mux.HandleFunc("GET /api/v1/clients/android-tv", a.authed(a.handleInfo("android-tv")))
	mux.HandleFunc("GET /api/v1/clients/android-tv/apk", a.authed(a.handleApk("android-tv")))
	mux.HandleFunc("GET /api/v1/clients/android-mobile", a.authed(a.handleInfo("android-mobile")))
	mux.HandleFunc("GET /api/v1/clients/android-mobile/apk", a.authed(a.handleApk("android-mobile")))
}

var errNoClient = errors.New("no such app in this server's package")

// androidTV is the TV app's build (see describe).
func (a *clientsAPI) androidTV() (*ClientBuild, error) { return a.describe("android-tv") }

// describe reads a build's metadata and fingerprints the file, once per
// file: a new package replaces both, and the next call sees it.
func (a *clientsAPI) describe(platform string) (*ClientBuild, error) {
	app, ok := carriedApps[platform]
	if !ok {
		return nil, errNoClient
	}
	root, err := os.OpenRoot(a.dir)
	if err != nil {
		return nil, errNoClient
	}
	defer root.Close()
	st, err := root.Stat(app.apk)
	if err != nil || !st.Mode().IsRegular() {
		return nil, errNoClient
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if c, ok := a.cached[platform]; ok && c.build.SizeBytes == st.Size() && c.stamp.Equal(st.ModTime()) {
		return c.build, nil
	}
	raw, err := root.ReadFile(app.meta)
	if err != nil {
		return nil, errNoClient
	}
	var meta struct {
		Elements []struct {
			VersionCode int64  `json:"versionCode"`
			VersionName string `json:"versionName"`
		} `json:"elements"`
	}
	if err := json.Unmarshal(raw, &meta); err != nil || len(meta.Elements) == 0 || meta.Elements[0].VersionCode <= 0 {
		return nil, errNoClient
	}
	f, err := root.Open(app.apk)
	if err != nil {
		return nil, errNoClient
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return nil, err
	}
	b := &ClientBuild{
		Platform:    platform,
		VersionCode: meta.Elements[0].VersionCode,
		VersionName: meta.Elements[0].VersionName,
		SizeBytes:   n,
		SHA256:      hex.EncodeToString(h.Sum(nil)),
		URL:         "/api/v1/clients/" + platform + "/apk",
	}
	if a.cached == nil {
		a.cached = map[string]cachedBuild{}
	}
	a.cached[platform] = cachedBuild{b, st.ModTime()}
	return b, nil
}

func (a *clientsAPI) handleAndroidTV(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	a.handleInfo("android-tv")(w, r, p)
}

func (a *clientsAPI) handleAndroidTVApk(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	a.handleApk("android-tv")(w, r, p)
}

func (a *clientsAPI) handleInfo(platform string) func(http.ResponseWriter, *http.Request, identity.Principal) {
	return func(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
		b, err := a.describe(platform)
		if err != nil {
			a.noClient(w, r, platform, err)
			return
		}
		writeJSON(w, http.StatusOK, b)
	}
}

func (a *clientsAPI) handleApk(platform string) func(http.ResponseWriter, *http.Request, identity.Principal) {
	return func(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
		if _, err := a.describe(platform); err != nil {
			a.noClient(w, r, platform, err)
			return
		}
		root, err := os.OpenRoot(a.dir)
		if err != nil {
			a.noClient(w, r, platform, errNoClient)
			return
		}
		defer root.Close()
		f, err := root.Open(carriedApps[platform].apk)
		if err != nil {
			a.noClient(w, r, platform, errNoClient)
			return
		}
		defer f.Close()
		st, err := f.Stat()
		if err != nil {
			a.noClient(w, r, platform, err)
			return
		}
		w.Header().Set("Content-Type", "application/vnd.android.package-archive")
		w.Header().Set("Content-Disposition", `attachment; filename="protoflix-`+platform+`.apk"`)
		w.Header().Set("Cache-Control", "private, no-cache")
		http.ServeContent(w, r, "", st.ModTime(), f)
	}
}

func (a *clientsAPI) noClient(w http.ResponseWriter, r *http.Request, platform string, err error) {
	name := carriedApps[platform].name
	if errors.Is(err, errNoClient) || errors.Is(err, fs.ErrNotExist) {
		writeProblem(w, r, apierror.New(http.StatusNotFound, apierror.CodeNotFound, "This server carries no "+name+" app"))
		return
	}
	logRequestError(r, a.log, slog.LevelError, "carried app: request failed", err, http.StatusInternalServerError, string(apierror.CodeInternal))
	writeProblem(w, r, apierror.New(http.StatusInternalServerError, apierror.CodeInternal, "The "+name+" app could not be read"))
}
