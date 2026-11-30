package downloads

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"protoflix/server/internal/downloads/ytmusicwire"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/platform/id"
)

// fakeYTMusic plays the YouTube Music module.
type fakeYTMusic struct {
	dir    string
	calls  []string
	links  []string
	status func(n int) (ytmusicwire.Status, error)
	n      int
	erased []string
}

func (f *fakeYTMusic) Manifest() modules.Manifest                      { return modules.Manifest{ID: ytmusicwire.ModuleID} }
func (f *fakeYTMusic) Configure(context.Context, bool, map[string]any) {}
func (f *fakeYTMusic) Check(context.Context) error                     { return nil }
func (f *fakeYTMusic) Unavailable() string                             { return "" }
func (f *fakeYTMusic) Purge(context.Context) error                     { return nil }
func (f *fakeYTMusic) Close()                                          {}
func (f *fakeYTMusic) DataDir() string                                 { return f.dir }
func (f *fakeYTMusic) Call(_ context.Context, method string, params, result any) error {
	f.calls = append(f.calls, method)
	b, _ := json.Marshal(params)
	switch method {
	case ytmusicwire.MethodAdd, ytmusicwire.MethodStatus:
		if method == ytmusicwire.MethodAdd {
			var r ytmusicwire.AddRequest
			_ = json.Unmarshal(b, &r)
			f.links = append(f.links, r.Link)
		}
		f.n++
		st, err := f.status(f.n)
		*(result.(*ytmusicwire.Status)) = st
		return err
	case ytmusicwire.MethodPage:
		var r ytmusicwire.PageRequest
		_ = json.Unmarshal(b, &r)
		switch r.ID {
		case "MPREb_x":
			*(result.(*ytmusicwire.Page)) = ytmusicwire.Page{Item: ytmusicwire.Item{Kind: ytmusicwire.KindAlbum, ID: r.ID, Title: "Feu"}}
		case "bad":
			return &protocol.Error{Code: ytmusicwire.CodeBadLink, Message: "not a page"}
		case "gone":
			return &protocol.Error{Code: ytmusicwire.CodeRefused, Message: "removed"}
		default:
			return &protocol.Error{Code: protocol.CodeUnavailable, Message: "timeout"}
		}
	case ytmusicwire.MethodStop:
		var r ytmusicwire.RefRequest
		_ = json.Unmarshal(b, &r)
		if r.Delete {
			f.erased = append(f.erased, r.Ref)
		}
	}
	return nil
}

func (f *fakeYTMusic) file(t *testing.T, rel string, size int) ytmusicwire.File {
	t.Helper()
	p := filepath.Join(f.dir, ytmusicwire.Folder, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, make([]byte, size), 0o600); err != nil {
		t.Fatal(err)
	}
	return ytmusicwire.File{Path: rel, Size: int64(size)}
}

const ytLink = "https://music.youtube.com/browse/MPREb_dcYZhAh5urI"

func withYTMusic(t *testing.T, e *env) *fakeYTMusic {
	t.Helper()
	f := &fakeYTMusic{dir: t.TempDir()}
	m := &YTMusicModule{TorrentProgram: f, S: e.s}
	m.Configure(context.Background(), true, nil)
	return f
}

func (e *env) runYT(t *testing.T, r Request) (Download, error) {
	t.Helper()
	d, err := e.s.Add(e.ctx, e.adult, r)
	if err != nil {
		t.Fatal(err)
	}
	pl, _ := json.Marshal(fetchPayload{DownloadID: id.Encode(id.Download, d.ID)})
	_, herr := e.s.handleFetch(e.ctx, jobs.Lease{Payload: pl, Attempt: 1, MaxAttempts: 8}, func(float64) {})
	return e.store.rows[d.ID], herr
}

func TestYouTubeLinkWithoutTheModule(t *testing.T) {
	e := newEnv(t)
	if _, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: ytLink, Library: e.lib.ID}); err != errYTMusic {
		t.Errorf("%v", err)
	}
}

func TestYouTubeLinkNeverGoesToDebrid(t *testing.T) {
	e := newEnv(t)
	withYTMusic(t, e)
	if _, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: ytLink, Library: e.lib.ID, Route: "debrid"}); err == nil {
		t.Fatal("a YouTube link was sent to the debrid service")
	}
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: ytLink, Library: e.lib.ID})
	if err != nil || d.Route != "direct" {
		t.Errorf("%+v %v", d, err)
	}
}

func (f *fakeYTMusic) tagged(t *testing.T, rel, tags string) ytmusicwire.File {
	t.Helper()
	p := filepath.Join(f.dir, ytmusicwire.Folder, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(tags), 0o600); err != nil {
		t.Fatal(err)
	}
	return ytmusicwire.File{Path: rel, Size: int64(len(tags))}
}

func TestYouTubeAlbumReachesTheLibrary(t *testing.T) {
	e, music, _ := musicEnv(t)
	f := withYTMusic(t, e)
	t1 := f.tagged(t, "r1/Artiste/Album/01 - Un.opus", "artist=Artiste;album_artist=Artiste;album=Album;title=Un;track=1;date=1987")
	t2 := f.tagged(t, "r1/Artiste/Album/02 - Deux.opus", "artist=Artiste;album_artist=Artiste;album=Album;title=Deux;track=2;date=1987")
	f.status = func(n int) (ytmusicwire.Status, error) {
		// Files come one by one: none before the fetch is whole.
		s := ytmusicwire.Status{Ref: "r1", Name: "Album", HasInfo: true, Size: 400, Done: 50}
		if n >= 2 {
			s.Size, s.Done, s.Complete, s.Files = t1.Size+t2.Size, t1.Size+t2.Size, true, []ytmusicwire.File{t1, t2}
		}
		return s, nil
	}
	d, err := e.runYT(t, Request{Kind: "url", Source: ytLink, Library: music.ID})
	if err != nil || d.State != Completed {
		t.Fatalf("%+v %v, calls %v", d, err, f.calls)
	}
	if len(f.links) != 1 || f.links[0] != ytLink || d.RemoteRef != "r1" {
		t.Errorf("links %v, %+v", f.links, d)
	}
	root := music.Sources[0].Root
	for _, rel := range []string{"Artiste/Album/01 - Un.opus", "Artiste/Album/02 - Deux.opus"} {
		if _, err := os.Stat(filepath.Join(root, filepath.FromSlash(rel))); err != nil {
			var got []string
			_ = filepath.WalkDir(root, func(p string, de os.DirEntry, _ error) error {
				if de != nil && !de.IsDir() {
					got = append(got, p)
				}
				return nil
			})
			t.Errorf("%s: %v; the library holds %v", rel, err, got)
		}
	}
	if len(f.erased) != 1 {
		t.Errorf("module's copy kept: %v, calls %v", f.erased, f.calls)
	}
}

func TestYouTubeRefusalIsNotRetried(t *testing.T) {
	e := newEnv(t)
	f := withYTMusic(t, e)
	f.status = func(int) (ytmusicwire.Status, error) {
		return ytmusicwire.Status{}, &protocol.Error{Code: ytmusicwire.CodeRefused, Message: "Vidéo privée"}
	}
	_, err := e.runYT(t, Request{Kind: "url", Source: "https://www.youtube.com/watch?v=abc", Library: e.lib.ID})
	var je *jobs.JobError
	if !errors.As(err, &je) || je.Retryable || je.Code != ytmusicwire.CodeRefused {
		t.Errorf("%v", err)
	}
}

func TestYouTubeLinks(t *testing.T) {
	for link, want := range map[string]bool{
		"https://music.youtube.com/watch?v=dQw4w9WgXcQ":                    true,
		"https://music.youtube.com/playlist?list=OLAK5uy_l1m0thk3g31NmIIz": true,
		"https://music.youtube.com/browse/MPREb_dcYZhAh5urI":               true,
		"https://www.youtube.com/watch?v=dQw4w9WgXcQ":                      true,
		"https://youtube.com/playlist?list=PLRBp0Fe2Gpgmgo":                true,
		"https://youtu.be/dQw4w9WgXcQ":                                     true,
		"https://www.youtube.com/shorts/abc":                               true,
		"https://www.youtube.com/":                                         false,
		"https://www.youtube.com/watch":                                    false,
		"https://youtu.be/":                                                false,
		"https://www.youtube.com/@chaine":                                  false,
		"https://example.com/watch?v=x":                                    false,
		"ftp://music.youtube.com/watch?v=x":                                false,
	} {
		if got := ytmusicwire.IsLink(link); got != want {
			t.Errorf("%s: %v", link, got)
		}
	}
}

// The music page's catalogue goes through the module; its refusals become
// the API's (ADR 0051).
func TestYouTubeMusicCatalogue(t *testing.T) {
	e := newEnv(t)
	var p ytmusicwire.Page
	if err := e.s.YouTubeMusic(e.ctx, ytmusicwire.MethodPage, ytmusicwire.PageRequest{ID: "MPREb_x"}, &p); err != errYTMusic {
		t.Fatalf("without the module: %v", err)
	}
	withYTMusic(t, e)
	if err := e.s.YouTubeMusic(e.ctx, ytmusicwire.MethodPage, ytmusicwire.PageRequest{ID: "MPREb_x"}, &p); err != nil || p.Title != "Feu" {
		t.Fatalf("%+v %v", p, err)
	}
	for id, want := range map[string]int{"bad": 400, "gone": 404, "slow": 502} {
		var de *Error
		err := e.s.YouTubeMusic(e.ctx, ytmusicwire.MethodPage, ytmusicwire.PageRequest{ID: id}, &p)
		if !errors.As(err, &de) || de.HTTPStatus() != want {
			t.Errorf("%s: %v, want %d", id, err, want)
		}
	}
}

// A download of the module says it came from YouTube; others say nothing.
func TestYouTubeOrigin(t *testing.T) {
	if v := ToView(Download{Route: "direct", SourceKind: "url", Source: ytLink}); v.Origin != "youtube" {
		t.Errorf("%q", v.Origin)
	}
	if v := ToView(Download{Route: "direct", SourceKind: "url", Source: "https://example.org/a.flac"}); v.Origin != "" {
		t.Errorf("%q", v.Origin)
	}
}

// As the list reads them: the link stays sealed.
func TestYouTubeOriginFromTheList(t *testing.T) {
	e, music, _ := musicEnv(t)
	f := withYTMusic(t, e)
	one := f.tagged(t, "r9/Artiste/Single/Un.opus", "artist=Artiste;album=Single;title=Un;youtube=zzzzzzzzzz9")
	f.status = func(int) (ytmusicwire.Status, error) {
		return ytmusicwire.Status{Ref: "r9", Size: one.Size, Done: one.Size, Complete: true, Files: []ytmusicwire.File{one}}, nil
	}
	if _, err := e.runYT(t, Request{Kind: "url", Source: ytLink, Library: music.ID}); err != nil {
		t.Fatal(err)
	}
	list, err := e.s.o.Store.List(e.ctx, nil)
	if err != nil || len(list) != 1 {
		t.Fatalf("%v %v", list, err)
	}
	d := list[0]
	d.Source = "" // the database's list never opens it (sqlstore: source_sealed)
	if v := ToView(d); v.Origin != "youtube" {
		t.Errorf("origin %q", v.Origin)
	}
	if v := ToView(Download{Route: "direct", SourceKind: "url"}); v.Origin != "" {
		t.Errorf("a plain link: %q", v.Origin)
	}
}
