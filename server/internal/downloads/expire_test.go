package downloads

import (
	"os"
	"testing"
	"time"
)

// A failure leaves the list after FailedKept, with its partial file; a recent
// failure and the rest stay.
func TestFailedDownloadsAreForgotten(t *testing.T) {
	e := newEnv(t)
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	e.s.now = func() time.Time { return now }
	add := func(state State, ago time.Duration) Download {
		d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: "https://example.test/f.mkv", Library: e.lib.ID})
		if err != nil {
			t.Fatal(err)
		}
		d = e.store.rows[d.ID]
		at := now.Add(-ago)
		d.State, d.UpdatedAt, d.FinishedAt = state, at, &at
		e.store.rows[d.ID] = d
		return d
	}
	old := add(Failed, FailedKept+time.Second)
	if err := os.MkdirAll(e.incoming, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(e.s.partPath(old.ID), []byte("part"), 0o640); err != nil {
		t.Fatal(err)
	}
	recent := add(Failed, time.Minute)
	done := add(Completed, 24*time.Hour)
	if n, err := e.s.ForgetFailed(e.ctx); err != nil || n != 1 {
		t.Fatalf("%d, %v", n, err)
	}
	if _, ok := e.store.rows[old.ID]; ok {
		t.Fatal("old failure kept")
	}
	if _, err := os.Stat(e.s.partPath(old.ID)); !os.IsNotExist(err) {
		t.Fatalf("partial file kept: %v", err)
	}
	for _, d := range []Download{recent, done} {
		if _, ok := e.store.rows[d.ID]; !ok {
			t.Fatalf("%s forgotten", d.State)
		}
	}
}

// Audit V1, 3.3: a drop the browser left waiting is forgotten after DropKept, not kept for ever; one left
// recently still waits for the rest of its files.
func TestAbandonedDropsAreForgotten(t *testing.T) {
	e := newEnv(t)
	now := time.Date(2026, 11, 28, 12, 0, 0, 0, time.UTC)
	e.s.now = func() time.Time { return now }
	drop := func(ago time.Duration) Download {
		d, err := e.s.Add(e.ctx, e.adult, Request{Kind: "url", Source: "https://example.test/f.mkv", Library: e.lib.ID})
		if err != nil {
			t.Fatal(err)
		}
		d = e.store.rows[d.ID]
		d.SourceKind, d.State, d.ErrCode, d.UpdatedAt = SourceUpload, Paused, uploadWaitCode, now.Add(-ago)
		e.store.rows[d.ID] = d
		return d
	}
	old, recent := drop(DropKept+time.Hour), drop(time.Hour)
	if n, err := e.s.ForgetFailed(e.ctx); err != nil || n != 1 {
		t.Fatalf("%d, %v", n, err)
	}
	if _, ok := e.store.rows[old.ID]; ok {
		t.Fatal("an abandoned drop kept for ever")
	}
	if _, ok := e.store.rows[recent.ID]; !ok {
		t.Fatal("a recent drop forgotten")
	}
}
