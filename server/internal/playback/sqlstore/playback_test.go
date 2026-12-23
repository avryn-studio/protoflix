package sqlstore_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	catstore "protoflix/server/internal/catalog/sqlstore"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/library"
	libstore "protoflix/server/internal/library/sqlstore"
	ma "protoflix/server/internal/mediaanalysis"
	masqlstore "protoflix/server/internal/mediaanalysis/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
	"protoflix/server/internal/playback/sqlstore"
	"protoflix/server/internal/scanner"
	scanstore "protoflix/server/internal/scanner/sqlstore"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/storage"
	"protoflix/server/internal/transcoding"
	"protoflix/server/migrations"
)

// probe reports an mp4 h264/aac file, or an mkv for .mkv names.
type probe struct{}

func (probe) Probe(_ context.Context, _ *storage.Root, rel string) (ma.Analysis, error) {
	c := "mp4"
	if strings.HasSuffix(rel, ".mkv") {
		c = "matroska"
	}
	return ma.Analysis{Container: c, Duration: 100 * time.Second, BitRate: 4e6, ParserVersion: ma.ParserVersion, Streams: []ma.Stream{
		{Index: 0, Kind: ma.Video, Codec: "h264", Profile: "High", Level: 40, Width: 1920, Height: 1080, BitDepth: 8, HDR: ma.SDR},
		{Index: 1, Kind: ma.Audio, Codec: "aac", Channels: 2, Default: true, Language: "fre"},
		{Index: 2, Kind: ma.Audio, Codec: "aac", Channels: 2, Language: "eng"},
		{Index: 3, Kind: ma.Subtitle, Codec: "subrip", SubtitleFormat: "text", Language: "fre", Forced: true},
		{Index: 4, Kind: ma.Subtitle, Codec: "hdmv_pgs_subtitle", SubtitleFormat: "bitmap", Language: "eng"},
	}}, nil
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

type env struct {
	t       *testing.T
	ctx     context.Context
	svc     *playback.Service
	cat     *catalog.Service
	clk     *clock
	alice   identity.Principal
	bob     identity.Principal
	itemID  id.ID
	mkvID   id.ID
	content string
	dir     string
	libs    *library.Service
	store   *sqlstore.Store
	signer  *playback.Signer
	runner  *fakeRunner
	db      *sqlitedb.DB
}

func newEnv(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	data := t.TempDir()
	path := filepath.Join(data, "p.db")
	m, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	m.Close()
	db, err := sqlitedb.Open(ctx, path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })

	e := &env{t: t, ctx: ctx, clk: &clock{t: time.Now().UTC()}, content: strings.Repeat("0123456789", 1000)}
	e.dir = filepath.Join(t.TempDir(), "films")
	os.MkdirAll(e.dir, 0o755)
	old := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	for _, n := range []string{"Heat (1995).mp4", "Alien (1979).mkv"} {
		p := filepath.Join(e.dir, n)
		os.WriteFile(p, []byte(e.content), 0o644)
		os.Chtimes(p, old, old)
	}
	// Two real accounts (sessions reference accounts).
	for _, acc := range []*identity.Principal{&e.alice, &e.bob} {
		aid := id.New()
		if _, err := db.Writer().ExecContext(ctx, `INSERT INTO accounts (id, email, email_normalized, display_name, role, color, locale, password_hash, created_at, updated_at, password_changed_at)
			VALUES (?, ?, ?, 'x', 'adult', '#112233', 'fr', '$argon2id$x', 0, 0, 0)`, aid.Bytes(), aid.String()+"@x.test", aid.String()+"@x.test"); err != nil {
			t.Fatal(err)
		}
		*acc = identity.Principal{AccountID: aid, Role: identity.RoleAdult, Network: identity.NetworkLocal,
			Policy: identity.Policy{AllLibraries: true, AgeLimit: identity.AgeNone, RemoteMaxQuality: identity.Quality720p}}
	}
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
	e.db = db
	e.libs = library.NewService(libstore.New(db), library.Options{DataDir: data})
	lib, err := e.libs.Create(ctx, admin, "Films", library.Movies, []string{e.dir})
	if err != nil {
		t.Fatal(err)
	}
	src := lib.Sources[0]
	if _, err := scanner.New(scanstore.New(db), scanner.Options{}).Scan(ctx, scanner.SourceInfo{ID: src.ID, Root: src.Root}, true, false, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := ma.NewAnalyzer(masqlstore.New(db), probe{}, ma.Options{}).AnalyseSource(ctx, src.ID, src.Root, nil); err != nil {
		t.Fatal(err)
	}
	cs := catstore.New(db)
	if _, err := catalog.NewIdentifier(cs, catalog.IdentifierOptions{}).IdentifySource(ctx,
		catalog.SourceInfo{ID: src.ID, LibraryID: lib.ID, LibraryKind: "movies", Root: src.Root}, nil); err != nil {
		t.Fatal(err)
	}
	e.cat = catalog.NewService(cs, func(context.Context, identity.Principal) ([]id.ID, error) { return []id.ID{lib.ID}, nil })
	ps := sqlstore.New(db)
	e.cat.SetProgress(func(ctx context.Context, acc id.ID, items []id.ID) (map[id.ID]catalog.Progress, error) {
		rs, err := ps.ProgressOf(ctx, acc, items)
		out := map[id.ID]catalog.Progress{}
		for k, r := range rs {
			out[k] = catalog.Progress{PositionMs: r.PositionMs, Completed: r.Completed}
		}
		return out, err
	})
	e.store, e.signer = ps, playback.NewSigner([]byte("server secret key 32 bytes long!"))
	e.svc = playback.NewService(ps, e.cat.Playable, e.signer, playback.Options{AllowExperimental: true, Now: e.clk.now})
	page, err := e.cat.List(ctx, admin, catalog.Query{Sort: catalog.SortTitle})
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("catalogue: %+v, %v", page, err)
	}
	e.mkvID, _ = id.Decode(id.Item, page.Items[0].ID)  // Alien
	e.itemID, _ = id.Decode(id.Item, page.Items[1].ID) // Heat
	return e
}

func (e *env) start(p identity.Principal, r playback.Request) playback.View {
	e.t.Helper()
	if r.Client.Profile == "" {
		r.Client.Profile = "web-chromium@1"
	}
	v, err := e.svc.Start(e.ctx, p, r)
	if err != nil {
		plan, _ := playback.PlanOf(err)
		e.t.Fatalf("start: %v %+v", err, plan)
	}
	return v
}

// serve requests the media URL through the real handler path.
func (e *env) serve(url string, header http.Header) *httptest.ResponseRecorder {
	e.t.Helper()
	tok := strings.TrimSuffix(strings.TrimPrefix(url, "/api/v1/media/s/"), "/file")
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", url, nil)
	for k, v := range header {
		r.Header[k] = v
	}
	m, err := e.svc.OpenFile(e.ctx, tok)
	if err != nil {
		var pe interface{ HTTPStatus() int }
		if errors.As(err, &pe) {
			w.WriteHeader(pe.HTTPStatus())
		} else {
			w.WriteHeader(500)
		}
		return w
	}
	defer m.File.Close()
	w.Header().Set("ETag", m.ETag)
	http.ServeContent(w, r, "", m.ModTime, m.Body)
	return w
}

func TestDirectPlaySessionAndRange(t *testing.T) {
	e := newEnv(t)
	v := e.start(e.alice, playback.Request{ItemID: e.itemID, AudioTrackID: "a1"})
	if v.Mode != playback.DirectPlay || v.Delivery.Protocol != "http_range" || v.Selected.AudioTrackID != "a1" ||
		v.Support != playback.Experimental || v.DurationMs != 100000 || !strings.HasPrefix(v.Delivery.URL, "/api/v1/media/s/") {
		t.Fatalf("session: %+v", v)
	}
	w := e.serve(v.Delivery.URL, nil)
	if w.Code != 200 || w.Body.String() != e.content || w.Header().Get("Accept-Ranges") != "bytes" {
		t.Fatalf("full file: %d, %d bytes", w.Code, w.Body.Len())
	}
	w = e.serve(v.Delivery.URL, http.Header{"Range": {"bytes=10-19"}})
	if w.Code != 206 || w.Body.String() != "0123456789" || w.Header().Get("Content-Range") != "bytes 10-19/10000" {
		t.Fatalf("range: %d %q %q", w.Code, w.Body.String(), w.Header().Get("Content-Range"))
	}
	if w = e.serve(v.Delivery.URL, http.Header{"Range": {"bytes=20000-"}}); w.Code != 416 {
		t.Fatalf("unsatisfiable range: %d", w.Code)
	}

	// A forged or tampered token is refused.
	bad := strings.Replace(v.Delivery.URL, "/s/", "/s/A", 1)
	if w = e.serve(bad, nil); w.Code != 403 {
		t.Fatalf("tampered token: %d", w.Code)
	}
	// Stopping the session closes the URL.
	sid, _ := id.Decode(id.Session, v.ID)
	if err := e.svc.Stop(e.ctx, e.alice, sid); err != nil {
		t.Fatal(err)
	}
	if w = e.serve(v.Delivery.URL, nil); w.Code != 409 {
		t.Fatalf("ended session still serves: %d", w.Code)
	}
}

func TestOtherAccountsAndRefusals(t *testing.T) {
	e := newEnv(t)
	v := e.start(e.alice, playback.Request{ItemID: e.itemID})
	sid, _ := id.Decode(id.Session, v.ID)
	if _, err := e.svc.Get(e.ctx, e.bob, sid); !errors.Is(err, playback.ErrNotFound) {
		t.Fatalf("bob sees alice's session: %v", err)
	}
	if err := e.svc.Progress(e.ctx, e.bob, sid, playback.ProgressEvent{PositionMs: 1, State: "playing", ClientEventAt: e.clk.t}); !errors.Is(err, playback.ErrNotFound) {
		t.Fatalf("bob moved alice's progress: %v", err)
	}
	// MKV needs a remux: refused for now, with the plan available.
	_, err := e.svc.Start(e.ctx, e.alice, playback.Request{ItemID: e.mkvID, Client: playback.ClientCaps{Profile: "web-chromium@1"}})
	plan, ok := playback.PlanOf(err)
	if !ok || plan.Mode != playback.Remux || plan.Reasons[0].Code != "container_unsupported" {
		t.Fatalf("mkv: %v, %+v", err, plan)
	}
	if _, err := e.svc.Start(e.ctx, e.alice, playback.Request{ItemID: e.itemID, AudioTrackID: "a9", Client: playback.ClientCaps{Profile: "web-chromium@1"}}); !errors.Is(err, playback.ErrBadTrack) {
		t.Fatalf("unknown track: %v", err)
	}
	// Remote: the account's 720p limit applies (needs a transcode).
	remote := e.alice
	remote.Network = identity.NetworkRemote
	_, err = e.svc.Start(e.ctx, remote, playback.Request{ItemID: e.itemID, Client: playback.ClientCaps{Profile: "web-chromium@1"}})
	if plan, ok := playback.PlanOf(err); !ok || plan.Reasons[0].Code != "user_policy_limit" {
		t.Fatalf("remote limit: %v %+v", err, plan)
	}
	// The source goes offline: the URL answers storage_offline.
	v = e.start(e.alice, playback.Request{ItemID: e.itemID})
	if err := os.Rename(e.dir, e.dir+".away"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.libs.ProbeSources(e.ctx); err != nil {
		t.Fatal(err)
	}
	if w := e.serve(v.Delivery.URL, nil); w.Code != 503 {
		t.Fatalf("offline source: %d", w.Code)
	}
}

func TestProgressResumeAndExpiry(t *testing.T) {
	e := newEnv(t)
	v := e.start(e.alice, playback.Request{ItemID: e.itemID})
	sid, _ := id.Decode(id.Session, v.ID)
	at := e.clk.t
	ev := func(pos int64, state string, seq int64, when time.Time) error {
		return e.svc.Progress(e.ctx, e.alice, sid, playback.ProgressEvent{PositionMs: pos, State: state, Seq: seq, ClientEventAt: when})
	}
	if err := ev(30000, "paused", 2, at.Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err := ev(10000, "playing", 1, at); err != nil { // older: ignored
		t.Fatal(err)
	}
	resume := func() *catalog.Progress {
		d, err := e.cat.Get(e.ctx, e.alice, e.itemID)
		if err != nil {
			t.Fatal(err)
		}
		return d.Progress
	}
	if p := resume(); p == nil || p.PositionMs != 30000 || p.Completed {
		t.Fatalf("resume point: %+v", p)
	}
	// Bob has no resume point on the same work.
	if d, _ := e.cat.Get(e.ctx, e.bob, e.itemID); d.Progress != nil {
		t.Fatalf("bob sees alice's progress: %+v", d.Progress)
	}
	// 90 % watched: completed.
	if err := ev(95000, "paused", 3, at.Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	if p := resume(); p == nil || !p.Completed {
		t.Fatalf("not completed: %+v", p)
	}
	// Without heartbeat for 5 minutes the session expires and its URL dies.
	e.clk.t = e.clk.t.Add(6 * time.Minute)
	if n, err := e.svc.ExpireIdle(e.ctx); err != nil || n != 1 {
		t.Fatalf("expire: %d, %v", n, err)
	}
	if w := e.serve(v.Delivery.URL, nil); w.Code != 409 {
		t.Fatalf("expired session serves: %d", w.Code)
	}
	if err := ev(96000, "playing", 4, at.Add(time.Hour)); !errors.Is(err, playback.ErrEnded) {
		t.Fatalf("progress on an expired session: %v", err)
	}
}

func TestTokenExpiry(t *testing.T) {
	s := playback.NewSigner([]byte("k"))
	sid := id.New()
	now := time.Now()
	tok := s.Issue(sid, now.Add(time.Minute))
	if got, err := s.Verify(tok, now); err != nil || got != sid {
		t.Fatalf("verify: %v", err)
	}
	if _, err := s.Verify(tok, now.Add(2*time.Minute)); err == nil {
		t.Fatal("expired token accepted")
	}
	if _, err := playback.NewSigner([]byte("other")).Verify(tok, now); err == nil {
		t.Fatal("token of another key accepted")
	}
}

func TestBitmapSubtitleIsBurnedIn(t *testing.T) {
	e := newEnv(t)
	e.withRunner()
	chosen := "s4"
	v := e.start(e.alice, playback.Request{ItemID: e.itemID, SubtitleTrackID: &chosen})
	if v.Mode != playback.Transcode || v.Selected.SubtitleDelivery != "burn_in" || v.Selected.SubtitleTrackID == nil || *v.Selected.SubtitleTrackID != "s4" {
		t.Fatalf("view: %+v", v)
	}
	sid, _ := id.Decode(id.Session, v.ID)
	spec := e.runner.live[sid]
	if spec.Encode == nil || spec.Encode.BurnSubtitle == nil || *spec.Encode.BurnSubtitle != 4 {
		t.Fatalf("spec: %+v", spec)
	}
	// A seek keeps it: the plan decides, not the request.
	if _, err := e.svc.Seek(e.ctx, e.alice, sid, 40000); err != nil {
		t.Fatal(err)
	}
	spec = e.runner.live[sid]
	if spec.Encode == nil || spec.Encode.BurnSubtitle == nil || *spec.Encode.BurnSubtitle != 4 || spec.Seek != 40*time.Second {
		t.Fatalf("after a seek: %+v", spec)
	}
	// It is not a track to fetch.
	if _, err := e.svc.OpenSubtitle(e.ctx, "nope", "s4.vtt", 0); err == nil {
		t.Fatal("bad token accepted")
	}
}

// fakeSubs stands for the cache, tested for real in transcoding/ffmpeg.
type fakeSubs struct {
	complete bool
	err      error
	got      []transcoding.SubtitleSource
}

func (f *fakeSubs) Read(_ context.Context, src transcoding.SubtitleSource) (transcoding.SubtitleData, error) {
	f.got = append(f.got, src)
	return transcoding.SubtitleData{Body: []byte("WEBVTT\n\n00:10.000 --> 00:20.000\nun\n\n00:40.000 --> 00:41.000\ndeux\n\n"), Complete: f.complete}, f.err
}

func TestSubtitleTracks(t *testing.T) {
	e := newEnv(t)
	subs := &fakeSubs{complete: true}
	e.svc = playback.NewService(e.store, e.cat.Playable, e.signer, playback.Options{AllowExperimental: true, Now: e.clk.now, Subtitles: subs})
	chosen := "s3"
	v := e.start(e.alice, playback.Request{ItemID: e.itemID, SubtitleTrackID: &chosen})
	if v.Mode != playback.DirectPlay || v.Selected.SubtitleDelivery != "sidecar_webvtt" || len(v.Delivery.Subtitles) != 1 {
		t.Fatalf("view: %+v", v)
	}
	track := v.Delivery.Subtitles[0]
	if track.TrackID != "s3" || track.Language != "fre" || !track.Forced || strings.Contains(track.URL, "offset_ms") {
		t.Fatalf("track: %+v", track)
	}
	token := strings.Split(strings.TrimPrefix(track.URL, "/api/v1/media/s/"), "/")[0]
	out, err := e.svc.OpenSubtitle(e.ctx, token, "s3.vtt", 0)
	if err != nil || !out.Complete || !strings.Contains(string(out.Body), "00:10.000 --> 00:20.000") {
		t.Fatalf("open: %+v, %v", out, err)
	}
	if len(subs.got) != 1 || subs.got[0].Stream != 3 || subs.got[0].RelPath == "" || subs.got[0].Size == 0 {
		t.Fatalf("source: %+v", subs.got)
	}
	// On the player's clock after a seek.
	out, err = e.svc.OpenSubtitle(e.ctx, token, "s3.vtt", 30000)
	if err != nil || strings.Contains(string(out.Body), "un") || !strings.Contains(string(out.Body), "00:00:10.000 --> 00:00:11.000") {
		t.Fatalf("offset: %q, %v", out.Body, err)
	}
	// Only the text tracks of the plan: not video, not bitmap, not a path.
	for _, name := range []string{"s0.vtt", "s4.vtt", "s9.vtt", "s3.srt", "../s3.vtt", "s3", "x.vtt", "s99999999.vtt"} {
		if _, err := e.svc.OpenSubtitle(e.ctx, token, name, 0); !errors.Is(err, playback.ErrUnknownSubtitle) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A failure says nothing of the engine.
	subs.err = errors.New("ffmpeg: /srv/secret path")
	if _, err := e.svc.OpenSubtitle(e.ctx, token, "s3.vtt", 0); !errors.Is(err, playback.ErrConversion) {
		t.Fatalf("failure: %v", err)
	}
	subs.err = transcoding.ErrUnreadable
	if _, err := e.svc.OpenSubtitle(e.ctx, token, "s3.vtt", 0); !errors.Is(err, playback.ErrUnreadable) {
		t.Fatalf("unreadable: %v", err)
	}
	subs.err = nil
	// A bad token, then an ended session.
	if _, err := e.svc.OpenSubtitle(e.ctx, "nope", "s3.vtt", 0); err == nil {
		t.Fatal("bad token accepted")
	}
	sid, err := id.Decode(id.Session, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.svc.Stop(e.ctx, e.alice, sid); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.OpenSubtitle(e.ctx, token, "s3.vtt", 0); !errors.Is(err, playback.ErrEnded) {
		t.Fatalf("ended: %v", err)
	}
	// Without an engine: nothing offered.
	e.svc = playback.NewService(e.store, e.cat.Playable, e.signer, playback.Options{AllowExperimental: true, Now: e.clk.now})
	v2 := e.start(e.alice, playback.Request{ItemID: e.itemID, SubtitleTrackID: &chosen})
	if v2.Selected.SubtitleDelivery != "none" || len(v2.Delivery.Subtitles) != 0 || v2.Delivery.Subtitles == nil {
		t.Fatalf("no engine: %+v", v2)
	}
}

func TestExternalSubtitleFiles(t *testing.T) {
	e := newEnv(t)
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(e.dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("Heat (1995).fr.srt", "1\n00:00:40,000 --> 00:00:42,000\nD\xE9j\xE0 <b>vu</b>\n\n")
	write("Heat (1995).en.forced.ass", "[Events]\nFormat: Start, End, Text\nDialogue: 0:00:01.00,0:00:02.00,{\\b1}Hello\n")
	write("Alien (1979).fr.srt", "1\n00:00:01,000 --> 00:00:02,000\nAutre film\n\n")
	chosen := ""
	v := e.start(e.alice, playback.Request{ItemID: e.itemID}) // no ffmpeg here: files only
	if len(v.Delivery.Subtitles) != 2 {
		t.Fatalf("tracks: %+v", v.Delivery.Subtitles)
	}
	var fr, en playback.SubtitleView
	for _, s := range v.Delivery.Subtitles {
		switch s.Language {
		case "fre":
			fr = s
		case "eng":
			en = s
		}
		if !s.External || strings.Contains(s.URL, "Heat") {
			t.Fatalf("track: %+v", s)
		}
	}
	if !en.Forced || fr.Forced {
		t.Fatalf("flags: %+v %+v", en, fr)
	}
	open := func(s playback.SubtitleView, offset int64) (playback.SubtitleOutput, error) {
		parts := strings.Split(strings.TrimPrefix(s.URL, "/api/v1/media/s/"), "/")
		return e.svc.OpenSubtitle(e.ctx, parts[0], parts[2], offset)
	}
	out, err := open(fr, 0)
	if err != nil || !out.Complete || !strings.Contains(string(out.Body), "00:00:40.000 --> 00:00:42.000\nDéjà <b>vu</b>") {
		t.Fatalf("fr: %q, %v", out.Body, err)
	}
	if out, err = open(fr, 30000); err != nil || !strings.Contains(string(out.Body), "00:00:10.000 --> 00:00:12.000") {
		t.Fatalf("fr shifted: %q, %v", out.Body, err)
	}
	if out, err = open(en, 0); err != nil || !strings.Contains(string(out.Body), "00:00:01.000 --> 00:00:02.000\nHello") {
		t.Fatalf("en: %q, %v", out.Body, err)
	}
	// Chosen by its id, which stays the same in a new session; the plan says
	// where it is, the client does not.
	chosen = fr.TrackID
	v2 := e.start(e.bob, playback.Request{ItemID: e.itemID, SubtitleTrackID: &chosen})
	if v2.Selected.SubtitleDelivery != "sidecar_webvtt" || v2.Selected.SubtitleTrackID == nil || *v2.Selected.SubtitleTrackID != chosen {
		t.Fatalf("chosen: %+v", v2.Selected)
	}
	// The detail view lists them, without a path.
	d, err := e.cat.Get(e.ctx, e.alice, e.itemID)
	if err != nil {
		t.Fatal(err)
	}
	subs := d.Editions[0].Versions[0].Subtitles
	found := false
	for _, s := range subs {
		if s.ID == chosen {
			found = s.External && s.Language == "fre" && s.Codec == "subrip"
		}
	}
	if !found {
		t.Fatalf("detail: %+v", subs)
	}
	// Removed since the session started; another film's file is not reachable.
	if err := os.Remove(filepath.Join(e.dir, "Heat (1995).fr.srt")); err != nil {
		t.Fatal(err)
	}
	if _, err := open(fr, 0); !errors.Is(err, playback.ErrUnknownSubtitle) {
		t.Fatalf("removed: %v", err)
	}
	if _, err := e.svc.Start(e.ctx, e.alice, playback.Request{ItemID: e.itemID, SubtitleTrackID: &chosen, Client: playback.ClientCaps{Profile: "web-chromium@1"}}); !errors.Is(err, playback.ErrBadTrack) {
		t.Fatalf("gone from a new session: %v", err)
	}
}

func TestAdminLiveSessions(t *testing.T) {
	e := newEnv(t)
	e.withRunner()
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
	if _, err := e.svc.LiveSessions(e.ctx, e.alice); !errors.Is(err, playback.ErrForbidden) {
		t.Fatalf("not an admin: %v", err)
	}
	if list, err := e.svc.LiveSessions(e.ctx, admin); err != nil || list == nil || len(list) != 0 {
		t.Fatalf("empty: %v %v", list, err)
	}
	direct := e.start(e.alice, playback.Request{ItemID: e.itemID})
	e.clk.t = e.clk.t.Add(time.Second)
	encode := e.start(e.bob, playback.Request{ItemID: e.mkvID, Quality: "480p"})
	if encode.Mode != playback.Transcode {
		t.Fatalf("encode: %s", encode.Mode)
	}
	list, err := e.svc.LiveSessions(e.ctx, admin)
	if err != nil || len(list) != 2 {
		t.Fatalf("list: %+v %v", list, err)
	}
	first, second := list[0], list[1]
	if first.ID != encode.ID || second.ID != direct.ID {
		t.Fatalf("order: %s %s", first.ID, second.ID)
	}
	if first.ParentID != "" || second.ParentID != "" {
		t.Fatalf("a film has no parent: %q %q", first.ParentID, second.ParentID)
	}
	// An episode links to its series, not its season.
	if _, err := e.db.Writer().ExecContext(e.ctx, `UPDATE media_items SET kind = 'episode', index_number = 3, parent_id = ?1, root_id = ?1 WHERE id = ?2`,
		e.itemID.Bytes(), e.mkvID.Bytes()); err != nil {
		t.Fatal(err)
	}
	ep, err := e.svc.LiveSessions(e.ctx, admin)
	if err != nil || ep[0].ParentID != id.Encode(id.Item, e.itemID) || ep[0].Episode == nil || ep[1].ParentID != "" {
		t.Fatalf("episode: %+v, %v", ep, err)
	}
	if _, err := e.db.Writer().ExecContext(e.ctx, `UPDATE media_items SET kind = 'movie', index_number = NULL, parent_id = NULL, root_id = ?1 WHERE id = ?1`,
		e.mkvID.Bytes()); err != nil {
		t.Fatal(err)
	}
	if second.Title != "Heat" || second.Account.DisplayName != "x" || second.Network != "local" || second.Episode != nil || second.Encoder != nil ||
		second.Source.Video == nil || second.Source.Video.Codec != "h264" || second.Source.Video.Height != 1080 || second.Source.Audio == nil || second.Source.Audio.Language != "fre" {
		t.Fatalf("direct: %+v", second)
	}
	if first.Encoder == nil || *first.Encoder != "libx264" || first.Mode != playback.Transcode || len(first.Reasons) == 0 || len(first.Tracks) == 0 {
		t.Fatalf("encode view: %+v", first)
	}
	// A listing to diagnose, not to watch: no way in, no place on disk.
	b, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	for _, leak := range []string{"/api/v1/media/s/", "token_expires_at", "renew_after_ms", e.dir, "Heat (1995)", ".mp4"} {
		if strings.Contains(string(b), leak) {
			t.Errorf("%q in %s", leak, b)
		}
	}
	if first.Delivery.URL != "" || len(first.Delivery.Subtitles) != 0 {
		t.Fatalf("delivery: %+v", first.Delivery)
	}
	// Its owner still gets a working URL.
	sid, _ := id.Decode(id.Session, direct.ID)
	if v, err := e.svc.Get(e.ctx, e.alice, sid); err != nil || v.Delivery.URL == "" {
		t.Fatalf("owner: %+v %v", v, err)
	}
	// A stopped session leaves; so does one gone idle.
	if err := e.svc.Stop(e.ctx, e.alice, sid); err != nil {
		t.Fatal(err)
	}
	if list, _ = e.svc.LiveSessions(e.ctx, admin); len(list) != 1 || list[0].ID != encode.ID {
		t.Fatalf("after stop: %+v", list)
	}
	e.clk.t = e.clk.t.Add(playback.ExpireAfter + time.Second)
	if list, _ = e.svc.LiveSessions(e.ctx, admin); len(list) != 0 {
		t.Fatalf("idle: %+v", list)
	}
}

// fakeRunner stands for the engine, tested for real in transcoding/ffmpeg.
type fakeRunner struct {
	specs   []transcoding.Spec
	stopped []id.ID
	live    map[id.ID]transcoding.Spec
	dir     string
	err     error
	hw      transcoding.Hardware
	wakes   int
	lowered [2]int // what Info says "never pause" lowered the picture to
	// fellBack: the card failed, the processor took over.
	fellBack bool
	// detecting: the server has just started and still looks for its cards;
	// asking what it found then would wait for it.
	detecting bool
	asked     int
}

func (f *fakeRunner) Start(_ context.Context, sid id.ID, spec transcoding.Spec) error {
	if f.err != nil {
		return f.err
	}
	f.specs = append(f.specs, spec)
	f.live[sid] = spec
	return os.WriteFile(filepath.Join(f.dir, "index.m3u8"), []byte("#EXTM3U\n"), 0o644)
}
func (f *fakeRunner) Stop(sid id.ID) { f.stopped = append(f.stopped, sid); delete(f.live, sid) }
func (f *fakeRunner) Info(sid id.ID) (transcoding.Info, bool) {
	sp, ok := f.live[sid]
	return transcoding.Info{Offset: sp.Seek, LoweredWidth: f.lowered[0], LoweredHeight: f.lowered[1], SoftwareFallback: f.fellBack}, ok
}
func (f *fakeRunner) File(sid id.ID, name string) (string, bool) {
	if _, ok := f.live[sid]; !ok || (name != "index.m3u8" && name != "init1.mp4") {
		return "", false
	}
	if _, err := os.Stat(filepath.Join(f.dir, name)); err != nil {
		return "", false
	}
	return filepath.Join(f.dir, name), true
}
func (f *fakeRunner) CanEncodeVideo() bool { return true }
func (f *fakeRunner) Detected() bool       { return !f.detecting }

func (f *fakeRunner) Hardware() transcoding.Hardware { f.asked++; return f.hw }
func (f *fakeRunner) Wake()                          { f.wakes++ }
func (f *fakeRunner) Active() []id.ID {
	var out []id.ID
	for s := range f.live {
		out = append(out, s)
	}
	return out
}

func (e *env) withRunner() {
	e.runner = &fakeRunner{live: map[id.ID]transcoding.Spec{}, dir: e.t.TempDir()}
	e.svc = playback.NewService(e.store, e.cat.Playable, e.signer, playback.Options{AllowExperimental: true, Now: e.clk.now, Runner: e.runner})
}

func TestConversionSessions(t *testing.T) {
	e := newEnv(t)
	e.withRunner()
	// An MKV is remuxed: fMP4 HLS, video and audio copied.
	v := e.start(e.alice, playback.Request{ItemID: e.mkvID, StartPositionMs: 20000})
	if v.Mode != playback.Remux || v.Delivery.Protocol != "hls_fmp4" || !strings.HasSuffix(v.Delivery.URL, "/hls/index.m3u8") || v.TimelineOffsetMs != 20000 {
		t.Fatalf("session: %+v", v)
	}
	sp := e.runner.specs[0]
	if sp.RelPath != "Alien (1979).mkv" || sp.Seek != 20*time.Second || sp.VideoIndex != 0 || sp.AudioIndex != 1 || !sp.AudioCopy {
		t.Fatalf("spec: %+v", sp)
	}
	tok := strings.TrimSuffix(strings.TrimPrefix(v.Delivery.URL, "/api/v1/media/s/"), "/hls/index.m3u8")
	if out, err := e.svc.OpenHLS(e.ctx, tok, "index.m3u8"); err != nil || out.ContentType != "application/vnd.apple.mpegurl" {
		t.Fatalf("playlist: %+v, %v", out, err)
	}
	// The init segment of a size lowered in the run ("never pause").
	_ = os.WriteFile(filepath.Join(e.runner.dir, "init1.mp4"), []byte("moov"), 0o644)
	if out, err := e.svc.OpenHLS(e.ctx, tok, "init1.mp4"); err != nil || out.ContentType != "video/mp4" || filepath.Base(out.Path) != "init1.mp4" {
		t.Fatalf("init1.mp4: %+v, %v", out, err)
	}
	if _, err := e.svc.OpenHLS(e.ctx, tok, "../secret"); err == nil {
		t.Fatal("name outside the outputs served")
	}
	if _, err := e.svc.OpenHLS(e.ctx, "forged", "index.m3u8"); err == nil {
		t.Fatal("forged token served")
	}
	if _, err := e.svc.OpenFile(e.ctx, tok); err == nil {
		t.Fatal("the original file served for a conversion session")
	}
	// Seek: a new run from there; only the owner; within the duration.
	sid, _ := id.Decode(id.Session, v.ID)
	v, err := e.svc.Seek(e.ctx, e.alice, sid, 60000)
	if err != nil || v.TimelineOffsetMs != 60000 || e.runner.specs[1].Seek != time.Minute {
		t.Fatalf("seek: %+v, %v", v, err)
	}
	if _, err := e.svc.Seek(e.ctx, e.bob, sid, 1000); !errors.Is(err, playback.ErrNotFound) {
		t.Fatalf("bob seeks: %v", err)
	}
	if _, err := e.svc.Seek(e.ctx, e.alice, sid, 999999999); err == nil {
		t.Fatal("seek past the end accepted")
	}
	// Choosing the second audio track of a playable MP4 also goes through.
	v2 := e.start(e.alice, playback.Request{ItemID: e.itemID, AudioTrackID: "a2"})
	if v2.Mode != playback.Remux || e.runner.specs[2].AudioIndex != 2 {
		t.Fatalf("audio selection: %+v / %+v", v2, e.runner.specs[2])
	}
	// A Direct Play session has nothing to seek on the server.
	dp := e.start(e.alice, playback.Request{ItemID: e.itemID})
	dpID, _ := id.Decode(id.Session, dp.ID)
	if _, err := e.svc.Seek(e.ctx, e.alice, dpID, 1000); !errors.Is(err, playback.ErrNotHLS) {
		t.Fatalf("direct play seek: %v", err)
	}
	// Stop ends the run and closes the URL.
	if err := e.svc.Stop(e.ctx, e.alice, sid); err != nil || !slices.Contains(e.runner.stopped, sid) {
		t.Fatalf("stop: %v, %v", err, e.runner.stopped)
	}
	if _, err := e.svc.OpenHLS(e.ctx, tok, "index.m3u8"); !errors.Is(err, playback.ErrEnded) {
		t.Fatalf("after stop: %v", err)
	}
	// An abandoned session: expiry stops its run.
	v2ID, _ := id.Decode(id.Session, v2.ID)
	e.clk.t = e.clk.t.Add(6 * time.Minute)
	if _, err := e.svc.ExpireIdle(e.ctx); err != nil || !slices.Contains(e.runner.stopped, v2ID) {
		t.Fatalf("expiry: %v, stopped %v", err, e.runner.stopped)
	}
}

func TestConversionFailuresAndRecovery(t *testing.T) {
	e := newEnv(t)
	e.withRunner()
	// Busy: the refusal passes through.
	e.runner.err = transcoding.ErrBusy
	_, err := e.svc.Start(e.ctx, e.alice, playback.Request{ItemID: e.mkvID, Client: playback.ClientCaps{Profile: "web-chromium@1"}})
	if !errors.Is(err, transcoding.ErrBusy) {
		t.Fatalf("busy: %v", err)
	}
	// Engine details never reach the client.
	e.runner.err = fmt.Errorf("%w: /secret/path/film.mkv: boom", transcoding.ErrFailed)
	_, err = e.svc.Start(e.ctx, e.alice, playback.Request{ItemID: e.mkvID, Client: playback.ClientCaps{Profile: "web-chromium@1"}})
	if !errors.Is(err, playback.ErrConversion) || strings.Contains(err.Error(), "secret") {
		t.Fatalf("failure: %v", err)
	}
	e.runner.err = fmt.Errorf("%w: moov", transcoding.ErrUnreadable)
	if _, err = e.svc.Start(e.ctx, e.alice, playback.Request{ItemID: e.mkvID, Client: playback.ClientCaps{Profile: "web-chromium@1"}}); !errors.Is(err, playback.ErrUnreadable) {
		t.Fatalf("unreadable: %v", err)
	}
	// After a restart, live conversions are ended; Direct Play sessions stay.
	e.runner.err = nil
	conv := e.start(e.alice, playback.Request{ItemID: e.mkvID})
	dp := e.start(e.alice, playback.Request{ItemID: e.itemID})
	if n, err := e.svc.Recover(e.ctx); err != nil || n != 1 {
		t.Fatalf("recover: %d, %v", n, err)
	}
	convID, _ := id.Decode(id.Session, conv.ID)
	if got, _ := e.svc.Get(e.ctx, e.alice, convID); got.State != "failed" {
		t.Fatalf("conversion after restart: %+v", got)
	}
	dpID, _ := id.Decode(id.Session, dp.ID)
	if got, _ := e.svc.Get(e.ctx, e.alice, dpID); got.State != "ready" {
		t.Fatalf("direct play after restart: %+v", got)
	}
}

// A title's page asks for the plan before Play: a conversion on the card
// wakes it meanwhile (a laptop's Nvidia card asleep), one on the processor or
// a file kept as it is does not.
func TestPreviewWakesTheCard(t *testing.T) {
	e := newEnv(t)
	e.withRunner()
	preview := func(r playback.Request) playback.Plan {
		t.Helper()
		p, err := e.svc.Preview(e.ctx, e.alice, r)
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	if p := preview(playback.Request{ItemID: e.mkvID, Quality: "480p"}); p.Mode != playback.Transcode || e.runner.wakes != 0 {
		t.Fatalf("on the processor: %s, %d wakes", p.Mode, e.runner.wakes)
	}
	e.runner.hw = transcoding.Hardware{Name: "nvidia", Encoder: "h264_nvenc"}
	if p := preview(playback.Request{ItemID: e.mkvID, Quality: "480p"}); p.Mode != playback.Transcode || e.runner.wakes != 1 {
		t.Fatalf("on the card: %s, %d wakes", p.Mode, e.runner.wakes)
	}
	if p := preview(playback.Request{ItemID: e.mkvID}); p.Mode == playback.Transcode || e.runner.wakes != 1 {
		t.Fatalf("kept as it is: %s, %d wakes", p.Mode, e.runner.wakes)
	}
}

// The owner of a session learns whether the card or the processor converts the
// picture, and never the encoder's name, which tells the machine's hardware.
func TestSessionSaysCardOrProcessor(t *testing.T) {
	nvidia := transcoding.Hardware{Name: "nvidia", Encoder: "h264_nvenc"}
	for _, c := range []struct {
		name     string
		hw       transcoding.Hardware
		fellBack bool
		quality  string
		want     playback.VideoEncoder
	}{
		{"card", nvidia, false, "480p", playback.EncoderHardware},
		{"processor", transcoding.Hardware{}, false, "480p", playback.EncoderSoftware},
		{"card failed", nvidia, true, "480p", playback.EncoderSoftware},
		{"picture kept", nvidia, false, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			e := newEnv(t)
			e.withRunner()
			e.runner.hw, e.runner.fellBack = c.hw, c.fellBack
			v := e.start(e.alice, playback.Request{ItemID: e.mkvID, Quality: c.quality})
			if v.VideoEncoder != c.want {
				t.Fatalf("started: %q, want %q", v.VideoEncoder, c.want)
			}
			sid, _ := id.Decode(id.Session, v.ID)
			v, err := e.svc.Get(e.ctx, e.alice, sid)
			if err != nil || v.VideoEncoder != c.want {
				t.Fatalf("read again: %q, %v, want %q", v.VideoEncoder, err, c.want)
			}
			b, err := json.Marshal(v)
			if err != nil {
				t.Fatal(err)
			}
			if strings.Contains(string(b), "nvenc") || strings.Contains(string(b), "nvidia") {
				t.Fatalf("the machine's hardware in %s", b)
			}
		})
	}
}

// Right after a start, the server still looks for its cards (up to some 40 s
// on some machines): what converts no picture plays at once, the rest waits.
func TestPlaysWithoutWaitingForTheCards(t *testing.T) {
	e := newEnv(t)
	e.withRunner()
	e.runner.detecting = true
	if v := e.start(e.alice, playback.Request{ItemID: e.itemID}); v.Mode != playback.DirectPlay || e.runner.asked != 0 {
		t.Fatalf("direct play: %s, hardware asked %d times", v.Mode, e.runner.asked)
	}
	if v := e.start(e.alice, playback.Request{ItemID: e.mkvID}); v.Mode != playback.Remux || e.runner.asked != 0 {
		t.Fatalf("remux: %s, hardware asked %d times", v.Mode, e.runner.asked)
	}
	// A smaller picture is a conversion: with what, only the detection says.
	if v := e.start(e.alice, playback.Request{ItemID: e.mkvID, Quality: "480p"}); v.Mode != playback.Transcode || e.runner.asked == 0 {
		t.Fatalf("conversion: %s, hardware asked %d times", v.Mode, e.runner.asked)
	}
}

// The whole way round, as an app up to 1.4.2 goes it: told to play without a
// limit, it declares its old measure again. The session has none, and the
// advice is given once (a TV reloaded every minute, 2026-12-21).
func TestALiftedLimitStaysLifted(t *testing.T) {
	e := newEnv(t)
	e.withRunner()
	ask := playback.Request{ItemID: e.itemID, Quality: "auto"}
	ask.Client.MaxBitrate = 16e5
	lifted := false
	for range 2 { // under the limit, then once it is lifted
		v := e.start(e.alice, ask)
		sid, _ := id.Decode(id.Session, v.ID)
		if want := map[bool]playback.Mode{false: playback.Transcode, true: playback.DirectPlay}[lifted]; v.Mode != want {
			t.Fatalf("lifted %v: %s", lifted, v.Mode)
		}
		for seq := range 12 {
			e.clk.t = e.clk.t.Add(10 * time.Second)
			buffer := int64(40_000)
			r, err := e.svc.ProgressAdvice(e.ctx, e.alice, sid, playback.ProgressEvent{PositionMs: int64(seq) * 1000, State: "playing", Seq: int64(seq), ClientEventAt: e.clk.t, ThroughputBps: 100e9, BufferMs: &buffer})
			if err != nil {
				t.Fatal(err)
			}
			if r.Adapt != nil {
				if lifted {
					t.Fatalf("advised again: %+v", r.Adapt)
				}
				if r.Adapt.MaxBitrateBps != 0 {
					t.Fatalf("not lifted: %+v", r.Adapt)
				}
				lifted = true
				break
			}
		}
	}
	if !lifted {
		t.Fatal("never advised")
	}
}
