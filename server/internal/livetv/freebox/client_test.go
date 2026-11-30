package freebox

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fakeBox is a minimal Freebox OS for tests. Its tokens are made up.
type fakeBox struct {
	t        *testing.T
	mu       sync.Mutex
	status   string // authorization status returned to polls
	appToken string
	sessions int    // sessions opened
	expire   bool   // next authed call answers auth_required
	playlist string // multiposte body
	redirect bool   // /api_version redirects elsewhere
	srv      *httptest.Server
}

func newFakeBox(t *testing.T) *fakeBox {
	f := &fakeBox{t: t, status: StatusPending, appToken: "fake-app-token"}
	f.srv = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeBox) client(t *testing.T) *Client {
	c, err := New(Options{Host: strings.TrimPrefix(f.srv.URL, "http://"), AppID: "fr.protoflix.test"})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func ok(w http.ResponseWriter, result any) {
	_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": result})
}

func fail(w http.ResponseWriter, status int, code string) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{"success": false, "error_code": code, "msg": "erreur"})
}

const challenge = "fake-challenge"

func (f *fakeBox) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	authed := func() bool {
		if r.Header.Get("X-Fbx-App-Auth") != "session-1" && r.Header.Get("X-Fbx-App-Auth") != "session-2" {
			fail(w, http.StatusForbidden, "auth_required")
			return false
		}
		if f.expire {
			f.expire = false
			fail(w, http.StatusForbidden, "auth_required")
			return false
		}
		return true
	}
	switch r.URL.Path {
	case "/api_version":
		if f.redirect {
			http.Redirect(w, r, "http://example.com/", http.StatusFound)
			return
		}
		_ = json.NewEncoder(w).Encode(Info{UID: "abc", DeviceName: "Freebox Server", APIVersion: "8.0", APIBaseURL: "/api/", DeviceType: "FreeboxServer7,1"})
	case "/api/v8/login/authorize/":
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		if in["app_id"] == "" || in["app_name"] == "" {
			fail(w, http.StatusBadRequest, "invalid_request")
			return
		}
		ok(w, map[string]any{"app_token": f.appToken, "track_id": 42})
	case "/api/v8/login/authorize/42":
		ok(w, map[string]any{"status": f.status, "challenge": challenge})
	case "/api/v8/login/":
		ok(w, map[string]any{"logged_in": false, "challenge": challenge})
	case "/api/v8/login/session/":
		var in map[string]string
		_ = json.NewDecoder(r.Body).Decode(&in)
		if f.status != StatusGranted || in["password"] != Password(f.appToken, challenge) {
			fail(w, http.StatusForbidden, "invalid_token")
			return
		}
		f.sessions++
		ok(w, map[string]any{"session_token": "session-" + string(rune('0'+f.sessions)), "permissions": map[string]bool{"pvr": true, "explorer": true}})
	case "/api/v8/login/logout/":
		ok(w, nil)
	case "/api/v8/pvr/finished/":
		if !authed() {
			return
		}
		_, _ = io.WriteString(w, `{"success":true,"result":[{"id":7,"name":"Journal","channel_name":"France 2","byte_size":1024,"start":1700000000,"end":1700001800,"path":"L0Rpc3F1ZQ==","unknown":1},{"id":"8","name":"Film"}]}`)
	case "/api/v8/dl/L0Rpc3F1ZQ==":
		if !authed() {
			return
		}
		if r.Header.Get("Range") != "" {
			w.WriteHeader(http.StatusPartialContent)
		}
		_, _ = io.WriteString(w, "video")
	case "/freeboxtv/playlist.m3u":
		_, _ = io.WriteString(w, f.playlist)
	default:
		http.NotFound(w, r)
	}
}

func TestPairingAndSession(t *testing.T) {
	box := newFakeBox(t)
	c := box.client(t)
	ctx := context.Background()

	info, err := c.Discover(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if info.Model() != "Freebox Server 7" {
		t.Fatalf("model = %q", info.Model())
	}

	token, track, err := c.RequestAuthorization(ctx, AppInfo{AppName: "ProtoFlix", AppVersion: "1", DeviceName: "Serveur"})
	if err != nil || token != "fake-app-token" || track != 42 {
		t.Fatalf("authorize = %q %d %v", token, track, err)
	}
	st, err := c.AuthorizationStatus(ctx, track)
	if err != nil || st != StatusPending {
		t.Fatalf("status = %q %v", st, err)
	}

	// Not granted yet: the session is refused.
	c.SetAppToken(token)
	if _, err := c.OpenSession(ctx); !IsAPIError(err, "invalid_token") {
		t.Fatalf("session before grant: %v", err)
	}

	box.mu.Lock()
	box.status = StatusGranted
	box.mu.Unlock()
	perms, err := c.OpenSession(ctx)
	if err != nil || !perms["pvr"] {
		t.Fatalf("session = %v %v", perms, err)
	}
}

func TestRecordingsReloginOnce(t *testing.T) {
	box := newFakeBox(t)
	box.status = StatusGranted
	c := box.client(t)
	ctx := context.Background()
	if _, err := c.Discover(ctx); err != nil {
		t.Fatal(err)
	}
	c.SetAppToken(box.appToken)

	recs, err := c.FinishedRecordings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(recs) != 2 || recs[0].ID != "7" || recs[1].ID != "8" || recs[0].ChannelName != "France 2" {
		t.Fatalf("recordings = %+v", recs)
	}

	// Session expired on the box: one transparent re-login.
	box.mu.Lock()
	box.expire = true
	box.mu.Unlock()
	if _, err := c.FinishedRecordings(ctx); err != nil {
		t.Fatalf("after expiry: %v", err)
	}
	if box.sessions != 2 {
		t.Fatalf("sessions = %d, want 2", box.sessions)
	}

	resp, err := c.Download(ctx, recs[0].Path, "bytes=0-")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusPartialContent || string(body) != "video" {
		t.Fatalf("download = %d %q", resp.StatusCode, body)
	}
}

func TestNotPaired(t *testing.T) {
	box := newFakeBox(t)
	c := box.client(t)
	if _, err := c.FinishedRecordings(context.Background()); !errors.Is(err, ErrNotPaired) {
		t.Fatalf("err = %v", err)
	}
}

func TestRedirectRefused(t *testing.T) {
	box := newFakeBox(t)
	box.redirect = true
	if _, err := box.client(t).Discover(context.Background()); !errors.Is(err, ErrRedirect) {
		t.Fatalf("err = %v, want ErrRedirect", err)
	}
}

func TestUnreachable(t *testing.T) {
	box := newFakeBox(t)
	c := box.client(t)
	box.srv.Close()
	_, err := c.Discover(context.Background())
	var ue *UnreachableError
	if !errors.As(err, &ue) {
		t.Fatalf("err = %v, want UnreachableError", err)
	}
}

func TestHostAllowList(t *testing.T) {
	for host, want := range map[string]bool{
		"mafreebox.freebox.fr":          true,
		"192.168.1.254":                 true,
		"10.0.0.1:80":                   true,
		"[fd0f::1]:8080":                true,
		"example.com":                   false,
		"8.8.8.8":                       false,
		"mafreebox.freebox.fr.evil.com": false,
	} {
		_, err := New(Options{Host: host, AppID: "x"})
		if got := err == nil; got != want {
			t.Errorf("%s: allowed = %v, want %v (%v)", host, got, want, err)
		}
	}
}

func TestPasswordIsHMACSHA1Hex(t *testing.T) {
	// RFC 2202 test case 2.
	if got := Password("Jefe", "what do ya want for nothing?"); got != "effcdf6ae5eb2fa2d27416d5f184df9c259a7c79" {
		t.Fatalf("password = %s", got)
	}
}

func TestAPIPrefix(t *testing.T) {
	if p, err := apiPrefix(Info{APIBaseURL: "/api/", APIVersion: "11.1"}); err != nil || p != "/api/v11/" {
		t.Fatalf("prefix = %q %v", p, err)
	}
	for _, bad := range []Info{{APIBaseURL: "http://x/", APIVersion: "8.0"}, {APIBaseURL: "/api/", APIVersion: "3.0"}, {APIBaseURL: "/../", APIVersion: "8.0"}} {
		if _, err := apiPrefix(bad); err == nil {
			t.Errorf("accepted %+v", bad)
		}
	}
}
