package sqlstore_test

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
)

func TestSessionEvents(t *testing.T) {
	e := newEnv(t)
	bus := events.NewBus(64)
	e.svc = playback.NewService(e.store, e.cat.Playable, e.signer, playback.Options{AllowExperimental: true, Now: e.clk.now, Events: bus})
	sub, _, _ := bus.Subscribe(0)
	defer sub.Close()
	drain := func() []events.Event {
		var out []events.Event
		for {
			select {
			case ev := <-sub.C():
				out = append(out, ev)
			default:
				return out
			}
		}
	}
	one := func(what, typ string) events.Event {
		t.Helper()
		got := drain()
		if len(got) != 1 || got[0].Topic != "sessions" || got[0].Type != typ {
			t.Fatalf("%s: %+v", what, got)
		}
		if a := got[0].Audience; !a.Admins || a.Account != nil || a.Library != nil {
			t.Fatalf("%s: audience %+v", what, a)
		}
		return got[0]
	}
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
	sameAsList := func(ev events.Event) {
		t.Helper()
		list, err := e.svc.LiveSessions(e.ctx, admin)
		if err != nil || len(list) != 1 {
			t.Fatalf("list: %+v, %v", list, err)
		}
		fromEvent, _ := json.Marshal(ev.Data)
		fromList, _ := json.Marshal(list[0])
		if string(fromEvent) != string(fromList) {
			t.Fatalf("event differs from the list:\n%s\n%s", fromEvent, fromList)
		}
		if strings.Contains(string(fromEvent), "/media/s/") {
			t.Fatalf("a way to watch in the event: %s", fromEvent)
		}
	}

	v := e.start(e.alice, playback.Request{ItemID: e.itemID})
	sid, err := id.Decode(id.Session, v.ID)
	if err != nil {
		t.Fatal(err)
	}
	sameAsList(one("start", "updated"))

	beat := func(pos int64, state string, seq int64) {
		t.Helper()
		if err := e.svc.Progress(e.ctx, e.alice, sid, playback.ProgressEvent{PositionMs: pos, State: state, Seq: seq, ClientEventAt: e.clk.t}); err != nil {
			t.Fatal(err)
		}
	}
	// A change of state goes out at once.
	e.clk.t = e.clk.t.Add(time.Second)
	beat(1000, "playing", 1)
	sameAsList(one("playing", "updated"))
	// While playing, the position goes out every 10 s, not at each heartbeat.
	e.clk.t = e.clk.t.Add(2 * time.Second)
	beat(3000, "playing", 2)
	if got := drain(); len(got) != 0 {
		t.Fatalf("every heartbeat: %+v", got)
	}
	e.clk.t = e.clk.t.Add(11 * time.Second)
	beat(14000, "playing", 3)
	ev := one("10 s later", "updated")
	sameAsList(ev)
	if a := ev.Data.(playback.AdminSession); a.Account.DisplayName == "" || a.Title == "" {
		t.Fatalf("event: %+v", a)
	}

	if err := e.svc.Stop(e.ctx, e.alice, sid); err != nil {
		t.Fatal(err)
	}
	ended := one("stop", "ended").Data.(playback.EndedEvent)
	if ended.ID != v.ID || ended.State != "stopped" {
		t.Fatalf("ended: %+v", ended)
	}
	// Stopping again changes nothing: nothing to tell.
	if err := e.svc.Stop(e.ctx, e.alice, sid); err != nil {
		t.Fatal(err)
	}
	if got := drain(); len(got) != 0 {
		t.Fatalf("stopped twice: %+v", got)
	}

	// A client that vanished: its session ends without it.
	gone := e.start(e.alice, playback.Request{ItemID: e.itemID})
	one("second start", "updated")
	e.clk.t = e.clk.t.Add(6 * time.Minute)
	if n, err := e.svc.ExpireIdle(e.ctx); err != nil || n != 1 {
		t.Fatalf("expire: %d, %v", n, err)
	}
	if ended := one("expiry", "ended").Data.(playback.EndedEvent); ended.ID != gone.ID || ended.State != "expired" {
		t.Fatalf("expired: %+v", ended)
	}
}
