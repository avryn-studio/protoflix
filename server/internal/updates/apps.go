package updates

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/clientapps"
)

// The apps' channel (ADR 0063): a signed manifest per app beside the server's, which the server
// takes between two of its own releases. The devices keep asking their own server, and nothing else.

// AppManifest describes the latest build of an app on the channel.
type AppManifest struct {
	Platform    string    `json:"platform"`
	Package     string    `json:"package"`
	VersionCode int64     `json:"version_code"`
	VersionName string    `json:"version_name"`
	MinServer   string    `json:"min_server"`
	ReleasedAt  time.Time `json:"released_at"`
	Expires     time.Time `json:"expires"`
	Notes       string    `json:"notes,omitempty"`
	APK         Artifact  `json:"apk"`
	// Signer is the SHA-256 of the APK's certificate, as apksigner prints it.
	Signer string `json:"signer_sha256"`
}

// appSignedPrefix keeps an app's signature from ever passing for a server release's, and back.
const appSignedPrefix = "protoflix-app-update-v1\n"

// maxAPK bounds an app, whatever its manifest says.
const maxAPK = 512 << 20

// SignApp signs an app manifest's bytes.
func SignApp(raw []byte, key ed25519.PrivateKey) []byte {
	return ed25519.Sign(key, append([]byte(appSignedPrefix), raw...))
}

// VerifyApp checks an app manifest's signature, then reads it, for the platform asked.
func VerifyApp(raw, sig []byte, keys []ed25519.PublicKey, platform string) (AppManifest, error) {
	msg := append([]byte(appSignedPrefix), raw...)
	if !slices.ContainsFunc(keys, func(k ed25519.PublicKey) bool {
		return len(k) == ed25519.PublicKeySize && ed25519.Verify(k, msg, sig)
	}) {
		return AppManifest{}, ErrBadSignature
	}
	var m AppManifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return AppManifest{}, fmt.Errorf("%w: %v", ErrBadManifest, err)
	}
	app, ok := clientapps.Apps[platform]
	switch {
	case !ok || m.Platform != platform || m.Package != app.Package:
		return AppManifest{}, fmt.Errorf("%w: not the manifest of %s", ErrBadManifest, platform)
	case m.VersionCode <= 0 || m.VersionName == "":
		return AppManifest{}, fmt.Errorf("%w: no version", ErrBadManifest)
	case m.MinServer != "" && !validVersion(m.MinServer):
		return AppManifest{}, fmt.Errorf("%w: min_server %q", ErrBadManifest, m.MinServer)
	case len(m.APK.SHA256) != 64 || m.APK.Size <= 0 || m.APK.Size > maxAPK || !strings.HasPrefix(m.APK.URL, "http"):
		return AppManifest{}, fmt.Errorf("%w: apk", ErrBadManifest)
	case len(m.Signer) != 64:
		return AppManifest{}, fmt.Errorf("%w: signer", ErrBadManifest)
	}
	m.Signer = strings.ToLower(m.Signer)
	return m, nil
}

func validVersion(s string) bool { _, err := parseVersion(s); return err == nil }

// Fresh says whether an app manifest is still to be believed at now: as a server's (Manifest.Fresh).
func (m AppManifest) Fresh(now time.Time) error { return Manifest{Expires: m.Expires}.Fresh(now) }

// AppManifestURL is where an app's manifest sits: apps/<platform>.json beside the server's.
func AppManifestURL(manifest, platform string) string {
	i := strings.LastIndexByte(manifest, '/')
	return manifest[:i+1] + "apps/" + platform + ".json"
}

// TakenClientsDir is where the server keeps the builds it took, in its data folder: the package's
// folder belongs to root.
func TakenClientsDir(dataDir string) string { return filepath.Join(dataDir, FolderName, "clients") }

// States of an app on the channel.
const (
	AppIdle        = "idle"         // nothing newer than what is served
	AppAvailable   = "available"    // newer, waiting for the click
	AppNeedsServer = "needs_server" // newer, but asks for a newer server
	AppTaking      = "downloading"
)

// AppStatus is what the admin screen says of an app.
type AppStatus struct {
	Platform string      `json:"platform"`
	Name     string      `json:"name"`
	Served   *AppVersion `json:"served"`
	Latest   *AppRelease `json:"latest"`
	State    string      `json:"state"`
	Error    string      `json:"error,omitempty"`
}

// AppVersion is the build devices get from this server.
type AppVersion struct {
	VersionCode int64  `json:"version_code"`
	VersionName string `json:"version_name"`
	// Source: "package", with the server, or "channel", taken since.
	Source string `json:"source"`
}

// AppRelease is a newer build on the channel.
type AppRelease struct {
	VersionCode int64     `json:"version_code"`
	VersionName string    `json:"version_name"`
	MinServer   string    `json:"min_server"`
	ReleasedAt  time.Time `json:"released_at"`
	Notes       string    `json:"notes,omitempty"`
	SizeBytes   int64     `json:"size_bytes"`
}

type appState struct {
	latest *AppManifest
	state  string
	err    string
	wanted bool
}

// ErrNoSuchApp is an app the channel does not offer here.
var ErrNoSuchApp = &Error{"update_no_app", 404, "no newer build of this app is known"}

// ErrAppNeedsServer is a build that asks for a newer server.
var ErrAppNeedsServer = &Error{"update_app_needs_server", 409, "this build of the app asks for a newer server"}

func (s *Service) appsUsable() bool {
	return s.o.ClientsDir != "" && s.trust().Usable()
}

func (s *Service) takenDir() string { return filepath.Join(s.o.Dir, "clients") }

func (s *Service) appSigner(platform string) string {
	if v, ok := s.o.AppSigners[platform]; ok {
		return v
	}
	return clientapps.Apps[platform].Signer
}

// appsStatus is the admin view of the apps; mu is held.
func (s *Service) appsStatus() []AppStatus {
	if !s.appsUsable() {
		return nil
	}
	var out []AppStatus
	for _, p := range clientapps.Platforms() {
		st := AppStatus{Platform: p, Name: clientapps.Apps[p].Name, State: AppIdle}
		if b, err := clientapps.Served(s.o.ClientsDir, s.takenDir(), p); err == nil {
			src := "package"
			if b.Taken {
				src = "channel"
			}
			st.Served = &AppVersion{VersionCode: b.VersionCode, VersionName: b.VersionName, Source: src}
		}
		if a := s.apps[p]; a != nil {
			st.State, st.Error = a.state, a.err
			if m := a.latest; m != nil {
				st.Latest = &AppRelease{VersionCode: m.VersionCode, VersionName: m.VersionName, MinServer: m.MinServer,
					ReleasedAt: m.ReleasedAt, Notes: m.Notes, SizeBytes: m.APK.Size}
			}
		}
		out = append(out, st)
	}
	return out
}

// TakeApp is the click: take the newer build of an app known on the channel. It returns before
// the download ends.
func (s *Service) TakeApp(platform string) (Status, error) {
	s.mu.Lock()
	a := s.apps[platform]
	switch {
	case !s.settings.Enabled || !s.appsUsable():
		s.mu.Unlock()
		return s.Status(), ErrDisabled
	case a == nil || a.latest == nil:
		s.mu.Unlock()
		return s.Status(), ErrNoSuchApp
	case a.state == AppNeedsServer:
		s.mu.Unlock()
		return s.Status(), ErrAppNeedsServer
	}
	a.wanted = true
	s.mu.Unlock()
	s.nudge()
	return s.Status(), nil
}

// checkApps asks the channel for each app; op is held. A source without apps leaves them alone.
func (s *Service) checkApps(ctx context.Context) {
	s.mu.Lock()
	c := s.settings
	s.mu.Unlock()
	if !c.Enabled || c.URL == "" || !s.appsUsable() {
		return
	}
	s.cleanTaken()
	hc := s.client(false)
	keys, err := s.releaseKeys(ctx, hc, c.URL)
	if err != nil {
		s.o.Log.WarnContext(ctx, "updates: apps not checked", slog.Any("error", err))
		return
	}
	var found []string
	defer func() {
		if len(found) == 0 {
			s.o.Log.InfoContext(ctx, "updates: apps checked, nothing new", slog.String("source", c.URL))
			return
		}
		s.o.Log.InfoContext(ctx, "updates: apps checked, new builds", slog.String("source", c.URL), slog.Any("found", found))
	}()
	for _, p := range clientapps.Platforms() {
		m, err := s.fetchApp(ctx, c.URL, p, keys)
		s.mu.Lock()
		if s.apps == nil {
			s.apps = map[string]*appState{}
		}
		a := s.apps[p]
		if a == nil {
			a = &appState{state: AppIdle}
			s.apps[p] = a
		}
		switch {
		case errors.Is(err, errNoApp):
			a.latest, a.state, a.err = nil, AppIdle, ""
		case err != nil:
			a.err = err.Error()
			s.o.Log.WarnContext(ctx, "updates: app check failed", slog.String("app", p), slog.Any("error", err))
		default:
			a.err = ""
			s.judge(p, a, m)
			if a.latest != nil {
				found = append(found, p+" "+strconv.FormatInt(a.latest.VersionCode, 10))
			}
		}
		s.mu.Unlock()
	}
}

// judge sets what a newer build is to this server; mu is held.
func (s *Service) judge(p string, a *appState, m *AppManifest) {
	served := int64(0)
	if b, err := clientapps.Served(s.o.ClientsDir, s.takenDir(), p); err == nil {
		served = b.VersionCode
	}
	switch {
	case m.VersionCode <= served:
		// Never back: an older or equal build is not even shown.
		a.latest, a.state = nil, AppIdle
	case m.MinServer != "" && Newer(m.MinServer, s.o.Version):
		a.latest, a.state = m, AppNeedsServer
	default:
		a.latest = m
		if a.state != AppTaking {
			a.state = AppAvailable
		}
	}
}

var errNoApp = errors.New("updates: the source has no such app")

func (s *Service) fetchApp(ctx context.Context, url, platform string, keys []ed25519.PublicKey) (*AppManifest, error) {
	hc := s.client(false)
	nc := http.Header{"Cache-Control": {"no-cache"}}
	mu := AppManifestURL(url, platform)
	r, err := hc.Get(ctx, mu, nc)
	if err != nil {
		return nil, err
	}
	if r.Status == http.StatusNotFound {
		return nil, errNoApp
	}
	if r.Status != http.StatusOK {
		return nil, fmt.Errorf("app manifest: HTTP %d", r.Status)
	}
	g, err := hc.Get(ctx, mu+".sig", nc)
	if err != nil {
		return nil, err
	}
	if g.Status != http.StatusOK {
		return nil, fmt.Errorf("app signature: HTTP %d", g.Status)
	}
	m, err := VerifyApp(r.Body, g.Body, keys, platform)
	if err != nil {
		return nil, err
	}
	if m.Signer != s.appSigner(platform) {
		return nil, fmt.Errorf("%w: the manifest names another certificate than this app's", ErrAPKSignature)
	}
	if err := m.Fresh(s.o.Now()); err != nil {
		return nil, err
	}
	return &m, nil
}

// takeApps takes what is due: clicked, or seen with the automatic policy (at once: nothing stops,
// and each device still asks). op is held.
func (s *Service) takeApps(ctx context.Context) {
	s.mu.Lock()
	auto := s.settings.Enabled && s.settings.Policy == PolicyAuto
	var due []string
	for _, p := range clientapps.Platforms() {
		a := s.apps[p]
		if a != nil && a.latest != nil && a.state == AppAvailable && (a.wanted || auto) {
			// An automatic attempt that failed waits for the next check, or a click.
			if !a.wanted && a.err != "" {
				continue
			}
			a.state = AppTaking
			due = append(due, p)
		}
	}
	s.mu.Unlock()
	for _, p := range due {
		s.mu.Lock()
		m := s.apps[p].latest
		s.mu.Unlock()
		err := s.takeApp(ctx, p, m)
		s.mu.Lock()
		a := s.apps[p]
		a.wanted = false
		if err != nil {
			a.state, a.err = AppAvailable, err.Error()
			s.o.Log.WarnContext(ctx, "updates: app not taken", slog.String("app", p), slog.Int64("version_code", m.VersionCode), slog.Any("error", err))
		} else {
			a.latest, a.state, a.err = nil, AppIdle, ""
			s.o.Log.InfoContext(ctx, "updates: app taken", slog.String("app", p), slog.String("version", m.VersionName))
		}
		s.mu.Unlock()
	}
	if len(due) > 0 {
		s.cleanTaken()
	}
}

// takeApp downloads a build, checks it, and puts it in place.
func (s *Service) takeApp(ctx context.Context, p string, m *AppManifest) error {
	dir := s.takenDir()
	if err := os.MkdirAll(dir, 0o750); err != nil {
		return err
	}
	work, err := os.MkdirTemp(dir, ".take-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(work)
	apk := filepath.Join(work, clientapps.TakenAPK)
	if err := s.fetchAPK(ctx, m.APK, apk); err != nil {
		return err
	}
	signers, err := APKSigners(apk)
	if err != nil {
		return err
	}
	if want := s.appSigner(p); !slices.Contains(signers, want) || !slices.Contains(signers, m.Signer) {
		return fmt.Errorf("%w: signed by another certificate than this app's", ErrAPKSignature)
	}
	if err := clientapps.WriteMeta(filepath.Join(work, clientapps.TakenMeta), m.VersionCode, m.VersionName); err != nil {
		return err
	}
	// Looked at again: a release of the server may have brought as new a build meanwhile.
	if b, err := clientapps.Served(s.o.ClientsDir, dir, p); err == nil && b.VersionCode >= m.VersionCode {
		return nil
	}
	final := clientapps.TakenDir(dir, p, m.VersionCode)
	_ = os.RemoveAll(final)
	return os.Rename(work, final)
}

// fetchAPK downloads an app's file, as an artifact of a release: bounded in time and size, checked.
func (s *Service) fetchAPK(ctx context.Context, a Artifact, path string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Minute)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.URL, nil)
	if err != nil {
		return err
	}
	resp, err := s.client(true).Do(ctx, req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("download: HTTP %d", resp.StatusCode)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o640)
	if err != nil {
		return err
	}
	h := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, h), io.LimitReader(resp.Body, a.Size+1))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	if n != a.Size || !sumIs(h, a.SHA256) {
		return errors.New("download: the file is not what the manifest announces")
	}
	return nil
}

// cleanTaken removes the taken builds no longer served: older than another taken one, or than the
// package's. One still being downloaded by a device stays where the system keeps it open.
func (s *Service) cleanTaken() {
	dir := s.takenDir()
	for _, p := range clientapps.Platforms() {
		best, older, err := clientapps.Taken(dir, p)
		for _, o := range older {
			_ = os.RemoveAll(o)
		}
		if err != nil {
			continue
		}
		if c, err := clientapps.Carried(s.o.ClientsDir, p); err == nil && c.VersionCode >= best.VersionCode {
			_ = os.RemoveAll(filepath.Dir(best.APK))
		}
	}
	// Work folders left by a stop in the middle.
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			if strings.HasPrefix(e.Name(), ".take-") {
				_ = os.RemoveAll(filepath.Join(dir, e.Name()))
			}
		}
	}
}
