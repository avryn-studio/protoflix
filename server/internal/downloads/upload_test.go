package downloads

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/jobs"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// dropped is one file of a drop, as the browser has it.
type dropped struct {
	path string
	data []byte
}

func uploadFiles(files []dropped) []UploadFile {
	out := make([]UploadFile, len(files))
	for i, f := range files {
		out[i] = UploadFile{Path: f.path, Size: int64(len(f.data))}
	}
	return out
}

// runJob runs a download's job once, as the queue would.
func (e *env) runDrop(d Download) (Download, error) {
	e.t.Helper()
	pl, _ := json.Marshal(fetchPayload{DownloadID: id.Encode(id.Download, d.ID)})
	_, err := e.s.handleFetch(e.ctx, jobs.Lease{Payload: pl, Attempt: 1, MaxAttempts: 8}, func(float64) {})
	return e.store.rows[d.ID], err
}

// drop announces files to lib, sends them in pieces of piece bytes, and runs
// the job once they are whole.
func (e *env) drop(p identity.Principal, lib id.ID, piece int, files ...dropped) (Download, error) {
	e.t.Helper()
	d, states, err := e.s.Announce(e.ctx, p, UploadRequest{Library: lib, Files: uploadFiles(files)})
	if err != nil {
		return Download{}, err
	}
	if len(states) != len(files) {
		e.t.Fatalf("states: %+v", states)
	}
	whole := false
	for n, f := range files {
		for off := 0; off < len(f.data); off += piece {
			end := min(off+piece, len(f.data))
			st, done, err := e.s.Append(e.ctx, p, d.ID, n, int64(off), bytes.NewReader(f.data[off:end]))
			if err != nil {
				e.t.Fatalf("file %d at %d: %v", n, off, err)
			}
			if st.Offset != int64(end) {
				e.t.Fatalf("file %d: offset %d, want %d", n, st.Offset, end)
			}
			whole = done
		}
	}
	if !whole {
		e.t.Fatalf("the drop never became whole: %+v", e.store.rows[d.ID])
	}
	if got := e.store.rows[d.ID]; got.State != Queued {
		e.t.Fatalf("whole but %s", got.State)
	}
	return e.runDrop(d)
}

func codeOf(err error) string {
	var de *Error
	if errors.As(err, &de) {
		return de.Code
	}
	return ""
}

// A film dropped on the films page lands in its library, filed like a download.
func TestDroppedFilmIsFiled(t *testing.T) {
	e := newEnv(t)
	d, err := e.drop(e.adult, e.lib.ID, 3, dropped{"Le Film (2020).mkv", []byte("une vidéo")})
	if err != nil || d.State != Completed || d.SourceKind != SourceUpload {
		t.Fatalf("%+v, %v", d, err)
	}
	if got := e.library(); !slices.Equal(got, []string{"Le Film (2020)/Le Film (2020).mkv"}) {
		t.Fatalf("library: %v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(e.root, "Le Film (2020)", "Le Film (2020).mkv")); string(b) != "une vidéo" {
		t.Fatalf("content: %q", b)
	}
	if len(e.incomingFiles()) != 0 {
		t.Fatalf("incoming: %v", e.incomingFiles())
	}
	if left, _ := filepath.Glob(filepath.Join(e.root, stagingDir, "*")); len(left) != 0 {
		t.Fatalf("left in the staging folder: %v", left)
	}
}

// What arrives is written beside the library, under the server's own name:
// filing it is a link, never a copy between two mounts.
func TestDropIsWrittenBesideItsLibrary(t *testing.T) {
	e := newEnv(t)
	d, _, err := e.s.Announce(e.ctx, e.adult, UploadRequest{Library: e.lib.ID, Files: []UploadFile{{Path: "a.mkv", Size: 10}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.s.Append(e.ctx, e.adult, d.ID, 0, 0, strings.NewReader("01234")); err != nil {
		t.Fatal(err)
	}
	want := uploadPart(filepath.Join(e.root, stagingDir), d.ID, 0)
	if b, err := os.ReadFile(want); err != nil || string(b) != "01234" {
		t.Fatalf("%q, %v", b, err)
	}
	if got := e.store.rows[d.ID]; got.State != Downloading || got.BytesDone != 5 || *got.BytesTotal != 10 {
		t.Fatalf("%+v", got)
	}
	// Deleting it in the queue takes what arrived away.
	if err := e.s.Delete(e.ctx, e.adult, d.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(want); !os.IsNotExist(err) {
		t.Fatalf("still there: %v", err)
	}
}

// An album's folder is one download, filed under Artist/Album.
func TestDroppedAlbumFolderIsFiled(t *testing.T) {
	e, music, _ := musicEnv(t)
	d, err := e.drop(e.adult, music.ID, 4,
		dropped{"Mon Album/01 - Intro.mp3", []byte("album_artist=Lova;artist=Lova;album=Mon Album")},
		dropped{"Mon Album/02 - Suite.mp3", []byte("artist=Lova;album=Mon Album")},
		dropped{"Mon Album/cover.jpg", []byte("jpeg")},
	)
	if err != nil || d.State != Completed || d.Name != "Mon Album" {
		t.Fatalf("%+v, %v", d, err)
	}
	want := []string{"Lova/Mon Album/01 - Intro.mp3", "Lova/Mon Album/02 - Suite.mp3"}
	if got := files(t, music.Sources[0].Root); !slices.Equal(got, want) {
		t.Fatalf("music: %v", got)
	}
	if left, _ := filepath.Glob(filepath.Join(music.Sources[0].Root, stagingDir, "*")); len(left) != 0 {
		t.Fatalf("left: %v", left)
	}
}

// A ZIP dropped is taken out like a downloaded one, its films kept.
func TestDroppedArchiveIsTakenOut(t *testing.T) {
	e := archivesEnv(t)
	body := makeZip(t, entry{name: "Big Buck Bunny (2008).mkv", data: noise(300 << 10)}, entry{name: "lisez-moi.txt", data: []byte("x")})
	d, err := e.drop(e.adult, e.lib.ID, 64<<10, dropped{"bbb.zip", body})
	if err != nil || d.State != Completed {
		t.Fatalf("%+v, %v", d, err)
	}
	if got := e.library(); !slices.Equal(got, []string{"Big Buck Bunny (2008)/Big Buck Bunny (2008).mkv"}) {
		t.Fatalf("library: %v", got)
	}
	if left, _ := filepath.Glob(filepath.Join(e.root, stagingDir, "*")); len(left) != 0 {
		t.Fatalf("left: %v", left)
	}
}

// The paths a browser sends never become paths: one that tries to leave its
// folder refuses the whole drop, before a byte is written.
func TestDropPathsThatLeaveAreRefused(t *testing.T) {
	e := newEnv(t)
	for _, p := range []string{"../film.mkv", "a/../../film.mkv", "/etc/film.mkv", `C:\film.mkv`, "c:film.mkv", "a\x00b.mkv",
		`..\..\film.mkv`, "//server/share/film.mkv", "", "dossier/", strings.Repeat("a/", 40) + "f.mkv"} {
		_, _, err := e.s.Announce(e.ctx, e.adult, UploadRequest{Library: e.lib.ID, Files: []UploadFile{{Path: "ok.mkv", Size: 1}, {Path: p, Size: 1}}})
		if code := codeOf(err); code != "upload_unsafe" {
			t.Errorf("%q: %v (%s)", p, err, code)
		}
	}
	if len(e.store.rows) != 0 {
		t.Fatalf("downloads created: %d", len(e.store.rows))
	}
	// A name with strange characters is made safe, never refused for that.
	d, err := e.drop(e.adult, e.lib.ID, 100, dropped{`Sous/dossier/Film: <la suite> (2021).mkv`, []byte("v")})
	if err != nil || d.State != Completed {
		t.Fatalf("%+v, %v", d, err)
	}
	for _, f := range e.library() {
		if strings.ContainsAny(f, `<>:`) {
			t.Fatalf("unsafe name filed: %q", f)
		}
	}
}

// Sizes: announced above the module's limit, refused; more bytes than
// announced, refused, and nothing kept past the size.
func TestDropSizesAreBounded(t *testing.T) {
	e := newEnv(t)
	e.s.setLimits(100, 0)
	_, _, err := e.s.Announce(e.ctx, e.adult, UploadRequest{Library: e.lib.ID, Files: []UploadFile{{Path: "a.mkv", Size: 101}}})
	if codeOf(err) != "too_large" {
		t.Fatalf("too large: %v", err)
	}
	_, _, err = e.s.Announce(e.ctx, e.adult, UploadRequest{Library: e.lib.ID, Files: []UploadFile{{Path: "a.mkv", Size: 0}}})
	if codeOf(err) != "validation_failed" {
		t.Fatalf("empty: %v", err)
	}
	many := make([]UploadFile, maxUploadFiles+1)
	for i := range many {
		many[i] = UploadFile{Path: "d/" + strings.Repeat("x", i%50) + id.New().String() + ".mkv", Size: 1}
	}
	if _, _, err = e.s.Announce(e.ctx, e.adult, UploadRequest{Library: e.lib.ID, Files: many}); codeOf(err) != "validation_failed" {
		t.Fatalf("many: %v", err)
	}
	d, _, err := e.s.Announce(e.ctx, e.adult, UploadRequest{Library: e.lib.ID, Files: []UploadFile{{Path: "a.mkv", Size: 4}}})
	if err != nil {
		t.Fatal(err)
	}
	st, done, err := e.s.Append(e.ctx, e.adult, d.ID, 0, 0, strings.NewReader("123456789"))
	if codeOf(err) != "upload_too_long" || done || st.Offset != 4 {
		t.Fatalf("%+v %v %v", st, done, err)
	}
	if b, _ := os.ReadFile(uploadPart(filepath.Join(e.root, stagingDir), d.ID, 0)); string(b) != "1234" {
		t.Fatalf("kept: %q", b)
	}
	if e.store.rows[d.ID].State == Queued {
		t.Fatal("a drop with too many bytes went on")
	}
	// The disk's reserve counts what is still to come.
	e.s.setLimits(1<<30, 1000)
	e.s.free = func(string) (int64, bool) { return 1500, true }
	_, _, err = e.s.Announce(e.ctx, e.adult, UploadRequest{Library: e.lib.ID, Files: []UploadFile{{Path: "b.mkv", Size: 600}}})
	if codeOf(err) != "disk_full" {
		t.Fatalf("reserve: %v", err)
	}
}

// A piece sent at the wrong offset says where the server stands; a cut drop
// goes on from there, a silent one waits in pause and resumes with the bytes.
func TestDropResumes(t *testing.T) {
	e := newEnv(t)
	d, _, err := e.s.Announce(e.ctx, e.adult, UploadRequest{Library: e.lib.ID, Files: []UploadFile{{Path: "Film.mkv", Size: 6}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.s.Append(e.ctx, e.adult, d.ID, 0, 0, strings.NewReader("abc")); err != nil {
		t.Fatal(err)
	}
	st, _, err := e.s.Append(e.ctx, e.adult, d.ID, 0, 0, strings.NewReader("abc"))
	if codeOf(err) != "upload_offset_mismatch" || st.Offset != 3 {
		t.Fatalf("%+v %v", st, err)
	}
	if st, err := e.s.UploadOffset(e.ctx, e.adult, d.ID, 0); err != nil || st.Offset != 3 || st.Size != 6 {
		t.Fatalf("%+v %v", st, err)
	}
	e.s.idle(d.ID) // the browser went away
	if got := e.store.rows[d.ID]; got.State != Paused || got.ErrCode != uploadWaitCode {
		t.Fatalf("%+v", got)
	}
	st, done, err := e.s.Append(e.ctx, e.adult, d.ID, 0, 3, strings.NewReader("def"))
	if err != nil || !done || st.Offset != 6 {
		t.Fatalf("%+v %v %v", st, done, err)
	}
	if got, err := e.runDrop(d); err != nil || got.State != Completed {
		t.Fatalf("%+v %v", got, err)
	}
	// Paused in the queue: pieces are refused until it is resumed.
	d2, _, _ := e.s.Announce(e.ctx, e.adult, UploadRequest{Library: e.lib.ID, Files: []UploadFile{{Path: "Autre.mkv", Size: 2}}})
	if _, err := e.s.Pause(e.ctx, e.adult, d2.ID); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.s.Append(e.ctx, e.adult, d2.ID, 0, 0, strings.NewReader("xy")); codeOf(err) != "download_paused" {
		t.Fatalf("paused: %v", err)
	}
	// Resumed before its bytes: its job waits for them, the browser sends them.
	if _, err := e.s.Resume(e.ctx, e.adult, d2.ID); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.runDrop(d2); got.State != Paused || got.ErrCode != uploadWaitCode {
		t.Fatalf("%+v", got)
	}
	if _, done, err := e.s.Append(e.ctx, e.adult, d2.ID, 0, 0, strings.NewReader("xy")); err != nil || !done {
		t.Fatalf("%v %v", done, err)
	}
}

// A file whose bytes are no video nor sound does not enter the library, and
// what arrived is removed.
func TestDroppedTrapIsRefused(t *testing.T) {
	e := newEnv(t)
	e.s.o.Probe = fakeProbe{err: ma.ErrUnreadable}
	d, err := e.drop(e.adult, e.lib.ID, 100, dropped{"Film.mkv", []byte("#!/bin/sh\nrm -rf /\n")})
	var je *jobs.JobError
	if !errors.As(err, &je) || je.Code != "not_media" || d.State != Failed {
		t.Fatalf("%+v, %v", d, err)
	}
	if len(e.library()) != 0 {
		t.Fatalf("library: %v", e.library())
	}
	if left, _ := filepath.Glob(filepath.Join(e.root, stagingDir, "*")); len(left) != 0 {
		t.Fatalf("left: %v", left)
	}
	// In a folder, the trap is left out and the others come in.
	e.s.o.Probe = trapProbe{}
	d, err = e.drop(e.adult, e.lib.ID, 100, dropped{"Pack/Bon (2001).mkv", []byte("v")}, dropped{"Pack/Piège (2002).mkv", []byte("MZ")})
	if err != nil || d.State != Completed {
		t.Fatalf("%+v, %v", d, err)
	}
	if got := e.library(); !slices.Equal(got, []string{"Bon (2001)/Bon (2001).mkv"}) {
		t.Fatalf("library: %v", got)
	}
}

// trapProbe refuses a file that starts with MZ (a Windows program).
type trapProbe struct{}

func (trapProbe) Probe(_ context.Context, root *storage.Root, name string) (ma.Analysis, error) {
	b, err := fs.ReadFile(root.FS(), name)
	if err != nil || bytes.HasPrefix(b, []byte("MZ")) {
		return ma.Analysis{}, ma.ErrUnreadable
	}
	return ma.Analysis{Streams: []ma.Stream{{Kind: ma.Video}}}, nil
}

// Rights: the same as a download's.
func TestDropRights(t *testing.T) {
	e := newEnv(t)
	if _, err := e.libs.SetAcceptsDownloads(e.ctx, e.admin, e.lib.ID, false); err != nil {
		t.Fatal(err)
	}
	f := []UploadFile{{Path: "a.mkv", Size: 1}}
	if _, _, err := e.s.Announce(e.ctx, e.adult, UploadRequest{Library: e.lib.ID, Files: f}); codeOf(err) != "destination_not_allowed" {
		t.Fatalf("closed library: %v", err)
	}
	if _, _, err := e.s.Announce(e.ctx, e.admin, UploadRequest{Library: e.lib.ID, Files: f}); err != nil {
		t.Fatalf("the administrator may: %v", err)
	}
	none := e.adult
	none.Policy.DownloadsAllowed = false
	if _, _, err := e.s.Announce(e.ctx, none, UploadRequest{Library: e.lib.ID, Files: f}); codeOf(err) != "forbidden" {
		t.Fatalf("no right: %v", err)
	}
	// Someone else's drop is not found.
	if _, err := e.libs.SetAcceptsDownloads(e.ctx, e.admin, e.lib.ID, true); err != nil {
		t.Fatal(err)
	}
	d, _, err := e.s.Announce(e.ctx, e.adult, UploadRequest{Library: e.lib.ID, Files: f})
	if err != nil {
		t.Fatal(err)
	}
	other := e.adult
	other.AccountID = id.New()
	if _, _, err := e.s.Append(e.ctx, other, d.ID, 0, 0, strings.NewReader("x")); codeOf(err) != "not_found" {
		t.Fatalf("other: %v", err)
	}
	// A right withdrawn stops the pieces.
	e.s.o.MayDownload = func(context.Context, id.ID, id.ID) (bool, error) { return false, nil }
	if _, _, err := e.s.Append(e.ctx, e.adult, d.ID, 0, 0, strings.NewReader("x")); codeOf(err) != "download_forbidden" {
		t.Fatalf("withdrawn: %v", err)
	}
}
