package sqlstore_test

import (
	"errors"
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
)

func TestHistoryRetentionAndEmptying(t *testing.T) {
	e := newEnv(t)
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
	played := func(p identity.Principal) playback.View {
		t.Helper()
		v := e.start(p, playback.Request{ItemID: e.itemID})
		if err := e.svc.Stop(e.ctx, p, sid2(t, v)); err != nil {
			t.Fatal(err)
		}
		return v
	}
	count := func() int {
		t.Helper()
		page, err := e.svc.SessionHistory(e.ctx, admin, "", 200)
		if err != nil {
			t.Fatal(err)
		}
		return len(page.Items)
	}
	days := func(n int) *int { return &n }

	// For good, unless told otherwise: nothing goes, however old.
	if got, err := e.svc.HistorySettings(e.ctx, admin); err != nil || got.RetentionDays != nil {
		t.Fatalf("by default: %+v, %v", got, err)
	}
	old := played(e.alice)
	e.clk.t = e.clk.t.Add(400 * 24 * time.Hour)
	if n, err := e.svc.PurgeHistory(e.ctx); err != nil || n != 0 || count() != 1 {
		t.Fatalf("no retention: %d, %v, %d left", n, err, count())
	}

	// Set: what it puts out of bounds goes at once, the rest stays.
	recent := played(e.bob)
	for _, bad := range []*int{days(0), days(-1), days(3651)} {
		if _, err := e.svc.SetHistorySettings(e.ctx, admin, playback.HistorySettings{RetentionDays: bad}); err == nil {
			t.Fatalf("retention %d accepted", *bad)
		}
	}
	got, err := e.svc.SetHistorySettings(e.ctx, admin, playback.HistorySettings{RetentionDays: days(90)})
	if err != nil || *got.RetentionDays != 90 {
		t.Fatalf("set: %+v, %v", got, err)
	}
	if read, err := e.svc.HistorySettings(e.ctx, admin); err != nil || read.RetentionDays == nil || *read.RetentionDays != 90 {
		t.Fatalf("read back: %+v, %v", read, err)
	}
	page, err := e.svc.SessionHistory(e.ctx, admin, "", 200)
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != recent.ID {
		t.Fatalf("after 90 days set: %+v, %v", page, err)
	}
	// Its timeline went with it.
	if _, err := e.svc.SessionEvents(e.ctx, admin, sid2(t, old)); !errors.Is(err, playback.ErrNotFound) {
		t.Fatalf("timeline of a purged session: %v", err)
	}
	// Time passing does the same.
	e.clk.t = e.clk.t.Add(91 * 24 * time.Hour)
	if n, err := e.svc.PurgeHistory(e.ctx); err != nil || n != 1 || count() != 0 {
		t.Fatalf("after 91 days: %d, %v", n, err)
	}
	// Back to for good.
	if _, err := e.svc.SetHistorySettings(e.ctx, admin, playback.HistorySettings{}); err != nil {
		t.Fatal(err)
	}
	if read, err := e.svc.HistorySettings(e.ctx, admin); err != nil || read.RetentionDays != nil {
		t.Fatalf("no limit again: %+v, %v", read, err)
	}

	// Emptying: confirmed, by an administrator, and a playback under way stays.
	played(e.bob)
	live := e.start(e.alice, playback.Request{ItemID: e.itemID})
	if err := e.svc.Progress(e.ctx, e.alice, sid2(t, live), playback.ProgressEvent{PositionMs: 5000, State: "playing", Seq: 1, ClientEventAt: e.clk.t}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.EmptyHistory(e.ctx, e.alice, playback.ConfirmEmptyHistory); !errors.Is(err, playback.ErrForbidden) {
		t.Fatalf("not an admin: %v", err)
	}
	if _, err := e.svc.EmptyHistory(e.ctx, admin, "yes"); err == nil || count() != 1 {
		t.Fatalf("not confirmed: %v, %d left", err, count())
	}
	if n, err := e.svc.EmptyHistory(e.ctx, admin, playback.ConfirmEmptyHistory); err != nil || n != 1 || count() != 0 {
		t.Fatalf("emptied: %d, %v, %d left", n, err, count())
	}
	if _, err := e.svc.SessionEvents(e.ctx, admin, sid2(t, live)); err != nil {
		t.Fatalf("playback under way: %v", err)
	}
	// Where an account stands in the work is not the history.
	if err := e.svc.Stop(e.ctx, e.alice, sid2(t, live)); err != nil {
		t.Fatal(err)
	}
	got2, err := e.cat.Get(e.ctx, e.alice, e.itemID)
	if err != nil || got2.Progress == nil || got2.Progress.PositionMs != 5000 {
		t.Fatalf("resume lost: %+v, %v", got2.Progress, err)
	}
	for _, f := range []func() error{
		func() error { _, err := e.svc.HistorySettings(e.ctx, e.alice); return err },
		func() error {
			_, err := e.svc.SetHistorySettings(e.ctx, e.alice, playback.HistorySettings{RetentionDays: days(1)})
			return err
		},
	} {
		if err := f(); !errors.Is(err, playback.ErrForbidden) {
			t.Fatalf("not an admin: %v", err)
		}
	}
}
