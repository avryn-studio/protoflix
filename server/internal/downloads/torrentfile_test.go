package downloads

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/debrid"
	"protoflix/server/internal/downloads/torrentwire"
	"protoflix/server/internal/indexsearch"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/modules/protocol"
)

const (
	infoOpen    = "d6:lengthi10e4:name8:Film.mkv12:piece lengthi16384e6:pieces20:aaaaaaaaaaaaaaaaaaaae"
	infoOpen2   = "d6:lengthi11e4:name8:Film.mkv12:piece lengthi16384e6:pieces20:aaaaaaaaaaaaaaaaaaaae"
	infoOpen3   = "d6:lengthi12e4:name8:Film.mkv12:piece lengthi16384e6:pieces20:aaaaaaaaaaaaaaaaaaaae"
	infoPrivate = "d6:lengthi10e4:name8:Film.mkv12:piece lengthi16384e6:pieces20:aaaaaaaaaaaaaaaaaaaa7:privatei1ee"
)

func bstr(s string) string { return string(appendBstr(nil, s)) }

func appendBstr(b []byte, s string) []byte {
	n, _ := json.Marshal(len(s))
	return append(append(append(b, n...), ':'), s...)
}

// torrentBytes is a file as a site gives it, with what must not survive.
func torrentBytes(info string) []byte {
	return []byte("d8:announce" + bstr("https://tracker.site.example.org/key/announce") +
		"13:announce-listll" + bstr("http://192.168.1.1/admin") + "el" + bstr("udp://open.example.net:80") + "ee" +
		"4:info" + info + "8:url-list" + bstr("http://10.0.0.1/seed") + "e")
}

func TestTorrentFileIsCleaned(t *testing.T) {
	f, err := readTorrent(torrentBytes(infoPrivate))
	if err != nil || f.name != "Film.mkv" || !f.private || len(f.hash) != 40 || f.magnet() != "" {
		t.Fatalf("%+v %v", f, err)
	}
	out := f.clean()
	if s := string(out); strings.Contains(s, "192.168") || strings.Contains(s, "10.0.0.1") || !strings.Contains(s, "/key/announce") {
		t.Fatalf("%s", s)
	}
	again, err := readTorrent(out)
	if err != nil || again.hash != f.hash || len(again.trackers) != 2 {
		t.Fatalf("%+v %v", again, err)
	}
	open, err := readTorrent(torrentBytes(infoOpen))
	if err != nil || !strings.HasPrefix(open.magnet(), "magnet:?xt=urn:btih:"+open.hash) {
		t.Fatalf("%+v %v", open, err)
	}
}

func TestBrokenTorrentFiles(t *testing.T) {
	good := string(torrentBytes(infoOpen))
	for _, bad := range []string{"", "<html>", "de", "d4:infodee", good[:len(good)-3], good + "x", "d4:info99999999:a", "d4:infoi-e",
		strings.Repeat("l", 100000), "d4:info" + infoOpen + "4:info" + infoOpen + "e", strings.Repeat("a", MaxTorrentFile+1)} {
		if _, err := readTorrent([]byte(bad)); err == nil {
			t.Errorf("taken: %.40s", bad)
		}
	}
}

func FuzzTorrentFile(f *testing.F) {
	f.Add(torrentBytes(infoOpen))
	f.Add(torrentBytes(infoPrivate))
	f.Fuzz(func(t *testing.T, b []byte) {
		got, err := readTorrent(b)
		if err != nil {
			return
		}
		again, err := readTorrent(got.clean())
		if err != nil && len(b) < MaxTorrentFile/2 || err == nil && again.hash != got.hash {
			t.Fatalf("%v", err)
		}
	})
}

// A backup tracker carries an account's key: it goes to its own site's torrents only.
func TestBackupTrackersStayWithTheirSite(t *testing.T) {
	f := torrentFile{trackers: []string{"https://tracker.exemple9.org/k/announce"}}
	f.addBackups([]string{"https://tk.exemple9.tw/announce/k", "https://other.tw/announce/k", "http://127.0.0.1/x", "nonsense"})
	if len(f.trackers) != 2 || f.trackers[1] != "https://tk.exemple9.tw/announce/k" {
		t.Fatalf("%v", f.trackers)
	}
}

type fileDebrid struct {
	fakeDebrid
	file   *[]byte
	magnet *string
	err    error
}

func (d fileDebrid) SubmitTorrentFile(_ context.Context, _ string, b []byte) (string, debrid.Torrent, error) {
	*d.file = b
	return "", debrid.Torrent{}, d.err
}

func (d fileDebrid) SubmitMagnet(_ context.Context, _, m string) (string, debrid.Torrent, error) {
	*d.magnet = m
	return "", debrid.Torrent{}, &debrid.Error{Code: debrid.CodeRefused, Msg: "no"}
}

type torrentProgramFake struct {
	namedProgram
	got *torrentwire.AddRequest
}

func (p torrentProgramFake) DataDir() string { return "" }
func (p torrentProgramFake) Call(_ context.Context, method string, params, _ any) error {
	if q, ok := params.(torrentwire.AddRequest); ok && method == torrentwire.MethodAdd {
		*p.got = q
	}
	return &protocol.Error{Code: torrentwire.CodeBadMagnet}
}

func TestTorrentFileGoesToDebridThenBitTorrent(t *testing.T) {
	e := newEnv(t)
	var file []byte
	var magnet string
	provider := fileDebrid{file: &file, magnet: &magnet, err: &debrid.Error{Code: debrid.CodeRefused, Msg: "no"}}
	e.s.setProvider(provider)
	e.store.acc = &Account{Provider: "megadebrid", Token: "tok", RouteTorrents: true}
	add := func(info string) Download {
		t.Helper()
		d, err := e.s.Add(e.ctx, e.adult, Request{Kind: KindTorrentFile, File: torrentBytes(info), Library: e.lib.ID})
		if err != nil {
			t.Fatal(err)
		}
		if d.Route != "debrid" || d.Name != "Film.mkv" {
			t.Fatalf("%+v", d)
		}
		return d
	}
	row := func(d Download) Download {
		got, _, err := e.store.Get(e.ctx, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	d := add(infoPrivate)
	_ = e.run(d)
	if len(file) == 0 || magnet != "" || row(d).ErrCode != debrid.CodeRefused {
		t.Fatalf("file %d, magnet %q, %+v", len(file), magnet, row(d))
	}

	// An older module: the link, but never for a private torrent.
	provider.err = debrid.ErrNoFile
	e.s.setProvider(provider)
	d = add(infoPrivate)
	_ = e.run(d)
	if magnet != "" || row(d).ErrCode != "module_too_old" {
		t.Fatalf("magnet %q, %+v", magnet, row(d))
	}
	_ = e.run(add(infoOpen))
	if !strings.HasPrefix(magnet, "magnet:?xt=urn:btih:") {
		t.Fatalf("magnet %q", magnet)
	}

	// With the BitTorrent module, what the service will not take goes there.
	var got torrentwire.AddRequest
	e.s.mu.Lock()
	e.s.torrents = &TorrentModule{TorrentProgram: torrentProgramFake{got: &got}, S: e.s}
	e.s.mu.Unlock()
	d = add(infoPrivate)
	_ = e.run(d)
	if len(got.File) == 0 || got.Magnet != "" || row(d).Route != "direct" {
		t.Fatalf("%+v %+v", got, row(d))
	}
	if row(d).ErrCode != "module_too_old" { // this module knows no files
		t.Fatalf("%+v", row(d))
	}

	// Chosen on purpose, the service keeps it: never to the P2P network by itself.
	got = torrentwire.AddRequest{}
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: KindTorrentFile, File: torrentBytes(infoOpen3), Library: e.lib.ID, Route: "debrid"})
	if err != nil || !d.RouteChosen {
		t.Fatalf("%+v %v", d, err)
	}
	provider.err = &debrid.Error{Code: debrid.CodeRefused, Msg: "no"}
	e.s.setProvider(provider)
	_ = e.run(d)
	if got.Magnet != "" || len(got.File) != 0 || row(d).Route != "debrid" || row(d).ErrCode != debrid.CodeRefused {
		t.Fatalf("%+v %+v", got, row(d))
	}

	// An expired session stops the torrents: none goes to the P2P network for
	// that, the first one nor those that follow.
	first, second := add(infoOpen), add(infoOpen2)
	provider.err = &debrid.Error{Code: debrid.CodeTokenExpired, Msg: "expired"}
	e.s.setProvider(provider)
	got = torrentwire.AddRequest{}
	for _, d := range []Download{first, second} {
		_ = e.run(d)
		if got.Magnet != "" || len(got.File) != 0 || row(d).Route != "debrid" || row(d).ErrCode != debrid.CodeTokenExpired {
			t.Fatalf("%+v %+v", got, row(d))
		}
	}
}

func TestPrivateTorrentNeverGoesToAClient(t *testing.T) {
	e := newEnv(t)
	e.attach(&fakeClient{}, t.TempDir())
	if _, err := e.s.Add(e.ctx, e.adult, Request{Kind: KindTorrentFile, File: torrentBytes(infoPrivate), Library: e.lib.ID}); err == nil {
		t.Fatal("handed to a client as a link")
	}
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: KindTorrentFile, File: torrentBytes(infoOpen), Library: e.lib.ID})
	if err != nil || d.Route != "client" {
		t.Fatalf("%+v %v", d, err)
	}
}

type fileSearch struct{ asked *string }

func (fileSearch) Query(context.Context, indexsearch.Ask) (indexsearch.Answer, error) {
	return indexsearch.Answer{Results: []indexsearch.Result{{Title: "f", Torrent: "https://site.example.org/dl?apikey=secret"}, {Title: "m", Magnet: testMagnet}}}, nil
}

func (s fileSearch) FetchTorrent(_ context.Context, address string) (indexsearch.File, error) {
	*s.asked = address
	return indexsearch.File{File: torrentBytes(infoOpen), Trackers: []string{"https://tk.example.tw/announce/k"}}, nil
}

// The address of a result's file carries the administrator's key: nobody sees it.
func TestSearchResultFile(t *testing.T) {
	e := newEnv(t)
	var asked string
	e.s.mu.Lock()
	e.s.searcher = fileSearch{&asked}
	e.s.mu.Unlock()
	e.store.acc = &Account{Provider: "megadebrid", Token: "tok", RouteTorrents: true}
	old, err := e.s.Search(e.ctx, e.adult, indexsearch.Ask{Query: "x"}, false)
	if err != nil || len(old.Results) != 1 {
		t.Fatalf("%+v %v", old, err)
	}
	a, err := e.s.Search(e.ctx, e.adult, indexsearch.Ask{Query: "x"}, true)
	if err != nil || len(a.Results) != 2 || a.Results[0].Ref == "" {
		t.Fatalf("%+v %v", a, err)
	}
	if b, _ := json.Marshal(a); strings.Contains(string(b), "secret") {
		t.Fatalf("the key left: %s", b)
	}
	req := Request{Kind: KindSearchResult, Source: a.Results[0].Ref, Library: e.lib.ID}
	if _, err := e.s.Add(e.ctx, e.admin, req); !errors.Is(err, errFoundGone) {
		t.Fatalf("another account: %v", err)
	}
	d, err := e.s.Add(e.ctx, e.adult, req)
	if err != nil || d.SourceKind != KindTorrentFile || !strings.Contains(asked, "apikey=secret") {
		t.Fatalf("%+v %v", d, err)
	}
	file, err := base64.StdEncoding.DecodeString(d.Source)
	if err != nil || !strings.Contains(string(file), "tk.example.tw") {
		t.Fatalf("no backup tracker: %v", err)
	}
	var je *jobs.JobError
	_ = errors.As(e.run(d), &je)
}

// deafDebrid takes a torrent and never finds anybody to get it from.
type deafDebrid struct{ fakeDebrid }

func (deafDebrid) SubmitTorrentFile(context.Context, string, []byte) (string, debrid.Torrent, error) {
	return "r", debrid.Torrent{Size: 7}, nil
}
func (deafDebrid) Torrent(context.Context, string, string) (debrid.Torrent, error) {
	return debrid.Torrent{Size: 7558879176}, nil
}

// Seen on 2026-12-13 with a private tracker: 0 peers for ever, and nothing said so.
func TestDebridWithoutASourceSaysSo(t *testing.T) {
	defer func(a, b, c time.Duration) { cachePoll, noSourceAfter, noSourceGivesUp = a, b, c }(cachePoll, noSourceAfter, noSourceGivesUp)
	cachePoll, noSourceAfter, noSourceGivesUp = time.Millisecond, 20*time.Millisecond, 400*time.Millisecond
	e := newEnv(t)
	e.s.setProvider(deafDebrid{})
	e.store.acc = &Account{Provider: "megadebrid", Token: "tok", RouteTorrents: true}
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: KindTorrentFile, File: torrentBytes(infoOpen), Library: e.lib.ID})
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- e.run(d) }()
	for said := false; !said; {
		select {
		case err := <-done:
			t.Fatalf("over before saying anything: %v", err)
		case <-time.After(5 * time.Millisecond):
		}
		got, _, err := e.store.Get(e.ctx, d.ID)
		if err != nil {
			t.Fatal(err)
		}
		v := e.s.View(got)
		said = v.State == Caching && v.Error["code"] == noSourceCode
		if said && (v.Peers == nil || *v.Peers != 0 || v.BytesTotal == nil || *v.BytesTotal != 7558879176) {
			t.Errorf("%+v", v)
		}
	}
	var je *jobs.JobError
	if err := <-done; !errors.As(err, &je) || je.Code != noSourceCode || je.Retryable {
		t.Fatalf("%v", err)
	}
}
