package downloads

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"protoflix/server/internal/downloads/torrentwire"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/platform/id"
)

// fakeProgram plays the module: after one status it says the torrent is whole.
type fakeProgram struct {
	dir    string
	calls  []string
	status func(n int) torrentwire.Status
	n      int
	erased []string
}

func (f *fakeProgram) Manifest() modules.Manifest                      { return modules.Manifest{ID: torrentwire.ModuleID} }
func (f *fakeProgram) Configure(context.Context, bool, map[string]any) {}
func (f *fakeProgram) Check(context.Context) error                     { return nil }
func (f *fakeProgram) Unavailable() string                             { return "" }
func (f *fakeProgram) Purge(context.Context) error                     { return nil }
func (f *fakeProgram) Close()                                          {}
func (f *fakeProgram) DataDir() string                                 { return f.dir }
func (f *fakeProgram) Call(_ context.Context, method string, params, result any) error {
	f.calls = append(f.calls, method)
	switch method {
	case torrentwire.MethodAdd, torrentwire.MethodStatus:
		f.n++
		*(result.(*torrentwire.Status)) = f.status(f.n)
	case torrentwire.MethodStop:
		b, _ := json.Marshal(params)
		var r torrentwire.RefRequest
		_ = json.Unmarshal(b, &r)
		if r.Delete {
			f.erased = append(f.erased, r.Ref)
		}
	}
	return nil
}

func (f *fakeProgram) file(t *testing.T, rel string, size int) torrentwire.File {
	t.Helper()
	p := filepath.Join(f.dir, torrentwire.Folder, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
	return torrentwire.File{Path: rel, Size: int64(size)}
}

const magnet = "magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567&dn=Film"

func (e *env) runMagnet(t *testing.T) (Download, error) {
	t.Helper()
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "magnet", Source: magnet, Library: e.lib.ID})
	if err != nil {
		t.Fatal(err)
	}
	pl, _ := json.Marshal(fetchPayload{DownloadID: id.Encode(id.Download, d.ID)})
	_, herr := e.s.handleFetch(e.ctx, jobs.Lease{Payload: pl, Attempt: 1, MaxAttempts: 8}, func(float64) {})
	return e.store.rows[d.ID], herr
}

func withProgram(t *testing.T, e *env) *fakeProgram {
	t.Helper()
	f := &fakeProgram{dir: t.TempDir()}
	m := &TorrentModule{TorrentProgram: f, S: e.s}
	m.Configure(context.Background(), true, nil)
	return f
}

func TestMagnetWithoutTheModule(t *testing.T) {
	e := newEnv(t)
	e.s.setDebrid(false)
	if _, err := e.s.Add(e.ctx, e.adult, Request{Kind: "magnet", Source: magnet, Library: e.lib.ID}); err != errTorrents {
		t.Errorf("%v", err)
	}
}

func TestTorrentReachesTheLibrary(t *testing.T) {
	e := newEnv(t)
	f := withProgram(t, e)
	ep1 := f.file(t, "aa/Série/E01.mkv", 2000)
	ep2 := f.file(t, "aa/Série/E02.mkv", 3000)
	f.status = func(n int) torrentwire.Status {
		s := torrentwire.Status{Ref: "aa", Name: "Série", HasInfo: true, Size: 5000, Done: 1000, Files: []torrentwire.File{ep1, ep2}}
		if n >= 2 {
			s.Done, s.Complete = 5000, true
		}
		return s
	}
	d, err := e.runMagnet(t)
	if err != nil || d.State != Completed {
		t.Fatalf("%+v %v", d, err)
	}
	if d.Route != "direct" || d.RemoteRef != "aa" {
		t.Errorf("%+v", d)
	}
	for name, size := range map[string]int64{"E01.mkv": 2000, "E02.mkv": 3000} {
		st, err := os.Stat(filepath.Join(e.root, filed(name)))
		if err != nil || st.Size() != size {
			t.Errorf("%s: %v %v", name, st, err)
		}
	}
	if len(f.erased) != 1 {
		t.Errorf("module's copy kept: %v, calls %v", f.erased, f.calls)
	}
}

func TestTooLargeStopsATorrentEarly(t *testing.T) {
	e := newEnv(t)
	e.s.setLimits(1000, 0)
	f := withProgram(t, e)
	f.status = func(int) torrentwire.Status {
		return torrentwire.Status{Ref: "aa", Name: "Gros", HasInfo: true, Size: 5000, Files: []torrentwire.File{{Path: "aa/gros.mkv", Size: 5000}}}
	}
	d, err := e.runMagnet(t)
	if d.State != Failed || d.ErrCode != "too_large" || err == nil {
		t.Fatalf("%+v %v", d, err)
	}
	if len(f.erased) != 1 {
		t.Errorf("not erased: %v", f.calls)
	}
}

func TestTorrentWithoutMedia(t *testing.T) {
	e := newEnv(t)
	f := withProgram(t, e)
	f.status = func(int) torrentwire.Status {
		return torrentwire.Status{Ref: "aa", Name: "Rien", HasInfo: true}
	}
	d, _ := e.runMagnet(t)
	if d.State != Failed || d.ErrCode != "not_media" {
		t.Errorf("%+v", d)
	}
}

// A compromised module must not make the server move anything of its own.
func TestClaimRefusesWhatAModuleCouldPlant(t *testing.T) {
	e := newEnv(t)
	f := withProgram(t, e)
	base := filepath.Join(f.dir, torrentwire.Folder)
	secret := filepath.Join(t.TempDir(), "protoflix.db")
	if err := os.WriteFile(secret, []byte("la base du serveur"), 0o600); err != nil {
		t.Fatal(err)
	}
	size := int64(len("la base du serveur"))
	ok := f.file(t, "aa/bon.mkv", 10)
	for name, file := range map[string]torrentwire.File{
		"out of the folder": {Path: "../../secret", Size: size},
		"absolute":          {Path: secret, Size: size},
		"parent":            {Path: "aa/../../x", Size: 1},
		"wrong size":        {Path: "aa/bon.mkv", Size: 11},
		"missing":           {Path: "aa/absent.mkv", Size: 1},
		"a folder":          {Path: "aa", Size: 0},
	} {
		if _, err := e.s.claim(base, file, id.New(), 0); err == nil {
			t.Errorf("%s accepted", name)
		}
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(secret, filepath.Join(base, "aa", "lien.mkv")); err != nil {
			t.Fatal(err)
		}
		if _, err := e.s.claim(base, torrentwire.File{Path: "aa/lien.mkv", Size: size}, id.New(), 0); err == nil {
			t.Error("a link accepted")
		}
		if err := os.Symlink(filepath.Dir(secret), filepath.Join(base, "dossier")); err != nil {
			t.Fatal(err)
		}
		if _, err := e.s.claim(base, torrentwire.File{Path: "dossier/protoflix.db", Size: size}, id.New(), 0); err == nil {
			t.Error("a link to a folder accepted")
		}
		if err := os.Link(secret, filepath.Join(base, "aa", "second.mkv")); err != nil {
			t.Fatal(err)
		}
		if _, err := e.s.claim(base, torrentwire.File{Path: "aa/second.mkv", Size: size}, id.New(), 0); err == nil {
			t.Error("a second name accepted")
		}
	}
	if b, err := os.ReadFile(secret); err != nil || !strings.Contains(string(b), "base") {
		t.Errorf("the secret moved: %v", err)
	}
	if to, err := e.s.claim(base, ok, id.New(), 0); err != nil {
		t.Errorf("the honest file: %v", err)
	} else if st, err := os.Stat(to); err != nil || st.Size() != 10 {
		t.Errorf("%v %v", st, err)
	}
}

func TestBadMagnetIsNotRetried(t *testing.T) {
	var err error = &protocol.Error{Code: torrentwire.CodeBadMagnet, Message: "x"}
	if got := torrentError(err); !strings.Contains(got.Error(), "illisible") {
		t.Errorf("%v", got)
	}
}

// The module's count of peers reaches the download while it downloads, and
// leaves with the fetch.
func TestTorrentPeersReachTheView(t *testing.T) {
	e := newEnv(t)
	f := withProgram(t, e)
	ep := f.file(t, "aa/Film.mkv", 2000)
	var seen *int
	f.status = func(n int) torrentwire.Status {
		s := torrentwire.Status{Ref: "aa", Name: "Film", HasInfo: true, Size: 2000, Done: 500, Peers: 7, Files: []torrentwire.File{ep}}
		if n == 2 {
			for _, d := range e.store.rows {
				seen = e.s.View(d).Peers
			}
		}
		if n >= 2 {
			s.Done, s.Complete = 2000, true
		}
		return s
	}
	d, err := e.runMagnet(t)
	if err != nil || d.State != Completed {
		t.Fatalf("%+v %v", d, err)
	}
	if seen == nil || *seen != 7 {
		t.Errorf("peers while downloading: %v", seen)
	}
	if p := e.s.View(d).Peers; p != nil {
		t.Errorf("peers once done: %d", *p)
	}
}
