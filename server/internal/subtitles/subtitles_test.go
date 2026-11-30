package subtitles

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

const srt = "1\n00:00:01,000 --> 00:00:02,000\nBonjour\n"

func TestStore(t *testing.T) {
	s := NewStore(t.TempDir())
	file := id.New()
	if _, err := s.Save(file, "fre", false, []byte("not a subtitle"), ""); !errors.Is(err, errNotText) {
		t.Fatalf("text without timings: %v", err)
	}
	if _, err := s.Save(file, "fre", false, []byte("1\n00:00:01,000 --> 00:00:02,000\n\x00\x01"), ""); !errors.Is(err, errNotText) {
		t.Fatalf("binary: %v", err)
	}
	if _, err := s.Save(file, "../x", false, []byte(srt), ""); !errors.Is(err, errLanguage) {
		t.Fatalf("language: %v", err)
	}
	a, err := s.Save(file, "fre", true, []byte("\xef\xbb\xbf"+srt), "")
	if err != nil {
		t.Fatal(err)
	}
	if !a.Stream.HearingImpaired || a.Stream.Language != "fre" || a.Root == "" || a.Stream.Index < savedBase {
		t.Fatalf("%+v", a)
	}
	if _, err := s.Save(file, "fre", true, []byte(srt), ""); !errors.Is(err, errDuplicate) {
		t.Fatalf("same file twice: %v", err)
	}
	b, err := s.Save(file, "eng", false, []byte("WEBVTT\n\n00:01.000 --> 00:02.000\nHello\n"), "")
	if err != nil || b.Stream.Codec != "webvtt" {
		t.Fatalf("%+v %v", b, err)
	}
	if got := s.Saved(file); len(got) != 2 || got[0].Stream.Language != "eng" {
		t.Fatalf("saved %+v", got)
	}
	if ref := a.Ref(); !strings.HasPrefix(ref, "\x00") {
		t.Errorf("ref %q", ref)
	}
	if err := s.Remove(file, a.Stream.Index); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(file, a.Stream.Index); !errors.Is(err, errNotSaved) {
		t.Fatalf("removed twice: %v", err)
	}
	// A number freed is not given again.
	c, err := s.Save(file, "fre", false, []byte(srt+"\n2\n00:00:03,000 --> 00:00:04,000\nAutre\n"), "")
	if err != nil || c.RelPath == a.RelPath || c.Stream.Index == a.Stream.Index {
		t.Fatalf("%+v %v (removed %s)", c, err, a.RelPath)
	}
	if got := s.Saved(id.New()); got != nil {
		t.Errorf("another file: %+v", got)
	}
}

// The hash is OpenSubtitles' own: size plus the 64-bit words of both ends.
func TestMovieHash(t *testing.T) {
	dir := t.TempDir()
	data := make([]byte, 200<<10)
	for i := range data {
		data[i] = byte(i * 7)
	}
	if err := os.WriteFile(filepath.Join(dir, "f.mkv"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	want := uint64(len(data))
	for _, part := range [][]byte{data[:64<<10], data[len(data)-64<<10:]} {
		for i := 0; i < len(part); i += 8 {
			want += binary.LittleEndian.Uint64(part[i:])
		}
	}
	got, err := movieHash(dir, "f.mkv")
	if err != nil || got != fmt.Sprintf("%016x", want) {
		t.Fatalf("%s %v", got, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "small.mkv"), data[:10], 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := movieHash(dir, "small.mkv"); err == nil {
		t.Error("hash of a tiny file")
	}
}

type fakeCatalog struct{ t catalog.SubtitleTarget }

func (f fakeCatalog) SubtitleTarget(context.Context, identity.Principal, id.ID, *id.ID) (catalog.SubtitleTarget, error) {
	return f.t, nil
}

type fakeProvider struct {
	q       Query
	data    []byte
	fetches int
}

func (f *fakeProvider) Search(_ context.Context, q Query) (Answer, error) {
	f.q = q
	return Answer{Results: []Result{{ID: "1", Language: "fr"}}}, nil
}

func (f *fakeProvider) Fetch(context.Context, string) (File, error) {
	f.fetches++
	return File{Data: f.data, Quota: &Quota{Remaining: 4}}, nil
}

func TestService(t *testing.T) {
	dir := t.TempDir()
	data := make([]byte, 140<<10)
	if err := os.WriteFile(filepath.Join(dir, "e.mkv"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	season, episode := 2, 5
	file := id.New()
	svc := NewService(NewStore(t.TempDir()))
	svc.SetCatalog(fakeCatalog{catalog.SubtitleTarget{Kind: catalog.Episode, Title: "Pilote", Season: &season, Episode: &episode,
		SeriesTitle: "Série", SeriesIDs: map[string]string{"imdb": "tt42"}, VersionFileID: file,
		Playable: catalog.Playable{SourceRoot: dir, RelPath: "e.mkv"}}})
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
	child := identity.Principal{AccountID: id.New(), Role: identity.RoleChild}
	if _, err := svc.Search(context.Background(), admin, id.New(), nil, []string{"fr"}); !errors.Is(err, errNoModule) {
		t.Fatalf("no module: %v", err)
	}
	p := &fakeProvider{data: []byte(srt)}
	svc.provider = p
	if _, err := svc.Search(context.Background(), child, id.New(), nil, []string{"fr"}); !errors.Is(err, errForbidden) {
		t.Fatalf("child: %v", err)
	}
	if _, err := svc.Search(context.Background(), admin, id.New(), nil, []string{"FR", "en", "xx1", "fr"}); err != nil {
		t.Fatal(err)
	}
	q := p.q
	if q.Kind != "episode" || q.ParentIMDbID != "tt42" || q.Season != 2 || q.Episode != 5 || q.Title != "Série" || len(q.MovieHash) != 16 ||
		strings.Join(q.Languages, ",") != "en,fr" || q.FileName != "e.mkv" {
		t.Fatalf("%+v", q)
	}
	track, err := svc.Save(context.Background(), admin, id.New(), nil, "1", "fr", false)
	if err != nil || !track.Saved || track.Language != "fre" || track.Quota == nil || track.Quota.Remaining != 4 {
		t.Fatalf("%+v %v", track, err)
	}
	// The same result again: refused before it spends a download.
	if _, err := svc.Save(context.Background(), admin, id.New(), nil, "1", "fr", false); !errors.Is(err, errDuplicate) || p.fetches != 1 {
		t.Fatalf("again: %v, %d fetches", err, p.fetches)
	}
	if a, err := svc.Search(context.Background(), admin, id.New(), nil, []string{"fr"}); err != nil || !a.Results[0].Saved {
		t.Fatalf("not shown as saved: %+v %v", a, err)
	}
	if err := svc.Remove(context.Background(), admin, id.New(), nil, track.ID); err != nil {
		t.Fatal(err)
	}
	if len(svc.Store.Saved(file)) != 0 || len(svc.Store.Origins(file)) != 0 {
		t.Error("still there")
	}
	// Removed, it may come back.
	if _, err := svc.Save(context.Background(), admin, id.New(), nil, "1", "fr", false); err != nil {
		t.Fatal(err)
	}
}

func TestQuotaCleaned(t *testing.T) {
	if (&Quota{Remaining: -1}).clean() != nil {
		t.Error("negative")
	}
	q := (&Quota{Remaining: 3, ResetAt: "2026-11-08T23:59:59.999Z"}).clean()
	if q == nil || q.ResetAt != "2026-11-08T23:59:59Z" {
		t.Errorf("%+v", q)
	}
	if q := (&Quota{Remaining: 3, ResetAt: "<b>"}).clean(); q == nil || q.ResetAt != "" {
		t.Errorf("%+v", q)
	}
}

func TestSweep(t *testing.T) {
	s := NewStore(t.TempDir())
	kept, lost := id.New(), id.New()
	for _, f := range []id.ID{kept, lost} {
		if _, err := s.Save(f, "fre", false, []byte(srt), "x:1"); err != nil {
			t.Fatal(err)
		}
	}
	// Not a file's folder: left alone.
	if err := os.MkdirAll(filepath.Join(s.dir, "autre"), 0o750); err != nil {
		t.Fatal(err)
	}
	if got := s.Files(); len(got) != 2 {
		t.Fatalf("files %v", got)
	}
	n, err := s.Sweep(context.Background(), func(_ context.Context, files []id.ID) ([]id.ID, error) { return []id.ID{lost}, nil })
	if err != nil || n != 1 {
		t.Fatalf("%d %v", n, err)
	}
	if len(s.Saved(lost)) != 0 || len(s.Saved(kept)) != 1 {
		t.Error("wrong file swept")
	}
	if _, err := os.Stat(filepath.Join(s.dir, "autre")); err != nil {
		t.Error("another folder removed")
	}
}

// A module's refusal keeps its reason up to the client, which words it.
func TestRefusalReasons(t *testing.T) {
	for _, c := range []struct {
		reason, code string
		status       int
		wait         time.Duration
	}{
		{ReasonQuota, "subtitles_quota", 429, time.Hour},
		{ReasonBusy, "subtitles_busy", 429, time.Second},
		{ReasonLogin, "subtitles_login", 422, 0},
		{"", "subtitles_refused", 422, 0},
	} {
		// Through the module's side and back, as on the wire.
		sent := answer(Refusal(c.reason, c.wait, "texte"))
		r := Remote{Call: func(context.Context, string, any, any) error { return sent }}
		_, err := r.Fetch(context.Background(), "1")
		var e *Error
		if !errors.As(err, &e) || e.Code != c.code || e.Status != c.status || e.RetryAfter() != c.wait || e.Msg != "texte" {
			t.Errorf("%q: %+v", c.reason, err)
		}
	}
}
