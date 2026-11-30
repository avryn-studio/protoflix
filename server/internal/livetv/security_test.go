package livetv

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// A document under an image's name must not reach a browser from the server's
// own address, whatever the remote host announces.
func TestLogosAreJudgedByTheirBytes(t *testing.T) {
	for _, tc := range []struct{ name, ctype, body string }{
		{"mixed case svg", "image/SVG+xml", "<svg xmlns='http://www.w3.org/2000/svg'><script>alert(1)</script></svg>"},
		{"made-up xml type", "image/x+xml", "<?xml version='1.0'?><a/>"},
		{"html called png", "image/png", "<!doctype html><script>alert(1)</script>"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newEnv(t)
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/list.m3u" {
					_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:-1 tvg-logo=\"http://" + r.Host + "/logo\",Une\nhttp://" + r.Host + "/s.m3u8\n"))
					return
				}
				w.Header().Set("Content-Type", tc.ctype)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			ctx := context.Background()
			name, url := "L", srv.URL+"/list.m3u"
			allow := true
			if _, err := e.svc.AddPlaylist(ctx, admin, PlaylistInput{Name: &name, URL: &url, AllowLocal: &allow}); err != nil {
				t.Fatal(err)
			}
			chs, err := e.svc.Channels(ctx, viewer)
			if err != nil || len(chs) == 0 {
				t.Fatalf("channels: %v, %v", chs, err)
			}
			if _, ct, err := e.svc.ChannelLogo(ctx, viewer, chs[0].ID); !errors.Is(err, ErrNotFound) {
				t.Fatalf("served as %q: %v", ct, err)
			}
		})
	}
}

func TestPublicOnlyRefusesWhatTheOutboundClientRefuses(t *testing.T) {
	for _, a := range []string{"64:ff9b::a00:1", "2002:c0a8:101::", "2001::1", "198.18.0.1", "240.0.0.1", "fec0::1", "168.63.129.16", "0.1.2.3", "::ffff:192.168.1.1"} {
		if publicOnly(net.ParseIP(a)) {
			t.Errorf("%s counts as public", a)
		}
	}
	if !publicOnly(net.ParseIP("93.184.216.34")) {
		t.Error("a public address is refused")
	}
}

// An address in a playlist cannot make the server fetch a guide on the home
// network unless the administrator allowed it for that list.
func TestAGuideCannotReachTheLocalNetwork(t *testing.T) {
	e := newEnv(t)
	e.svc.cfg.GuideClient = nil
	var mu sync.Mutex
	hit := false
	inner := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		mu.Lock()
		hit = true
		mu.Unlock()
	}))
	defer inner.Close()
	err := e.svc.refreshGuideFor(context.Background(), Source{ID: id.New(), Kind: KindM3U, XMLTVURL: inner.URL + "/guide.xml"})
	mu.Lock()
	defer mu.Unlock()
	if err == nil || hit {
		t.Fatalf("guide fetched on the local network: err=%v, reached=%v", err, hit)
	}
}

func TestStreamsHaveACeilingAcrossSources(t *testing.T) {
	r := &fakeRunner{}
	h := newHub(t, r, 2)
	ctx := context.Background()
	for i := 0; i < maxLiveStreams; i++ {
		// A source without a limit of its own.
		if err := h.OpenIn(ctx, "c"+string(rune('a'+i))+"-hd", "http://x/", "src:a", 0); err != nil {
			t.Fatal(err)
		}
	}
	if err := h.OpenIn(ctx, "over-hd", "http://x/", "src:b", 0); !errors.Is(err, ErrTunerBusy) {
		t.Fatalf("stream beyond the ceiling: %v", err)
	}
	if h.Active() != maxLiveStreams {
		t.Fatalf("%d streams running", h.Active())
	}
}

func TestAnAccountCannotStartStreamsWithoutEnd(t *testing.T) {
	e := newEnv(t)
	p := identity.Principal{AccountID: id.New()}
	for i := 0; i < maxOpensPerMinute; i++ {
		if !e.svc.mayOpenStream(p) {
			t.Fatalf("refused after %d", i)
		}
	}
	if e.svc.mayOpenStream(p) {
		t.Fatal("no limit on starting streams")
	}
	if !e.svc.mayOpenStream(identity.Principal{AccountID: id.New()}) {
		t.Fatal("another account is concerned")
	}
	_ = time.Minute
}

func TestStreamPasswordsStayOutOfTheLogs(t *testing.T) {
	got := safeError(errors.New("ffmpeg: http://host/user/secret/1.ts: 404, then rtsp://a:b@c/d failed"))
	if strings.Contains(got, "secret") || strings.Contains(got, "a:b") {
		t.Fatalf("address kept: %s", got)
	}
}

// Channels have no age ratings: without the right, nothing of the TV opens.
func TestLiveTVNeedsItsRight(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	kid := viewer
	kid.Policy.LiveTVAllowed = false
	if _, err := e.svc.Channels(ctx, kid); !errors.Is(err, ErrForbidden) {
		t.Fatalf("channels: %v", err)
	}
	if _, err := e.svc.Watch(ctx, kid, "chn_x"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("watch: %v", err)
	}
	if _, err := e.svc.Guide(ctx, kid, time.Now(), time.Now().Add(time.Hour)); !errors.Is(err, ErrForbidden) {
		t.Fatalf("guide: %v", err)
	}
	if _, err := e.svc.Recordings(ctx, kid); !errors.Is(err, ErrForbidden) {
		t.Fatalf("recordings: %v", err)
	}
}
