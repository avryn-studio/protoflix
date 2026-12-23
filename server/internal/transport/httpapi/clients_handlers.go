package httpapi

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"sync"
	"time"

	"protoflix/server/internal/clientapps"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/apierror"
)

// The native clients this server hands out: the build its package carries, next to the web
// interface, or a newer one it took from the project's channel since (ADR 0063). A client learns
// which version is here and fetches it from its own server, never from elsewhere: a build that
// asks for a newer server is never taken. Android TV (ADR 0023) and the phone app (ADR 0033).

// The TV app's files in the package's folder (tests).
const (
	androidTVApk  = "android-tv.apk"
	androidTVMeta = "android-tv.json" // the build's own output-metadata.json, as Gradle writes it
)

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
	// taken holds the builds taken from the channel, "" for none.
	taken string

	mu     sync.Mutex
	cached map[string]cachedBuild
}

type cachedBuild struct {
	build *ClientBuild
	apk   string
	stamp time.Time
}

func (a *clientsAPI) register(mux *http.ServeMux) {
	// Written out, one per app: the contract test reads the routes from here.
	mux.HandleFunc("GET /api/v1/clients/android-tv", a.authed(a.handleInfo("android-tv")))
	mux.HandleFunc("GET /api/v1/clients/android-tv/apk", a.authed(a.handleApk("android-tv")))
	// The TV app's address for a browser that is not signed in: the TV's own, before it has the app.
	mux.HandleFunc("POST /api/v1/clients/android-tv/ticket", a.authed(a.handleTVTicket))
	mux.HandleFunc("GET /api/v1/files/android-tv/{ticket}", a.ticketed(func(*http.Request) string { return tvAppTicket }, a.handleApk("android-tv")))
	mux.HandleFunc("GET /api/v1/clients/android-mobile", a.authed(a.handleInfo("android-mobile")))
	mux.HandleFunc("GET /api/v1/clients/android-mobile/apk", a.authed(a.handleApk("android-mobile")))
}

const (
	tvAppTicket     = "app:android-tv"
	tvAppTicketLife = 24 * time.Hour
)

func (a *clientsAPI) handleTVTicket(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	if _, err := a.describe("android-tv"); err != nil {
		a.noClient(w, r, "android-tv", err)
		return
	}
	a.giveTicket(w, r, "/api/v1/files/android-tv/", tvAppTicket, tvAppTicketLife)
}

var errNoClient = errors.New("no such app in this server's package")

// androidTV is the TV app's build (see describe).
func (a *clientsAPI) androidTV() (*ClientBuild, error) { return a.describe("android-tv") }

// describe reads the served build's metadata and fingerprints its file, once per file: a new
// package or a taken build replaces it, and the next call sees it.
func (a *clientsAPI) describe(platform string) (*ClientBuild, error) {
	b, _, err := a.served(platform)
	return b, err
}

func (a *clientsAPI) served(platform string) (*ClientBuild, string, error) {
	l, err := clientapps.Served(a.dir, a.taken, platform)
	if err != nil {
		return nil, "", errNoClient
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if c, ok := a.cached[platform]; ok && c.apk == l.APK && c.build.SizeBytes == l.Size && c.stamp.Equal(l.ModTime) &&
		c.build.VersionCode == l.VersionCode {
		return c.build, l.APK, nil
	}
	f, err := os.Open(l.APK)
	if err != nil {
		return nil, "", errNoClient
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, f)
	if err != nil {
		return nil, "", err
	}
	b := &ClientBuild{
		Platform:    platform,
		VersionCode: l.VersionCode,
		VersionName: l.VersionName,
		SizeBytes:   n,
		SHA256:      hex.EncodeToString(h.Sum(nil)),
		URL:         "/api/v1/clients/" + platform + "/apk",
	}
	if a.cached == nil {
		a.cached = map[string]cachedBuild{}
	}
	a.cached[platform] = cachedBuild{b, l.APK, l.ModTime}
	return b, l.APK, nil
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
		_, path, err := a.served(platform)
		if err != nil {
			a.noClient(w, r, platform, err)
			return
		}
		f, err := os.Open(path)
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
	name := clientapps.Apps[platform].Name
	if errors.Is(err, errNoClient) || errors.Is(err, fs.ErrNotExist) {
		writeProblem(w, r, apierror.New(http.StatusNotFound, apierror.CodeNotFound, "This server carries no "+name+" app"))
		return
	}
	logRequestError(r, a.log, slog.LevelError, "carried app: request failed", err, http.StatusInternalServerError, string(apierror.CodeInternal))
	writeProblem(w, r, apierror.New(http.StatusInternalServerError, apierror.CodeInternal, "The "+name+" app could not be read"))
}
