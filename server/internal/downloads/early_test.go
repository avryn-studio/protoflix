package downloads

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"hash/crc32"
	"math/rand/v2"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
)

// inTwo serves body in two halves: the second only once ready says so, or
// after a few seconds. ready reports whether it had to wait for nothing.
func inTwo(t *testing.T, body []byte, cut int, ready func() bool) (link string, early *bool) {
	seen := new(bool)
	link = serve(t, func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Type", "application/octet-stream")
		rw.Header().Set("Content-Length", strconv.Itoa(len(body)))
		rw.Write(body[:cut])
		rw.(http.Flusher).Flush()
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(10 * time.Millisecond) {
			if ready() {
				*seen = true
				break
			}
		}
		rw.Write(body[cut:])
	})
	return link, seen
}

// noise does not compress: no ratio is crossed.
func noise(n int) []byte {
	b := make([]byte, n)
	r := rand.New(rand.NewPCG(1, 2))
	for i := range b {
		b[i] = byte(r.Uint32())
	}
	return b
}

// staged lists what is being taken out early, in the library's staging folder.
func (e *env) staged() []string {
	found, _ := filepath.Glob(filepath.Join(e.root, stagingDir, "*.x*.part"))
	return found
}

// The first file of a ZIP is out before the archive has arrived.
func TestZipIsTakenOutWhileItArrives(t *testing.T) {
	e := archivesEnv(t)
	second := noise(200 << 10)
	body := makeZip(t, entry{name: "a.mkv", data: []byte("first film")}, entry{name: "b.mkv", data: second})
	link, early := inTwo(t, body, len(body)/2, func() bool { return len(e.staged()) > 0 })
	d, err := e.fetch(link+"/two.zip", 1)
	if err != nil || d.State != Completed {
		t.Fatalf("%+v, %v", d, err)
	}
	if !*early {
		t.Fatal("nothing was taken out while the archive arrived")
	}
	if got := e.library(); !slices.Equal(got, []string{"a/a.mkv", "b/b.mkv"}) {
		t.Fatalf("library: %v", got)
	}
	if left := e.staged(); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
	if b, _ := os.ReadFile(filepath.Join(e.root, "b", "b.mkv")); !bytes.Equal(b, second) {
		t.Fatal("second file changed")
	}
}

// The directory at the end has the last word: a local header that names
// another file than the directory does is not what gets filed.
func TestZipDirectoryHasTheLastWord(t *testing.T) {
	e := archivesEnv(t)
	body := makeZip(t, entry{name: "real.mkv", data: []byte("the film")})
	lied := bytes.Replace(body, []byte("real.mkv"), []byte("fake.mkv"), 1) // the local header only: it comes first
	if bytes.Count(lied, []byte("real.mkv")) != 1 {
		t.Fatal("test archive: the directory should still say real.mkv")
	}
	d, err := e.fetch(serveBytes(t, lied)+"/lie.zip", 1)
	if err != nil || d.State != Completed {
		t.Fatalf("%+v, %v", d, err)
	}
	if got := e.library(); !slices.Equal(got, []string{"real/real.mkv"}) {
		t.Fatalf("library: %v", got)
	}
	if left := e.staged(); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
}

// A download that breaks leaves nothing taken out behind.
func TestBrokenDownloadLeavesNothingTakenOut(t *testing.T) {
	e := archivesEnv(t)
	body := makeZip(t, entry{name: "a.mkv", data: []byte("first")}, entry{name: "b.mkv", data: noise(200 << 10)})
	link := serve(t, func(rw http.ResponseWriter, _ *http.Request) {
		rw.Header().Set("Content-Length", strconv.Itoa(len(body)))
		rw.Write(body[:len(body)/2])
		rw.(http.Flusher).Flush()
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end) && len(e.staged()) == 0; time.Sleep(10 * time.Millisecond) {
		}
		panic(http.ErrAbortHandler) // the connection breaks
	})
	d, _ := e.fetch(link+"/cut.zip", 1)
	if d.State == Completed {
		t.Fatalf("%+v", d)
	}
	if left := e.staged(); len(left) != 0 {
		t.Fatalf("left behind: %v", left)
	}
	if _, ok := e.s.earlies.Load(d.ID); ok {
		t.Fatal("early work still registered")
	}
}

// A RAR is read by the module as it arrives; at the end nothing is read again.
func TestRarIsTakenOutWhileItArrives(t *testing.T) {
	f := &fakeRar{entries: []rarEntryOf{plain("01.mkv", "first film"), plain("02.mkv", strings.Repeat("v", 100<<10))}}
	e := rarEnv(t, f)
	body := rarBody()
	link, early := inTwo(t, body, len(body)/2, func() bool { return len(e.staged()) == 2 })
	d, err := e.fetch(link+"/a.rar", 1)
	if err != nil || d.State != Completed {
		t.Fatalf("%+v, %v", d, err)
	}
	if !*early {
		t.Fatal("nothing was taken out while the archive arrived")
	}
	if got := e.library(); !slices.Equal(got, []string{"01/01.mkv", "02/02.mkv"}) {
		t.Fatalf("library: %v", got)
	}
	f.mu.Lock()
	refs := slices.Compact(slices.Clone(f.readRefs))
	f.mu.Unlock()
	if len(refs) != 1 {
		t.Fatalf("read under %d references: the end read again", len(refs))
	}
}

// A stored ZIP with its sizes up front, as most archivers write it.
func TestStoredZipIsTakenOutWhileItArrives(t *testing.T) {
	e := archivesEnv(t)
	one, two := noise(50<<10), noise(300<<10)
	raw := func(name string, data []byte) entry {
		return entry{raw: &zip.FileHeader{Name: name, Method: zip.Store, CRC32: crc32.ChecksumIEEE(data),
			CompressedSize64: uint64(len(data)), UncompressedSize64: uint64(len(data))}, rawFor: data}
	}
	body := makeZip(t, raw("a.mkv", one), raw("b.mkv", two))
	link, early := inTwo(t, body, len(body)/2, func() bool { return len(e.staged()) > 0 })
	d, err := e.fetch(link+"/stored.zip", 1)
	if err != nil || d.State != Completed || !*early {
		t.Fatalf("%+v, %v, early %v", d, err, *early)
	}
	if b, _ := os.ReadFile(filepath.Join(e.root, "b", "b.mkv")); !bytes.Equal(b, two) {
		t.Fatal("second file changed")
	}
}

// A film is written beside its library while it downloads, and moves in with a
// link: nothing waits in the incoming folder, nothing stays hidden after.
func TestFilmIsWrittenBesideItsLibrary(t *testing.T) {
	e := newEnv(t)
	body := noise(300 << 10)
	parts := func() []string {
		found, _ := filepath.Glob(filepath.Join(e.root, stagingDir, "*.part"))
		return found
	}
	link, beside := inTwo(t, body, len(body)/2, func() bool { return len(parts()) == 1 })
	d, err := e.fetch(link+"/Un.Film.2020.1080p.mkv", 1)
	if err != nil || d.State != Completed {
		t.Fatalf("%+v, %v", d, err)
	}
	if !*beside {
		t.Fatal("the partial file was not beside the library")
	}
	if left := e.incomingFiles(); len(left) != 0 {
		t.Fatalf("incoming folder: %v", left)
	}
	if _, err := os.Stat(filepath.Join(e.root, stagingDir)); err == nil {
		t.Fatal("staging folder left")
	}
	if got, _ := os.ReadFile(filepath.Join(e.root, d.ImportedAs)); !bytes.Equal(got, body) {
		t.Fatalf("film changed (%s)", d.ImportedAs)
	}
}

// A stop is resumed from the partial file beside the library.
func TestResumeFindsThePartBesideTheLibrary(t *testing.T) {
	e := newEnv(t)
	body := noise(100 << 10)
	var ranged string
	link := serve(t, func(rw http.ResponseWriter, r *http.Request) {
		ranged = r.Header.Get("Range")
		rw.Header().Set("Content-Type", "video/x-matroska")
		if ranged == "bytes=1000-" {
			rw.Header().Set("Content-Range", "bytes 1000-"+strconv.Itoa(len(body)-1)+"/"+strconv.Itoa(len(body)))
			rw.WriteHeader(http.StatusPartialContent)
			rw.Write(body[1000:])
			return
		}
		rw.Write(body)
	})
	d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: link + "/Film.2021.mkv", Library: e.lib.ID})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(e.root, stagingDir)
	os.MkdirAll(dir, 0o750)
	if err := os.WriteFile(filepath.Join(dir, d.ID.String()+".part"), body[:1000], 0o640); err != nil {
		t.Fatal(err)
	}
	pl, _ := json.Marshal(fetchPayload{DownloadID: id.Encode(id.Download, d.ID)})
	if _, err := e.s.handleFetch(e.ctx, jobs.Lease{Payload: pl, Attempt: 2, MaxAttempts: 8}, func(float64) {}); err != nil {
		t.Fatal(err)
	}
	d = e.store.rows[d.ID]
	if ranged != "bytes=1000-" || d.State != Completed {
		t.Fatalf("range %q, %+v", ranged, d)
	}
	if got, _ := os.ReadFile(filepath.Join(e.root, d.ImportedAs)); !bytes.Equal(got, body) {
		t.Fatal("film changed")
	}
}
