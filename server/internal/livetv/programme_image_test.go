package livetv

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

func TestProgrammeImageRelayed(t *testing.T) {
	e := newEnv(t)
	ctx := context.Background()
	var pic bytes.Buffer
	if err := png.Encode(&pic, image.NewNRGBA(image.Rect(0, 0, 4, 4))); err != nil {
		t.Fatal(err)
	}
	var hits, missing atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/list.m3u":
			_, _ = io.WriteString(w, "#EXTM3U\n#EXTINF:-1,France 24\nhttp://"+r.Host+"/f24.m3u8\n")
		case "/show.png":
			hits.Add(1)
			_, _ = w.Write(pic.Bytes())
		case "/liar.png": // says image, is a page
			w.Header().Set("Content-Type", "image/png")
			_, _ = io.WriteString(w, "<html><script>alert(1)</script></html>")
		case "/vector.svg":
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = io.WriteString(w, `<svg xmlns="http://www.w3.org/2000/svg"/>`)
		case "/big.png":
			_, _ = w.Write(pic.Bytes())
			_, _ = w.Write(make([]byte, maxProgrammeImageBytes))
		default:
			missing.Add(1)
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	e.svc.cfg.ProgrammeImageDir = dir
	var now atomic.Int64
	now.Store(time.Now().UnixMilli())
	e.svc.cfg.Now = func() time.Time { return time.UnixMilli(now.Load()) }

	name, url, yes := "Liste", srv.URL+"/list.m3u", true
	pl, err := e.svc.AddPlaylist(ctx, admin, PlaylistInput{Name: &name, URL: &url, AllowLocal: &yes})
	if err != nil {
		t.Fatal(err)
	}
	chs, err := e.svc.Channels(ctx, viewer)
	if err != nil || len(chs) != 1 {
		t.Fatalf("channels: %+v, %v", chs, err)
	}
	cid, err := id.Decode(id.Channel, chs[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	sid, err := id.Decode(id.TVSource, pl.ID)
	if err != nil {
		t.Fatal(err)
	}
	start := time.UnixMilli(now.Load()).UTC()
	prog := func(icon string) Programme {
		return Programme{ID: id.New(), ChannelID: cid, Start: start, End: start.Add(time.Hour), Title: "Émission", Icon: icon}
	}
	show, again, liar, vector, big, gone, none, private :=
		prog(srv.URL+"/show.png"), prog(srv.URL+"/show.png"), prog(srv.URL+"/liar.png"), prog(srv.URL+"/vector.svg"),
		prog(srv.URL+"/big.png"), prog(srv.URL+"/gone.png"), prog(""), prog("file:///etc/passwd")
	all := []Programme{show, again, liar, vector, big, gone, none, private}
	if err := e.store.ReplaceGuide(ctx, sid, all); err != nil {
		t.Fatal(err)
	}
	get := func(p Programme) ([]byte, string, error) {
		return e.svc.ProgrammeImage(ctx, viewer, id.Encode(id.Programme, p.ID))
	}

	// The guide points at the server, the upstream address is not what to load.
	guide, err := e.svc.Guide(ctx, viewer, start, start.Add(time.Hour))
	if err != nil || len(guide) != len(all) {
		t.Fatalf("guide: %d, %v", len(guide), err)
	}
	withImage := 0
	for _, v := range guide {
		if v.Image != "" {
			withImage++
			if v.Image != "/api/v1/tv/programmes/"+v.ID+"/image" {
				t.Fatalf("image: %q", v.Image)
			}
		}
	}
	if withImage != 6 { // neither the empty one nor the file address
		t.Fatalf("%d with an image", withImage)
	}

	b, ct, err := get(show)
	if err != nil || ct != "image/png" || !bytes.Equal(b, pic.Bytes()) {
		t.Fatalf("relayed: %q, %v", ct, err)
	}
	// Once per address, for every programme using it.
	if _, _, err := get(again); err != nil || hits.Load() != 1 {
		t.Fatalf("cache: %v, %d fetches", err, hits.Load())
	}
	for label, p := range map[string]Programme{"liar": liar, "svg": vector, "big": big, "gone": gone, "none": none, "file": private} {
		if _, _, err := get(p); !errors.Is(err, ErrNotFound) {
			t.Fatalf("%s: %v", label, err)
		}
	}
	// A refused image is not asked again at each scroll.
	if _, _, err := get(gone); !errors.Is(err, ErrNotFound) || missing.Load() != 1 {
		t.Fatalf("asked again: %v, %d", err, missing.Load())
	}
	if _, _, err := e.svc.ProgrammeImage(ctx, viewer, "not-an-id"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("bad id: %v", err)
	}
	if _, _, err := e.svc.ProgrammeImage(ctx, viewer, id.Encode(id.Programme, id.New())); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown: %v", err)
	}

	// Past a day it is fetched anew, and an old neighbour is cleared.
	now.Add((25 * time.Hour).Milliseconds())
	entries, _ := os.ReadDir(dir)
	for _, f := range entries {
		old := time.UnixMilli(now.Load()).Add(-25 * time.Hour)
		if err := os.Chtimes(dir+"/"+f.Name(), old, old); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(dir+"/stale.png", []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.UnixMilli(now.Load()).Add(-25 * time.Hour)
	if err := os.Chtimes(dir+"/stale.png", old, old); err != nil {
		t.Fatal(err)
	}
	if _, _, err := get(show); err != nil || hits.Load() != 2 {
		t.Fatalf("after a day: %v, %d fetches", err, hits.Load())
	}
	if _, err := os.Stat(dir + "/stale.png"); !os.IsNotExist(err) {
		t.Fatalf("old file stays: %v", err)
	}

	// A list that does not allow the local network cannot reach it through an image.
	src, ok, err := e.store.Source(ctx, sid)
	if err != nil || !ok {
		t.Fatal(err)
	}
	src.AllowLocal = false
	if err := e.store.SaveSource(ctx, src); err != nil {
		t.Fatal(err)
	}
	other := prog(srv.URL + "/other.png")
	if err := e.store.ReplaceGuide(ctx, sid, []Programme{other}); err != nil {
		t.Fatal(err)
	}
	before := missing.Load()
	if _, _, err := get(other); !errors.Is(err, ErrNotFound) || missing.Load() != before {
		t.Fatalf("local address reached: %v", err)
	}
}
