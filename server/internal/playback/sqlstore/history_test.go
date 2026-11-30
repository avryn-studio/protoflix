package sqlstore_test

import (
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
)

func TestHistoryAndTimelineForAnAdministrator(t *testing.T) {
	e := newEnv(t)
	e.withRunner()
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}

	if _, err := e.svc.SessionHistory(e.ctx, e.alice, "", 0); !errors.Is(err, playback.ErrForbidden) {
		t.Fatalf("history, not an admin: %v", err)
	}

	first := e.start(e.alice, playback.Request{ItemID: e.mkvID, Quality: "480p"})
	sid := func(v playback.View) id.ID {
		s, err := id.Decode(id.Session, v.ID)
		if err != nil {
			t.Fatal(err)
		}
		return s
	}(first)
	beat := func(pos int64, state string, seq int64) {
		t.Helper()
		e.clk.t = e.clk.t.Add(time.Second)
		if err := e.svc.Progress(e.ctx, e.alice, sid, playback.ProgressEvent{PositionMs: pos, State: state, Seq: seq, ClientEventAt: e.clk.t}); err != nil {
			t.Fatal(err)
		}
	}
	beat(1000, "playing", 1)
	beat(2000, "playing", 2) // says nothing new
	beat(3000, "buffering", 3)
	beat(4000, "playing", 4)
	beat(5000, "paused", 5)
	e.clk.t = e.clk.t.Add(time.Second)
	if _, err := e.svc.Seek(e.ctx, e.alice, sid, 60000); err != nil {
		t.Fatal(err)
	}
	if _, err := e.svc.Seek(e.ctx, e.alice, sid, 90000); err != nil {
		t.Fatal(err)
	}

	// Still running: not in the history, its timeline is readable.
	page, err := e.svc.SessionHistory(e.ctx, admin, "", 0)
	if err != nil || page.Items == nil || len(page.Items) != 0 {
		t.Fatalf("while playing: %+v, %v", page, err)
	}
	if err := e.svc.Stop(e.ctx, e.alice, sid); err != nil {
		t.Fatal(err)
	}
	events, err := e.svc.SessionEvents(e.ctx, admin, sid)
	if err != nil {
		t.Fatal(err)
	}
	kinds := []string{}
	for _, ev := range events {
		kinds = append(kinds, ev.Kind)
	}
	want := []string{"started", "playing", "buffering", "playing", "paused", "seek", "seek", "ended"}
	if !slices.Equal(kinds, want) {
		t.Fatalf("timeline: %v, want %v", kinds, want)
	}
	if events[1].PositionMs != 1000 || events[5].PositionMs != 60000 || events[7].Detail != "stopped_by_client" || !strings.Contains(events[0].Detail, string(first.Mode)) {
		t.Fatalf("details: %+v", events)
	}
	if !events[1].At.After(events[0].At) {
		t.Fatalf("times: %+v", events)
	}
	if _, err := e.svc.SessionEvents(e.ctx, e.alice, sid); !errors.Is(err, playback.ErrForbidden) {
		t.Fatalf("timeline, not an admin: %v", err)
	}
	if _, err := e.svc.SessionEvents(e.ctx, admin, id.New()); !errors.Is(err, playback.ErrNotFound) {
		t.Fatalf("no such session: %v", err)
	}

	// Two more, to read by pages.
	for range 2 {
		e.clk.t = e.clk.t.Add(time.Minute)
		v := e.start(e.bob, playback.Request{ItemID: e.itemID})
		if err := e.svc.Stop(e.ctx, e.bob, sid2(t, v)); err != nil {
			t.Fatal(err)
		}
	}
	page, err = e.svc.SessionHistory(e.ctx, admin, "", 2)
	if err != nil || len(page.Items) != 2 || page.NextCursor == nil {
		t.Fatalf("first page: %+v, %v", page, err)
	}
	if page.Items[0].Mode != playback.DirectPlay || page.Items[0].EndReason != "stopped_by_client" || page.Items[0].State != "stopped" ||
		page.Items[0].VideoKept == nil || !*page.Items[0].VideoKept {
		t.Fatalf("latest: %+v", page.Items[0])
	}
	rest, err := e.svc.SessionHistory(e.ctx, admin, *page.NextCursor, 2)
	if err != nil || len(rest.Items) != 1 || rest.NextCursor != nil {
		t.Fatalf("next page: %+v, %v", rest, err)
	}
	got := rest.Items[0]
	if got.ID != first.ID || got.Mode == playback.DirectPlay || len(got.Reasons) == 0 || got.Encoder == nil || got.Title == "" || got.Account.DisplayName == "" ||
		got.EndedAt.Before(got.StartedAt) || got.StartedAt.IsZero() || got.VideoKept == nil || *got.VideoKept {
		t.Fatalf("converted: %+v", got)
	}
	// Tells what the server did, gives no way to watch.
	raw, _ := json.Marshal(page)
	for _, secret := range []string{"/media/s/", "root_path", "rel_path"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("%s in the history: %s", secret, raw)
		}
	}
	if _, err := e.svc.SessionHistory(e.ctx, admin, "not-a-cursor", 2); err == nil {
		t.Fatal("bad cursor accepted")
	}
}

func sid2(t *testing.T, v playback.View) id.ID {
	t.Helper()
	s, err := id.Decode(id.Session, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// A player says what failed on its side: the timeline keeps its code and its
// words, bounded, even on a heartbeat older than the last one; an unknown
// code is refused, as by a server that does not know the field.
func TestPlayerSaysWhatFailed(t *testing.T) {
	e := newEnv(t)
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
	v := e.start(e.alice, playback.Request{ItemID: e.itemID})
	sid, err := id.Decode(id.Session, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	beat := func(seq int64, fail *playback.ClientError) error {
		e.clk.t = e.clk.t.Add(time.Second)
		return e.svc.Progress(e.ctx, e.alice, sid, playback.ProgressEvent{PositionMs: 0, State: "playing", Seq: seq, ClientEventAt: e.clk.t, Error: fail})
	}
	if err := beat(5, nil); err != nil {
		t.Fatal(err)
	}
	if err := beat(5, &playback.ClientError{Code: "decoder_failed", Detail: "hevc Main 10 3840x2160:\n4003"}); err != nil {
		t.Fatal(err)
	}
	if err := beat(6, &playback.ClientError{Code: "no_picture", Detail: strings.Repeat("é", 300)}); err != nil {
		t.Fatal(err)
	}
	if err := beat(7, &playback.ClientError{Code: "exploded"}); err == nil {
		t.Fatal("unknown code accepted")
	}
	evs, err := e.svc.SessionEvents(e.ctx, admin, sid)
	if err != nil {
		t.Fatal(err)
	}
	var said []string
	for _, ev := range evs {
		if ev.Kind == playback.EventClientError {
			said = append(said, ev.Detail)
		}
	}
	if len(said) != 2 || said[0] != "decoder_failed: hevc Main 10 3840x2160: 4003" ||
		said[1] != "no_picture: "+strings.Repeat("é", 200) {
		t.Fatalf("timeline: %q", said)
	}
}
