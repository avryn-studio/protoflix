package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A phone that signs in to a second server gets a handle of its own for it: the first server's handle
// would be refused to the second, which would then drop the phone's push for good (audit V1, 6.4).
func TestEachServerGetsItsOwnHandle(t *testing.T) {
	e := newEnv(t)
	first := e.register("token-of-a-phone-0101")
	second := e.register("token-of-a-phone-0101")
	if first == second {
		t.Fatal("the second registration got the first server's handle")
	}
	a, b := newInstall(t), newInstall(t)
	if code := e.send(a, first, payload, time.Now()); code != http.StatusNoContent {
		t.Fatalf("first server: %d", code)
	}
	if code := e.send(b, second, payload, time.Now()); code != http.StatusNoContent {
		t.Fatalf("second server: %d", code)
	}
}

// One token keeps a few handles, not one per registration forever.
func TestATokenKeepsAFewHandles(t *testing.T) {
	e := newEnv(t)
	var hs []string
	for i := 0; i < perToken+3; i++ {
		hs = append(hs, e.register("token-of-a-phone-0102"))
	}
	if n := e.r.store.Len(); n != perToken {
		t.Fatalf("%d handles kept for one token, want %d", n, perToken)
	}
	if code := e.send(newInstall(t), hs[0], payload, time.Now()); code != http.StatusGone {
		t.Fatalf("the oldest handle is still served: %d", code)
	}
}

// A handle no server ever wrote to is forgotten after half a year; one in use is kept.
func TestUnusedHandlesExpire(t *testing.T) {
	store, err := OpenStore(filepath.Join(t.TempDir(), "handles.json"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	idle, _ := store.Register("fcm", "token-of-a-phone-0103", now)
	used, _ := store.Register("fcm", "token-of-a-phone-0104", now)
	in := newInstall(t)
	if _, err := store.Bind(used, in.pub, nil, now.Add(170*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := store.Prune(now.Add(181 * 24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Bind(idle, in.pub, nil, now); err != ErrUnknown {
		t.Fatalf("a handle never written to was kept: %v", err)
	}
	if _, err := store.Bind(used, in.pub, nil, now); err != nil {
		t.Fatalf("a handle in use was dropped: %v", err)
	}
}

// Behind the proxy, every request comes from the loopback: the limit counts the address the proxy saw,
// not the proxy (audit V1, 6.4). Anyone else's X-Forwarded-For is ignored.
func TestTheLimitCountsTheCallerBehindTheProxy(t *testing.T) {
	cases := []struct{ remote, fwd, want string }{
		{"127.0.0.1:5000", "203.0.113.7", "203.0.113.7"},
		{"127.0.0.1:5000", "198.51.100.1, 203.0.113.7", "203.0.113.7"},
		{"[::1]:5000", "2001:db8:1:2:3:4:5:6", "2001:db8:1:2::/64"},
		{"203.0.113.9:5000", "198.51.100.1", "203.0.113.9"},
		{"127.0.0.1:5000", "", "127.0.0.1"},
	}
	for _, c := range cases {
		req := httptest.NewRequest(http.MethodPost, "/v1/handles", nil)
		req.RemoteAddr = c.remote
		if c.fwd != "" {
			req.Header.Set("X-Forwarded-For", c.fwd)
		}
		if got := clientIP(req); got != c.want {
			t.Errorf("%s via %q: %q, want %q", c.remote, c.fwd, got, c.want)
		}
	}
}

// Handles kept before this version, never written to, are not dropped for their age: they count from
// the relay's start (a server writes to a phone only when it has something to say).
func TestOldHandlesCountFromTheStart(t *testing.T) {
	path := filepath.Join(t.TempDir(), "handles.json")
	old := time.Now().Add(-60 * 24 * time.Hour).UTC().Format(time.RFC3339Nano)
	if err := os.WriteFile(path, []byte(`{"h1":{"platform":"fcm","token":"token-of-a-phone-0201","created":"`+old+`"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := store.Prune(time.Now().Add(24 * time.Hour)); err != nil {
		t.Fatal(err)
	}
	if store.Len() != 1 {
		t.Fatal("a handle kept before was dropped for its age")
	}
}

// Many registrations at once share the writing of the table, and each is in the file when it is answered
// (audit 2026-12).
func TestARushSharesTheWriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "handles.json")
	store, err := OpenStore(path)
	if err != nil {
		t.Fatal(err)
	}
	store.saving.Lock() // a slow disk: everybody comes meanwhile
	const n = 50
	done := make(chan error, n)
	for i := range n {
		go func() {
			_, err := store.Register("fcm", fmt.Sprintf("token-of-a-phone-%04d", i), time.Now())
			done <- err
		}()
	}
	for store.Len() < n { // neither the readers nor the other writers wait for the disk
		time.Sleep(time.Millisecond)
	}
	store.saving.Unlock()
	for range n {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	if store.writes != 1 {
		t.Errorf("the table was written %d times", store.writes)
	}
	again, err := OpenStore(path)
	if err != nil || again.Len() != n {
		t.Fatalf("%v, %d handles in the file", err, again.Len())
	}
}

// Whoever fills the memory against replays with handles of their own does not silence the phones already
// there, and what is refused is not remembered (audit 2026-12).
func TestTheReplayMemoryIsNotForNewcomersAlone(t *testing.T) {
	e := newEnv(t)
	e.r.maxSeen = 4
	old := e.register("token-of-a-phone-0301")
	e.r.store.handles[old].Created = time.Now().Add(-48 * time.Hour)
	fresh := e.register("token-of-a-phone-0302")
	mine, theirs := newInstall(t), newInstall(t)
	at := func(i int) time.Time { return time.Now().Add(-time.Duration(i) * time.Second) }
	for i := range 2 {
		if code := e.send(theirs, fresh, payload, at(i)); code != http.StatusNoContent {
			t.Fatalf("send %d: %d", i, code)
		}
	}
	if code := e.send(theirs, fresh, payload, at(3)); code != http.StatusUnauthorized {
		t.Fatalf("a newcomer takes more than its share: %d", code)
	}
	if code := e.send(theirs, old+"x", payload, at(4)); code != http.StatusGone || len(e.r.seen) != 2 {
		t.Fatalf("%d, and %d signatures remembered", code, len(e.r.seen))
	}
	if code := e.send(mine, old, payload, at(5)); code != http.StatusNoContent {
		t.Fatalf("a phone already there is refused: %d", code)
	}
	if code := e.send(mine, old, payload, at(5)); code != http.StatusUnauthorized {
		t.Fatalf("a replay goes through: %d", code)
	}
}
