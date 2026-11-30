package livetv

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/modules"
)

// addPlaylist serves a one-channel list on the local network and adds it.
func addPlaylist(t *testing.T, e *env) PlaylistView {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "#EXTM3U\n#EXTINF:-1,France 24\nhttp://example.org/f24.m3u8\n")
	}))
	t.Cleanup(srv.Close)
	name, url, yes := "Gratuites", srv.URL+"/list.m3u", true
	pl, err := e.svc.AddPlaylist(context.Background(), admin, PlaylistInput{Name: &name, URL: &url, AllowLocal: &yes})
	if err != nil {
		t.Fatal(err)
	}
	return pl
}

func channelSources(t *testing.T, e *env) map[string]int {
	t.Helper()
	chs, err := e.svc.Channels(context.Background(), viewer)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]int{}
	for _, c := range chs {
		out[c.Source]++
	}
	return out
}

// A module switched off never hides a refusal: rights answer first.
func TestRightsComeBeforeTheModuleState(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.svc.setFreebox(false)
	e.svc.setIPTV(false)

	child := viewer
	child.Policy.LiveTVAllowed = false
	remote := viewer
	remote.Network, remote.Policy.RemoteAccess = identity.NetworkRemote, false
	quick := admin
	quick.QuickUnlocked = true

	if _, err := e.svc.Channels(ctx, child); !errors.Is(err, ErrForbidden) {
		t.Errorf("account without live TV: %v", err)
	}
	if _, err := e.svc.Channels(ctx, remote); !errors.Is(err, ErrRemoteDenied) {
		t.Errorf("remote account: %v", err)
	}
	if _, err := e.svc.FreeboxStatus(ctx, viewer); !errors.Is(err, ErrForbidden) {
		t.Errorf("non-admin on the box: %v", err)
	}
	if _, err := e.svc.FreeboxStatus(ctx, quick); !errors.Is(err, ErrForbidden) {
		t.Errorf("quick-code session on the box: %v", err)
	}
	if _, err := e.svc.Playlists(ctx, quick); !errors.Is(err, ErrForbidden) {
		t.Errorf("quick-code session on the playlists: %v", err)
	}

	for name, err := range map[string]error{
		"channels":  second(e.svc.Channels(ctx, viewer)),
		"guide":     second(e.svc.Guide(ctx, viewer, time.Now(), time.Now().Add(time.Hour))),
		"status":    second(e.svc.FreeboxStatus(ctx, admin)),
		"pairing":   second(e.svc.StartPairing(ctx, admin)),
		"playlists": second(e.svc.Playlists(ctx, admin)),
		"recording": second(e.svc.Recordings(ctx, viewer)),
	} {
		if !errors.Is(err, ErrModuleDisabled) {
			t.Errorf("%s with the modules off: %v", name, err)
		}
	}
}

func second[T any](_ T, err error) error { return err }

func TestModulesSwitchTheirOwnSourceOnly(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	e.pair(t)
	addPlaylist(t, e)
	both := channelSources(t, e)
	if both[KindFreebox] == 0 || both[KindM3U] == 0 {
		t.Fatalf("expected both sources: %v", both)
	}

	e.svc.setFreebox(false)
	got := channelSources(t, e)
	if got[KindFreebox] != 0 || got[KindM3U] == 0 {
		t.Fatalf("Freebox off: %v", got)
	}
	if recs, err := e.svc.Recordings(ctx, viewer); err != nil || len(recs) != 0 {
		t.Fatalf("recordings without the box: %v %v", recs, err)
	}
	if _, err := e.svc.OpenRecording(ctx, viewer, "x", ""); !errors.Is(err, ErrModuleDisabled) {
		t.Fatalf("opening a recording without the box: %v", err)
	}

	e.svc.setFreebox(true)
	e.svc.setIPTV(false)
	got = channelSources(t, e)
	if got[KindFreebox] == 0 || got[KindM3U] != 0 {
		t.Fatalf("playlists off: %v", got)
	}
}

// Off, the module's data stay: switching it on again brings everything back.
func TestSwitchingOffKeepsTheData(t *testing.T) {
	e := newEnv(t)
	e.pair(t)
	before := channelSources(t, e)[KindFreebox]
	e.svc.setFreebox(false)
	if _, ok, err := e.store.Freebox(context.Background()); err != nil || !ok {
		t.Fatalf("source gone: %v %v", ok, err)
	}
	e.svc.setFreebox(true)
	if got := channelSources(t, e)[KindFreebox]; got != before {
		t.Fatalf("channels %d, want %d", got, before)
	}
}

func TestSwitchingOffEndsOnlyThatSourcesStreams(t *testing.T) {
	r := &fakeRunner{}
	h := newHub(t, r, 2)
	ctx := context.Background()
	if err := h.Open(ctx, "box-hd", "rtsp://mafreebox.freebox.fr/x"); err != nil {
		t.Fatal(err)
	}
	if err := h.OpenIn(ctx, "list-auto", "https://example.org/a.m3u8", hubGroupPlaylist+"1", 0); err != nil {
		t.Fatal(err)
	}
	svc := New(Config{Store: NewMemStore(), Hub: h})
	svc.setFreebox(true)
	svc.setIPTV(true)

	svc.setFreebox(false)
	if h.Active() != 1 {
		t.Fatalf("after the box: %d streams", h.Active())
	}
	if _, err := h.File("box-hd", PlaylistName); err == nil {
		t.Fatal("the box's stream still serves")
	}
	svc.setIPTV(false)
	if h.Active() != 0 {
		t.Fatalf("after the playlists: %d streams", h.Active())
	}
}

// Off, the jobs ask nobody anything.
func TestJobsLeaveASwitchedOffSourceAlone(t *testing.T) {
	e := newEnv(t)
	e.pair(t)
	before := e.box.calls()
	e.svc.setFreebox(false)
	e.svc.setIPTV(false)
	for _, spec := range e.svc.JobHandlers() {
		if _, err := spec.Handler(context.Background(), jobs.Lease{}, func(float64) {}); err != nil {
			t.Fatalf("%s: %v", spec.Type, err)
		}
	}
	if got := e.box.calls(); got != before {
		t.Fatalf("the box was asked %d times while off", got-before)
	}
}

func TestModuleStateFollowsItsSources(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	notified := 0
	e.svc.SetSourcesChanged(func(context.Context) { notified++ })
	fb, tv := &FreeboxModule{S: e.svc}, &IPTVModule{S: e.svc}
	var setup modules.SetupNeeded
	if err := fb.Check(ctx); !errors.As(err, &setup) {
		t.Errorf("no box: %v", err)
	}
	if err := tv.Check(ctx); !errors.As(err, &setup) {
		t.Errorf("no list: %v", err)
	}
	e.pair(t)
	addPlaylist(t, e)
	if err := fb.Check(ctx); err != nil {
		t.Errorf("paired: %v", err)
	}
	if err := tv.Check(ctx); err != nil {
		t.Errorf("list added: %v", err)
	}
	if notified != 2 {
		t.Errorf("notified %d times", notified)
	}
}

func TestPurgeErasesOnlyItsSource(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	dir := t.TempDir()
	e.svc.cfg.ProgrammeImageDir = dir
	image := filepath.Join(dir, "cached.png")
	if err := os.WriteFile(image, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	e.pair(t)
	addPlaylist(t, e)

	if err := (&FreeboxModule{S: e.svc}).Purge(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := e.store.Freebox(ctx); ok {
		t.Error("the box's source is still there")
	}
	if got := channelSources(t, e); got[KindFreebox] != 0 || got[KindM3U] == 0 {
		t.Errorf("after the box: %v", got)
	}
	if _, err := os.Stat(image); !os.IsNotExist(err) {
		t.Errorf("image cache kept: %v", err)
	}

	if err := (&IPTVModule{S: e.svc}).Purge(ctx); err != nil {
		t.Fatal(err)
	}
	if all, _ := e.store.Sources(ctx); len(all) != 0 {
		t.Errorf("sources left: %d", len(all))
	}
}
