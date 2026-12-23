package sqlstore

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/quality"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

type base struct {
	t  *testing.T
	db *sqlitedb.DB
	s  *Store
}

func open(t *testing.T) *base {
	t.Helper()
	path := filepath.Join(t.TempDir(), "q.db")
	m, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(t.Context()); err != nil {
		t.Fatal(err)
	}
	m.Close()
	db, err := sqlitedb.Open(t.Context(), path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return &base{t: t, db: db, s: New(db)}
}

func (b *base) exec(query string, args ...any) {
	b.t.Helper()
	if err := b.db.WithTx(b.t.Context(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(b.t.Context(), query, args...)
		return err
	}); err != nil {
		b.t.Fatal(err)
	}
}

func (b *base) library(name, kind string, owner *id.ID, root string) (lib, src id.ID) {
	lib, src = id.New(), id.New()
	var who any
	if owner != nil {
		who = owner.Bytes()
	}
	b.exec(`INSERT INTO libraries (id, name, kind, owner_account_id, created_at, updated_at) VALUES (?, ?, ?, ?, 1, 1)`, lib.Bytes(), name, kind, who)
	b.exec(`INSERT INTO library_sources (id, library_id, root_path, state, state_since, created_at) VALUES (?, ?, ?, 'online', 1, 1)`, src.Bytes(), lib.Bytes(), root)
	return lib, src
}

// film adds a film of 100 minutes with a picture and two soundtracks.
func (b *base) film(lib, src id.ID, path, title, tmdb, edition string, width, height int) id.ID {
	item, ed, ver, file := id.New(), id.New(), id.New(), id.New()
	b.exec(`INSERT INTO media_items (id, library_id, kind, root_id, match_key, title, sort_title, year, genres, match_state, added_at, created_at, updated_at)
VALUES (?, ?, 'movie', ?, ?, ?, ?, 2001, '[]', 'auto', 1, 1, 1)`, item.Bytes(), lib.Bytes(), item.Bytes(), path, title, title)
	if tmdb != "" {
		b.exec(`INSERT INTO external_ids (item_id, library_id, provider, external_id) VALUES (?, ?, 'tmdb', ?)`, item.Bytes(), lib.Bytes(), tmdb)
	}
	b.exec(`INSERT INTO editions (id, item_id, label, created_at) VALUES (?, ?, ?, 1)`, ed.Bytes(), item.Bytes(), edition)
	b.exec(`INSERT INTO media_versions (id, edition_id, created_at) VALUES (?, ?, 1)`, ver.Bytes(), ed.Bytes())
	b.exec(`INSERT INTO media_files (id, source_id, rel_path, size_bytes, mtime, presence, presence_since, first_seen_at, last_seen_at, analysis_version, created_at, updated_at, version_id, identify_state)
VALUES (?, ?, ?, 1000, 5, 'present', 1, 1, 1, 7, 1, 1, ?, 'linked')`, file.Bytes(), src.Bytes(), path, ver.Bytes())
	b.exec(`INSERT INTO media_analyses (file_id, status, duration_ms, parser_version, analyzed_at) VALUES (?, 'ok', 6000000, 7, 10)`, file.Bytes())
	b.exec(`INSERT INTO media_streams (file_id, stream_index, kind, codec, width, height) VALUES (?, 0, 'video', 'h264', ?, ?)`, file.Bytes(), width, height)
	for i, l := range []string{"fre", "eng"} {
		b.exec(`INSERT INTO media_streams (file_id, stream_index, kind, codec, language, is_default) VALUES (?, ?, 'audio', 'ac3', ?, ?)`, file.Bytes(), i+1, l, i == 0)
	}
	return file
}

func (b *base) due(facts bool) []quality.File {
	b.t.Helper()
	get := b.s.SamplesDue
	if facts {
		get = b.s.FactsDue
	}
	l, err := get(b.t.Context(), 1, 100)
	if err != nil {
		b.t.Fatal(err)
	}
	return l
}

func (b *base) findings(kind quality.Kind, ignored bool) []quality.FindingView {
	b.t.Helper()
	l, err := b.s.Findings(b.t.Context(), kind, ignored, 100)
	if err != nil {
		b.t.Fatal(err)
	}
	return l
}

func TestNothingOfAPrivateSpace(t *testing.T) {
	b := open(t)
	ctx := t.Context()
	who := id.New()
	b.exec(`INSERT INTO accounts (id, email, email_normalized, display_name, role, color, locale, password_hash, created_at, updated_at, password_changed_at)
VALUES (?, 'a@x.test', 'a@x.test', 'A', 'adult', '#112233', 'fr', '$argon2id$x', 0, 0, 0)`, who.Bytes())
	lib, src := b.library("Films", "movies", nil, "/films")
	mine, mineSrc := b.library("Privé", "private", &who, "/prive")
	music, musicSrc := b.library("Musique", "music", nil, "/musique")
	far, farSrc := b.library("Amis", "movies", nil, "federation:abc")
	shown := b.film(lib, src, "a.mkv", "Film", "42", "", 1920, 1080)
	secret := b.film(mine, mineSrc, "secret.mkv", "Secret", "42", "", 1920, 1080)
	b.film(music, musicSrc, "clip.mkv", "Clip", "", "", 1920, 1080)
	b.film(far, farSrc, "ami.mkv", "Film", "42", "", 1920, 1080)

	for _, facts := range []bool{true, false} {
		if l := b.due(facts); len(l) != 1 || l[0].ID != shown {
			t.Fatalf("to examine (%v): %+v", facts, l)
		}
	}
	if c, err := b.s.Copies(ctx); err != nil || len(c) != 0 {
		t.Fatalf("copies: %+v %v", c, err)
	}
	if _, ok, err := b.s.File(ctx, secret); ok || err != nil {
		t.Fatal("the private file may be read", err)
	}
	// Even if something was written about it.
	f := quality.File{ID: secret, Size: 1000, MTimeMs: 5}
	if err := b.s.SaveSamples(ctx, f, nil, []quality.Finding{{FileID: secret, Kind: quality.Damaged, Certainty: quality.Certain, Signature: f.Signature()}}, 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	if err := b.s.AskRead(ctx, secret, "job_x", time.Now()); err != nil {
		t.Fatal(err)
	}
	c, err := b.s.Counts(ctx, 1)
	if err != nil || c.Files != 1 || len(c.Open) != 0 {
		t.Fatalf("%+v %v", c, err)
	}
	if l := b.findings("", false); len(l) != 0 {
		t.Fatalf("%+v", l)
	}
	if l, err := b.s.Files(ctx, "secret", 10); err != nil || len(l) != 0 {
		t.Fatalf("%+v %v", l, err)
	}
	if l, err := b.s.Reads(ctx); err != nil || len(l) != 0 {
		t.Fatalf("%+v %v", l, err)
	}
}

func TestIgnoredWhileTheFileIsTheSame(t *testing.T) {
	b := open(t)
	ctx := t.Context()
	lib, src := b.library("Films", "movies", nil, "/films")
	file := b.film(lib, src, "a.mkv", "Film", "", "", 1920, 1080)
	kinds := []quality.Kind{quality.Truncated, quality.Damaged}
	look := func(found bool) {
		t.Helper()
		f := b.due(false)
		if len(f) != 1 {
			t.Fatalf("to examine: %+v", f)
		}
		var l []quality.Finding
		if found {
			end := int64(4000)
			l = append(l, quality.Finding{FileID: file, Kind: quality.Truncated, Certainty: quality.Certain, Signature: f[0].Signature(),
				Evidence: quality.Evidence{DeclaredMs: 6000000, EndMs: &end}})
		}
		if err := b.s.SaveSamples(ctx, f[0], kinds, l, 1, time.Now()); err != nil {
			t.Fatal(err)
		}
		if l := b.due(false); len(l) != 0 {
			t.Fatalf("an unchanged file is examined again: %+v", l)
		}
	}
	look(true)
	l := b.findings(quality.Truncated, false)
	if len(l) != 1 || *l[0].Evidence.EndMs != 4000 || l[0].File.Title != "Film" || l[0].File.RelPath != "a.mkv" || *l[0].File.Year != 2001 || l[0].File.ItemID == "" {
		t.Fatalf("%+v", l)
	}
	fid, err := id.Decode(id.QualityFinding, l[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	if ok, err := b.s.SetIgnored(ctx, fid, &now); !ok || err != nil {
		t.Fatal(ok, err)
	}
	// Checked again, by another version of the checks: still ignored.
	b.exec(`UPDATE quality_files SET samples_version = 0`)
	look(true)
	if len(b.findings("", false)) != 0 || len(b.findings("", true)) != 1 {
		t.Fatal("it came back, and the file is the same")
	}
	// Replaced by another, cut too: back.
	b.exec(`UPDATE media_files SET size_bytes = 2000`)
	look(true)
	if len(b.findings("", false)) != 1 || len(b.findings("", true)) != 0 {
		t.Fatal("another file, still ignored")
	}
	// Replaced by a sound one: gone.
	b.exec(`UPDATE media_files SET mtime = 6`)
	look(false)
	if len(b.findings("", false)) != 0 {
		t.Fatal("still there")
	}
	if ok, err := b.s.SetIgnored(ctx, id.New(), &now); ok || err != nil {
		t.Fatal(ok, err)
	}
}

func TestFactsFollowTheAnalysis(t *testing.T) {
	b := open(t)
	ctx := t.Context()
	lib, src := b.library("Films", "movies", nil, "/films")
	b.film(lib, src, "a.mkv", "Film", "", "", 1920, 1080)
	f := b.due(true)
	if len(f) != 1 || len(f[0].Streams) != 3 || !f[0].Streams[1].Default || f[0].Duration != 100*time.Minute {
		t.Fatalf("%+v", f)
	}
	found := []quality.Finding{{FileID: f[0].ID, Kind: quality.TrackLanguage, Subject: "track:1", Certainty: quality.Certain, Signature: f[0].Signature()},
		{FileID: f[0].ID, Kind: quality.TrackLanguage, Subject: "track:2", Certainty: quality.Certain, Signature: f[0].Signature()}}
	if err := b.s.SaveFacts(ctx, f[0], found, 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(b.due(true)) != 0 || len(b.findings(quality.TrackLanguage, false)) != 2 {
		t.Fatal(b.findings("", false))
	}
	b.exec(`UPDATE media_analyses SET analyzed_at = 11`)
	if f = b.due(true); len(f) != 1 {
		t.Fatal("analysed again, not looked at")
	}
	if err := b.s.SaveFacts(ctx, f[0], found[:1], 1, time.Now()); err != nil {
		t.Fatal(err)
	}
	if n := len(b.findings("", false)); n != 1 {
		t.Fatal(n)
	}
	// A file forgotten while it was read is left alone.
	b.exec(`DELETE FROM media_files`)
	if err := b.s.SaveFacts(ctx, f[0], found, 1, time.Now()); err != nil {
		t.Fatal(err)
	}
}

func TestCopiesAcrossLibraries(t *testing.T) {
	b := open(t)
	ctx := t.Context()
	lib, src := b.library("Films", "movies", nil, "/films")
	kids, kidsSrc := b.library("Enfants", "movies", nil, "/enfants")
	one := b.film(lib, src, "a.mkv", "Film", "42", "", 1920, 1080)
	b.film(kids, kidsSrc, "b.mkv", "Film", "42", "", 1920, 800)
	b.film(lib, src, "c.mkv", "Autre", "43", "", 1920, 1080)
	b.film(lib, src, "d.mkv", "Sans fiche", "", "", 1920, 1080)
	b.exec(`INSERT INTO file_checksums (file_id, digest, size_bytes, mtime_ns, ctime_ns, state, detail, hashed_at, verified_at, due_at)
VALUES (?, ?, 1000, 5000000, 0, 'ok', '', 1, 1, 1)`, one.Bytes(), make([]byte, 32))
	c, err := b.s.Copies(ctx)
	if err != nil || len(c) != 2 || c[0].Work != "movie:42" || c[0].Work != c[1].Work || len(c[0].Streams) != 3 {
		t.Fatalf("%+v %v", c, err)
	}
	sums := 0
	for _, x := range c {
		if len(x.Sum) == 32 {
			sums++
		}
	}
	if sums != 1 {
		t.Fatalf("%d sums", sums)
	}
	save := func(sig string) {
		t.Helper()
		if err := b.s.SaveDuplicates(ctx, []quality.Finding{{FileID: c[0].ID, Kind: quality.Duplicate, Subject: "movie:42", Certainty: quality.Suspected, Signature: sig}}, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	save("1")
	b.exec(`UPDATE quality_findings SET ignored_at = 1`)
	save("1")
	if len(b.findings(quality.Duplicate, true)) != 1 {
		t.Fatal("not ignored any more")
	}
	save("2")
	if len(b.findings(quality.Duplicate, false)) != 1 {
		t.Fatal("a third file, still ignored")
	}
	if err := b.s.SaveDuplicates(ctx, nil, time.Now()); err != nil || len(b.findings("", false)) != 0 {
		t.Fatal(err)
	}
}

func TestReads(t *testing.T) {
	b := open(t)
	ctx := t.Context()
	lib, src := b.library("Films", "movies", nil, "/films")
	file := b.film(lib, src, "100%_a.mkv", "Film", "", "", 1920, 1080)
	if err := b.s.AskRead(ctx, file, "job_1", time.Now()); err != nil {
		t.Fatal(err)
	}
	if l, err := b.s.Reads(ctx); err != nil || len(l) != 1 || !l[0].ReadAsked || l[0].Job != "job_1" {
		t.Fatalf("%+v %v", l, err)
	}
	f, ok, err := b.s.File(ctx, file)
	if !ok || err != nil || f.ReadSame {
		t.Fatal(ok, err, f)
	}
	if err := b.s.SaveRead(ctx, f, 3, []quality.Finding{{FileID: file, Kind: quality.Damaged, Certainty: quality.Certain, Signature: f.Signature()}}, time.Now()); err != nil {
		t.Fatal(err)
	}
	if l, err := b.s.Reads(ctx); err != nil || len(l) != 0 {
		t.Fatalf("%+v %v", l, err)
	}
	l, err := b.s.Files(ctx, "100%_", 10)
	if err != nil || len(l) != 1 || l[0].ReadAt == nil || l[0].ReadErrors != 3 {
		t.Fatalf("%+v %v", l, err)
	}
	if l, err := b.s.Files(ctx, "1_0", 10); err != nil || len(l) != 0 {
		t.Fatalf("a wildcard was taken: %+v %v", l, err)
	}
	if f, _, _ = b.s.File(ctx, file); !f.ReadSame {
		t.Fatal("read whole, and not known")
	}
	if err := b.s.Purge(ctx); err != nil {
		t.Fatal(err)
	}
	if c, err := b.s.Counts(ctx, 1); err != nil || fmt.Sprint(c.Open) != "map[]" || c.Checked != 0 || c.Files != 1 {
		t.Fatalf("%+v %v", c, err)
	}
}
