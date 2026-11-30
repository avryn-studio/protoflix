package main

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"modernc.org/quickjs"

	"protoflix/server/internal/downloads/ytmusicwire"
)

func TestAllowedURL(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://music.youtube.com/youtubei/v1/browse":                true,
		"https://rr3---sn-25ge7nsk.googlevideo.com/videoplayback?x=1": true,
		"https://i.ytimg.com/vi/abc/hqdefault.jpg":                    true,
		"https://lh3.googleusercontent.com/x=w544":                    true,
		"https://oauth2.googleapis.com/token":                         true,
		"https://www.google.com/device":                               true,
		"http://music.youtube.com/":                                   false, // not https
		"https://evil.example/":                                       false,
		"https://youtube.com.evil.example/":                           false,
		"https://notyoutube.com/":                                     false,
		"https://127.0.0.1/":                                          false,
		"https://music.youtube.com:8097/":                             false,
		"https://user@music.youtube.com/":                             false,
		"file:///etc/passwd":                                          false,
	} {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := allowedURL(u); got != want {
			t.Errorf("allowedURL(%s) = %v, want %v", raw, got, want)
		}
	}
}

func TestRefusedAddress(t *testing.T) {
	for s, want := range map[string]bool{
		"127.0.0.1": true, "10.0.0.8": true, "192.168.1.134": true, "169.254.169.254": true, "100.64.1.1": true,
		"::1": true, "fe80::1": true, "fd00::1": true, "::ffff:192.168.1.1": true, "64:ff9b::c0a8:0101": true,
		"2002:c0a8:0101::1": true, "0.0.0.0": true,
		"142.250.75.238": false, "2a00:1450:4007:80c::200e": false,
	} {
		if got := refusedAddress(netip.MustParseAddr(s)); got != want {
			t.Errorf("refusedAddress(%s) = %v, want %v", s, got, want)
		}
	}
	if refuseLocal("tcp", "127.0.0.1:8097", nil) == nil || refuseLocal("tcp", "[::1]:443", nil) == nil {
		t.Error("a local address passed the dial check")
	}
	if err := refuseLocal("tcp", "142.250.75.238:443", nil); err != nil {
		t.Errorf("a public address was refused: %v", err)
	}
}

// The client never reaches a local server, whatever leads it there.
func TestClientRefusesLocal(t *testing.T) {
	hit := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { hit = true }))
	defer srv.Close()
	c := newClient(t.TempDir())
	if _, err := c.get(context.Background(), srv.URL, webUA); err == nil {
		t.Error("an http address on this machine was fetched")
	}
	// Past the name check, the dial check still holds.
	req, _ := http.NewRequest("GET", srv.URL, nil)
	if _, err := c.http.Do(req); err == nil {
		t.Error("the transport reached this machine")
	}
	if hit {
		t.Error("the local server was called")
	}
	// A redirect out of YouTube is not followed.
	out, _ := url.Parse("https://evil.example/")
	if checkRedirect(&http.Request{URL: out}, nil) == nil {
		t.Error("a redirect off YouTube was allowed")
	}
}

func TestQuietDropsQuery(t *testing.T) {
	err := quiet(&url.Error{Op: "Get", URL: "https://rr1.googlevideo.com/videoplayback?ip=203.0.113.9&sig=AB", Err: errors.New("boom")})
	if strings.Contains(err.Error(), "ip=") || strings.Contains(err.Error(), "sig") {
		t.Errorf("the query stayed: %v", err)
	}
}

// fakeKeeper seals by reversing and tagging: enough to see nothing is clear.
type fakeKeeper struct{ fail bool }

func (k fakeKeeper) seal(_ context.Context, b []byte) ([]byte, error) {
	if k.fail {
		return nil, errors.New("no sealer")
	}
	out := append([]byte("SEALED:"), b...)
	for i := len("SEALED:"); i < len(out); i++ {
		out[i] ^= 0x5a
	}
	return out, nil
}

func (k fakeKeeper) open(_ context.Context, b []byte) ([]byte, error) {
	if !bytes.HasPrefix(b, []byte("SEALED:")) {
		return nil, errors.New("not sealed")
	}
	out := append([]byte(nil), b[len("SEALED:"):]...)
	for i := range out {
		out[i] ^= 0x5a
	}
	return out, nil
}

func TestSignInSealed(t *testing.T) {
	dir := t.TempDir()
	a := &accounts{dir: dir}
	s := &signIn{Access: "ya29.secret-access", Type: "Bearer", Refresh: "1//secret-refresh", Expires: time.Now().Add(time.Hour)}
	if a.save(s) == nil {
		t.Fatal("saved before the server answered")
	}
	a.useKeeper(fakeKeeper{})
	if err := a.save(s); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, sealedFile))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("secret")) {
		t.Fatal("the tokens are on disk in clear")
	}
	if got := a.load(); got == nil || got.Refresh != s.Refresh {
		t.Fatalf("load = %+v", got)
	}
	if !a.saved() {
		t.Error("saved() is false")
	}
	if err := a.forget(); err != nil || a.saved() {
		t.Error("forget left the sign-in")
	}
	// A server that cannot seal: nothing is written.
	b := &accounts{dir: t.TempDir()}
	b.useKeeper(fakeKeeper{fail: true})
	if b.save(s) == nil || b.saved() {
		t.Error("saved without sealing")
	}
}

// A clear sign-in of an older version is sealed at the first start.
func TestClearSignInSealedAtStart(t *testing.T) {
	dir := t.TempDir()
	clear := filepath.Join(dir, accountFile)
	if err := os.WriteFile(clear, []byte(`{"access_token":"a","token_type":"Bearer","refresh_token":"1//old"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	a := &accounts{dir: dir}
	if a.load() != nil {
		t.Error("read before the server answered")
	}
	a.useKeeper(fakeKeeper{})
	if got := a.load(); got == nil || got.Refresh != "1//old" {
		t.Fatalf("load = %+v", got)
	}
	if _, err := os.Stat(clear); !os.IsNotExist(err) {
		t.Error("the clear copy stayed")
	}
	if got := a.load(); got == nil || got.Refresh != "1//old" {
		t.Fatalf("sealed load = %+v", got)
	}
}

// Two accounts of the server never share a home; an administrator's first
// visit gets the YouTube account's own, drawn from nothing played here.
func TestHomeKeyedByAccount(t *testing.T) {
	cache := &homeCache{entries: map[string]*homeEntry{}}
	mine := ytmusicwire.Home{Shelves: []ytmusicwire.Shelf{{ID: "why", Why: "Parce que vous écoutez Nekfeu"}}}
	a := ytmusicwire.HomeRequest{Guest: true, Viewer: "aaa", Artists: []string{"Nekfeu"}}
	cache.keep(homeKey(a, "guest"), &homeEntry{at: time.Now(), artists: "Nekfeu", value: mine})
	b := ytmusicwire.HomeRequest{Guest: true, Viewer: "bbb"}
	if homeKey(a, "guest") == homeKey(b, "guest") {
		t.Fatal("two accounts share a key")
	}
	// An older server names nobody: the key follows what it is drawn from.
	o1 := ytmusicwire.HomeRequest{Guest: true, Artists: []string{"Nekfeu"}}
	o2 := ytmusicwire.HomeRequest{Guest: true, Artists: []string{"Orelsan"}}
	if homeKey(o1, "guest") == homeKey(o2, "guest") {
		t.Fatal("homes drawn from other artists share a key")
	}
	if !strings.HasPrefix(homeKey(o1, "guest"), "guest") {
		t.Error("kind missing from the key")
	}
}

func TestHomeCacheBounded(t *testing.T) {
	cache := &homeCache{entries: map[string]*homeEntry{}}
	cache.entries[homeSeed] = &homeEntry{at: time.Now().Add(-time.Hour)}
	for i := range homeKept + 10 {
		cache.keep(string(rune('A'+i)), &homeEntry{at: time.Now().Add(time.Duration(i) * time.Second)})
	}
	if len(cache.entries) > homeKept {
		t.Errorf("%d homes kept", len(cache.entries))
	}
	if cache.entries[homeSeed] == nil {
		t.Error("the seed went")
	}
}

// A script that never ends is stopped by the solver's bounds.
func TestQuickJSBounded(t *testing.T) {
	vm, err := quickjs.NewVM()
	if err != nil {
		t.Fatal(err)
	}
	defer vm.Close()
	vm.SetMemoryLimit(solveMemory)
	_ = vm.SetEvalTimeout(300 * time.Millisecond)
	start := time.Now()
	if _, err := vm.Eval("for(;;){}", quickjs.EvalGlobal); err == nil {
		t.Fatal("the loop ended without error")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Fatalf("stopped after %v", d)
	}
	vm2, _ := quickjs.NewVM()
	defer vm2.Close()
	vm2.SetMemoryLimit(32 << 20)
	if _, err := vm2.Eval("let a=[]; for(;;){a.push('x'.repeat(1<<20))}", quickjs.EvalGlobal); err == nil {
		t.Fatal("memory without end")
	}
}
