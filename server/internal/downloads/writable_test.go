package downloads

import (
	"net/http"
	"os"
	"runtime"
	"sync/atomic"
	"testing"
)

// A library's folder the server may not write to is said before anything is
// fetched, and the download goes through once the folder is opened.
func TestAFolderClosedToTheServerIsSaidBeforeFetching(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("the rights of a folder do not stop this account")
	}
	for _, auto := range []bool{false, true} {
		e := newEnv(t)
		var asked atomic.Int32
		base := serve(t, func(rw http.ResponseWriter, _ *http.Request) {
			asked.Add(1)
			rw.Header().Set("Content-Type", "video/x-matroska")
			rw.Write([]byte("film"))
		})
		if err := os.Chmod(e.root, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { os.Chmod(e.root, 0o755) })
		run := func(d Download) Download {
			t.Helper()
			d.DestinationAuto = auto
			e.store.rows[d.ID] = d
			got, _ := e.again(d, 1)
			return got
		}
		d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: base + "/Film.2020.mkv", Library: e.lib.ID})
		if err != nil {
			t.Fatal(err)
		}
		asked.Store(0)
		got := run(d)
		if got.State != Failed || got.ErrCode != "library_read_only" {
			t.Fatalf("auto=%v: %s %q %s", auto, got.State, got.ErrCode, got.ErrMsg)
		}
		if n := asked.Load(); n != 0 {
			t.Fatalf("auto=%v: %d requests for a film that could not be filed", auto, n)
		}
		if err := os.Chmod(e.root, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := e.s.Resume(e.ctx, e.adult, d.ID); err != nil {
			t.Fatal(err)
		}
		if got = run(e.store.rows[d.ID]); got.State != Completed {
			t.Fatalf("auto=%v, opened: %s %q %s", auto, got.State, got.ErrCode, got.ErrMsg)
		}
	}
}
