package sqlstore_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/livetv"
	"protoflix/server/internal/livetv/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

func open(t *testing.T) *sqlstore.Store {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "tv.db")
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
	return sqlstore.New(db)
}

func TestStoreRoundTrip(t *testing.T) {
	s := open(t)
	ctx := context.Background()
	now := time.Date(2026, 11, 5, 12, 0, 0, 0, time.UTC)

	if _, ok, err := s.Freebox(ctx); err != nil || ok {
		t.Fatalf("empty store: ok=%v err=%v", ok, err)
	}
	src := livetv.Source{
		ID: id.New(), Host: "mafreebox.freebox.fr", Model: "Freebox Server 7", State: livetv.StateLinked,
		Scope: livetv.ScopeAll, EPG: true, MaxStreams: 2, AppTokenSealed: []byte{1, 2, 3},
		CreatedAt: now, UpdatedAt: now,
	}
	if err := s.SaveSource(ctx, src); err != nil {
		t.Fatal(err)
	}
	src.PVR, src.LastSyncAt = true, now
	if err := s.SaveSource(ctx, src); err != nil {
		t.Fatal(err)
	}
	got, ok, err := s.Freebox(ctx)
	if err != nil || !ok || !got.PVR || !got.LastSyncAt.Equal(now) || !got.LastGuideAt.IsZero() || string(got.AppTokenSealed) != "\x01\x02\x03" {
		t.Fatalf("source = %+v %v", got, err)
	}

	f2, tf1 := id.New(), id.New()
	chs := []livetv.Channel{
		{ID: tf1, Number: 1, Name: "TF1", Service: "612", Variants: []livetv.Variant{{Quality: "hd", URL: "rtsp://mafreebox.freebox.fr/a"}}, UpdatedAt: now},
		{ID: f2, Number: 2, Name: "France 2", Service: "201", Variants: []livetv.Variant{{Quality: "hd", URL: "rtsp://mafreebox.freebox.fr/b"}}, UpdatedAt: now},
	}
	if err := s.ReplaceChannels(ctx, src.ID, chs); err != nil {
		t.Fatal(err)
	}
	progs := make([]livetv.Programme, 0, 2500)
	for i := range 2500 { // more than one batch
		start := now.Add(time.Duration(i) * time.Minute)
		progs = append(progs, livetv.Programme{ID: id.New(), ChannelID: f2, Start: start, End: start.Add(time.Minute), Title: "P"})
	}
	if err := s.ReplaceGuide(ctx, src.ID, progs); err != nil {
		t.Fatal(err)
	}
	got2, err := s.Programmes(ctx, now, now.Add(10*time.Minute))
	if err != nil || len(got2) != 10 {
		t.Fatalf("programmes = %d %v", len(got2), err)
	}

	// Dropping France 2 removes its programmes (cascade).
	if err := s.ReplaceChannels(ctx, src.ID, chs[:1]); err != nil {
		t.Fatal(err)
	}
	all, _ := s.Channels(ctx)
	if len(all) != 1 || all[0].Name != "TF1" || all[0].Variants[0].Quality != "hd" {
		t.Fatalf("channels = %+v", all)
	}
	if left, _ := s.Programmes(ctx, now, now.Add(time.Hour)); len(left) != 0 {
		t.Fatalf("orphan programmes: %d", len(left))
	}

	if err := s.DeleteSource(ctx, src.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := s.Channel(ctx, tf1); ok {
		t.Fatal("channel kept after source deletion")
	}
}
