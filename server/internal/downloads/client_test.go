package downloads

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"protoflix/server/internal/indexsearch"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/transfer"
)

const testMagnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Film"

type fakeClient struct {
	adds int
	st   transfer.Status
	err  error
}

func (f *fakeClient) Add(context.Context, string) (transfer.Status, error) {
	f.adds++
	return transfer.Status{Ref: "abc"}, f.err
}

func (f *fakeClient) Status(context.Context, string) (transfer.Status, error) {
	return f.st, f.err
}

func (e *env) attach(c *fakeClient, folder string) {
	e.s.mu.Lock()
	defer e.s.mu.Unlock()
	e.s.clients = map[string]attachedClient{QBittorrentModuleID: {id: QBittorrentModuleID, provider: c, folder: folder}}
	e.s.clientTick = time.Millisecond
}

func (e *env) run(d Download) error {
	pl, _ := json.Marshal(fetchPayload{DownloadID: id.Encode(id.Download, d.ID)})
	_, err := e.s.handleFetch(e.ctx, jobs.Lease{Payload: pl, Attempt: 1, MaxAttempts: 8}, func(float64) {})
	return err
}

func (e *env) magnet() Download {
	e.t.Helper()
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "magnet", Source: testMagnet, Library: e.lib.ID, Route: "client"})
	if err != nil {
		e.t.Fatal(err)
	}
	return d
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// Every media file of a torrent reaches the library, what is not media stays, the
// client keeps its copies, and a retry brings nothing twice.
func TestClientBringsItsFiles(t *testing.T) {
	e := newEnv(t)
	folder := t.TempDir()
	write(t, filepath.Join(folder, "Serie/e1.mkv"), "one")
	write(t, filepath.Join(folder, "Serie/e2.mkv"), "two")
	write(t, filepath.Join(folder, "Serie/notes.txt"), "text")
	c := &fakeClient{st: transfer.Status{Ref: "abc", Name: "Serie", Ratio: 1, Done: true, Files: []transfer.File{
		{Path: "Serie/e2.mkv"}, {Path: "Serie/e1.mkv"}, {Path: "Serie/notes.txt"}}}}
	e.attach(c, folder)
	d := e.magnet()
	if d.Route != "client" {
		t.Fatalf("route %s", d.Route)
	}
	if err := e.run(d); err != nil {
		t.Fatal(err)
	}
	got := e.store.rows[d.ID]
	if got.State != Completed || got.ImportDone != 2 || c.adds != 1 || got.Name != "Film" {
		t.Fatalf("%+v, %d adds", got, c.adds)
	}
	for _, name := range []string{"e1.mkv", "e2.mkv"} {
		if _, err := os.Stat(filepath.Join(e.root, filed(name))); err != nil {
			t.Error(err)
		}
		if _, err := os.Stat(filepath.Join(folder, "Serie", name)); err != nil {
			t.Errorf("the client lost its copy: %v", err)
		}
	}
	if _, err := os.Stat(filepath.Join(e.root, "notes.txt")); err == nil {
		t.Error("a text file reached the library")
	}

	// The second file failed the first time: the first does not come again.
	e2 := newEnv(t)
	e2.attach(c, folder)
	d2 := e2.magnet()
	row := e2.store.rows[d2.ID]
	row.RemoteRef, row.ImportDone, row.ImportedAs = QBittorrentModuleID+refSeparator+"abc", 1, "e1.mkv"
	e2.store.rows[d2.ID] = row
	if err := e2.run(d2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(e2.root, filed("e1.mkv"))); err == nil {
		t.Error("the first file came twice")
	}
	if _, err := os.Stat(filepath.Join(e2.root, filed("e2.mkv"))); err != nil {
		t.Error(err)
	}
}

// A program names files; it cannot make the server read anything outside the folder
// set by the administrator, by a path or by a link it leaves there.
func TestClientCannotReachOutsideItsFolder(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "secret.mkv")
	write(t, outside, "secret")
	for name, file := range map[string]string{"parent": "../" + filepath.Base(filepath.Dir(outside)) + "/secret.mkv", "absolute": outside, "link": "link.mkv"} {
		t.Run(name, func(t *testing.T) {
			e := newEnv(t)
			folder := t.TempDir()
			if name == "link" {
				if err := os.Symlink(outside, filepath.Join(folder, "link.mkv")); err != nil {
					if runtime.GOOS == "windows" {
						t.Skip("no links here")
					}
					t.Fatal(err)
				}
			}
			e.attach(&fakeClient{st: transfer.Status{Ref: "abc", Done: true, Files: []transfer.File{{Path: file}}}}, folder)
			d := e.magnet()
			if err := e.run(d); err == nil {
				t.Fatal("no refusal")
			}
			entries, _ := os.ReadDir(e.root)
			if len(entries) != 0 {
				t.Errorf("in the library: %v", entries)
			}
			if b, err := os.ReadFile(e.s.partPath(d.ID)); err == nil && string(b) == "secret" {
				t.Error("read from outside")
			}
		})
	}
}

// A file bigger than allowed never comes in, and a refusal from the client is final.
func TestClientLimitsAndRefusals(t *testing.T) {
	e := newEnv(t)
	e.s.setLimits(2, 0)
	folder := t.TempDir()
	write(t, filepath.Join(folder, "big.mkv"), "too big")
	e.attach(&fakeClient{st: transfer.Status{Ref: "abc", Done: true, Files: []transfer.File{{Path: "big.mkv"}}}}, folder)
	if err := e.run(e.magnet()); err == nil {
		t.Fatal("too large accepted")
	}
	if entries, _ := os.ReadDir(e.root); len(entries) != 0 {
		t.Errorf("in the library: %v", entries)
	}

	e = newEnv(t)
	e.attach(&fakeClient{err: &transfer.Error{Code: transfer.CodeRefused, Msg: "non"}}, t.TempDir())
	d := e.magnet()
	if err := e.run(d); err == nil {
		t.Fatal("refusal lost")
	}
	if got := e.store.rows[d.ID]; got.State != Failed {
		t.Errorf("state %s", got.State)
	}
}

// A file not whole does not come in; a torrent gone comes back once, then fails; a
// download stays with its client; a client not fully set takes nothing.
func TestClientWaits(t *testing.T) {
	e := newEnv(t)
	folder := t.TempDir()
	write(t, filepath.Join(folder, "a.mkv"), "short")
	e.attach(&fakeClient{st: transfer.Status{Ref: "abc", Done: true, Files: []transfer.File{{Path: "a.mkv", Size: 100}}}}, folder)
	d := e.magnet()
	if err := e.run(d); err == nil {
		t.Fatal("a file not whole was accepted")
	}
	if got := e.store.rows[d.ID]; got.State == Completed || got.State == Failed {
		t.Errorf("state %s: it should be tried again", got.State)
	}
	if entries, _ := os.ReadDir(e.root); len(entries) != 0 {
		t.Errorf("in the library: %v", entries)
	}

	e = newEnv(t)
	gone := &fakeClient{st: transfer.Status{Ref: "abc", Missing: true}}
	e.attach(gone, t.TempDir())
	d = e.magnet()
	if err := e.run(d); err == nil {
		t.Fatal("waited for a torrent that is gone")
	}
	if gone.adds != 2 {
		t.Errorf("%d adds", gone.adds)
	}
	if got := e.store.rows[d.ID]; got.State != Failed {
		t.Errorf("state %s", got.State)
	}

	e = newEnv(t)
	e.attach(&fakeClient{}, t.TempDir())
	d = e.magnet()
	row := e.store.rows[d.ID]
	row.RemoteRef = TransmissionModuleID + refSeparator + "abc"
	e.store.rows[d.ID] = row
	if err := e.run(d); err == nil {
		t.Fatal("asked another client")
	}

	e = newEnv(t)
	m := &ClientModule{DebridProgram: stoppedProgram{}, S: e.s}
	m.DebridProgram = namedProgram{QBittorrentModuleID}
	m.Configure(e.ctx, true, map[string]any{"url": "http://x", "local_folder": " "})
	if _, ok := e.s.client(); ok {
		t.Error("attached without a folder")
	}
	m.Configure(e.ctx, true, map[string]any{"url": "http://x", "local_folder": "/x"})
	if _, ok := e.s.client(); !ok {
		t.Error("not attached")
	}
	m.Close()
	if _, ok := e.s.client(); ok {
		t.Error("attached after its end")
	}
}

type namedProgram struct {
	id string
}

func (p namedProgram) Manifest() modules.Manifest                    { return modules.Manifest{ID: p.id} }
func (namedProgram) Configure(context.Context, bool, map[string]any) {}
func (namedProgram) Check(context.Context) error                     { return nil }
func (namedProgram) Unavailable() string                             { return "" }
func (namedProgram) Close()                                          {}
func (namedProgram) Purge(context.Context) error                     { return nil }
func (namedProgram) Call(context.Context, string, any, any) error    { return nil }

// Magnets go to a debrid service first, a client otherwise, and neither means no.
func TestMagnetRoutes(t *testing.T) {
	e := newEnv(t)
	req := Request{Kind: "magnet", Source: testMagnet, Library: e.lib.ID}
	if _, err := e.s.Add(e.ctx, e.adult, req); !errors.Is(err, errTorrents) {
		t.Fatalf("no route: %v", err)
	}
	e.attach(&fakeClient{}, t.TempDir())
	d, err := e.s.Add(e.ctx, e.adult, req)
	if err != nil || d.Route != "client" {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := e.s.Connect(e.ctx, e.admin, "a", "b"); err != nil {
		t.Fatal(err)
	}
	if d, err = e.s.Add(e.ctx, e.adult, req); err != nil || d.Route != "debrid" {
		t.Fatalf("%+v %v", d, err)
	}
	url := Request{Kind: "url", Source: "https://x.example/f.mkv", Library: e.lib.ID, Route: "client"}
	if _, err := e.s.Add(e.ctx, e.adult, url); err == nil {
		t.Fatal("a link through a client")
	}
}

type fakeSearch struct{}

func (fakeSearch) Query(context.Context, indexsearch.Ask) (indexsearch.Answer, error) {
	return indexsearch.Answer{Results: []indexsearch.Result{{Title: "x", Magnet: testMagnet}}}, nil
}

func TestSearchRights(t *testing.T) {
	e := newEnv(t)
	if _, err := e.s.Search(e.ctx, e.adult, indexsearch.Ask{Query: "x"}, false); !errors.Is(err, errNoSearch) {
		t.Fatalf("no module: %v", err)
	}
	e.s.mu.Lock()
	e.s.searcher = fakeSearch{}
	e.s.mu.Unlock()
	if a, err := e.s.Search(e.ctx, e.adult, indexsearch.Ask{Query: " x "}, false); err != nil || len(a.Results) != 1 {
		t.Fatalf("%+v %v", a, err)
	}
	p := e.adult
	p.Policy.DownloadsAllowed = false
	if _, err := e.s.Search(e.ctx, p, indexsearch.Ask{Query: "x"}, false); !errors.Is(err, errForbidden) {
		t.Fatalf("no right: %v", err)
	}
	if _, err := e.s.Search(e.ctx, e.adult, indexsearch.Ask{Query: "  "}, false); err == nil {
		t.Fatal("empty query")
	}
}
