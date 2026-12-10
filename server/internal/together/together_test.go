package together

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

type titles struct{ hidden map[id.ID]bool }

func (t titles) Visible(_ context.Context, p identity.Principal, item id.ID) (Title, error) {
	if t.hidden[p.AccountID] {
		return Title{}, &Error{"not_found", 404, "item not found"}
	}
	return Title{Name: "Le film"}, nil
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time      { return c.t }
func (c *clock) add(d time.Duration) { c.t = c.t.Add(d) }
func ms(v int64) *int64              { return &v }
func person(name string) identity.Principal {
	return identity.Principal{AccountID: id.New(), DeviceID: id.New(), DisplayName: name}
}
func device(p identity.Principal) identity.Principal { p.DeviceID = id.New(); return p }

func setup(t *testing.T, hidden ...id.ID) (*Service, *clock, *events.Bus) {
	t.Helper()
	bus := events.NewBus(256)
	h := map[id.ID]bool{}
	for _, a := range hidden {
		h[a] = true
	}
	s := New(titles{hidden: h}, bus, slog.New(slog.NewTextHandler(io.Discard, nil)))
	c := &clock{t: time.Date(2026, 12, 10, 20, 0, 0, 0, time.UTC)}
	s.now = c.now
	(&Module{S: s}).Configure(context.Background(), true, nil)
	return s, c, bus
}

var film = id.Encode(id.Item, id.New())

func open(t *testing.T, s *Service, p identity.Principal, at int64) Room {
	t.Helper()
	r, err := s.Create(context.Background(), p, Action{ItemID: film, PositionMs: ms(at)})
	if err != nil {
		t.Fatal(err)
	}
	return r.Room
}

func TestOffAnswersModuleDisabled(t *testing.T) {
	s := New(titles{}, nil, nil)
	_, err := s.Create(context.Background(), person("A"), Action{ItemID: film, PositionMs: ms(0)})
	if !errors.Is(err, ErrOff) {
		t.Fatalf("got %v", err)
	}
}

func TestJoinSeesTheSameInstant(t *testing.T) {
	s, c, _ := setup(t)
	a, b := person("Alice"), person("Bruno")
	r := open(t, s, a, 60_000)
	if len(r.Code) != codeLen {
		t.Fatalf("code %q", r.Code)
	}
	if _, err := s.Act(context.Background(), a, r.ID, Action{Type: "play"}); err != nil {
		t.Fatal(err)
	}
	c.add(5 * time.Second)
	j, err := s.Join(context.Background(), b, " "+r.Code[:3]+r.Code[3:]+" ")
	if err != nil {
		t.Fatal(err)
	}
	got := j.Room.PositionMs + (j.ServerTimeMs - j.Room.AtMs)
	if !j.Room.Playing || got != 65_000 {
		t.Fatalf("playing %v, expected position %d", j.Room.Playing, got)
	}
	if len(j.Room.Members) != 2 || !j.Room.Members[1].You || j.Room.Members[0].You || !j.Room.Members[0].Creator {
		t.Fatalf("members %+v", j.Room.Members)
	}
}

func TestARoomOpensAsTheOpenerPlays(t *testing.T) {
	s, c, _ := setup(t)
	r, err := s.Create(context.Background(), person("Alice"), Action{ItemID: film, PositionMs: ms(90_000), Playing: true})
	if err != nil {
		t.Fatal(err)
	}
	if !r.Room.Playing {
		t.Fatal("a room opened on a playing film should play")
	}
	c.add(2 * time.Second)
	j, err := s.Join(context.Background(), person("Bruno"), r.Room.Code)
	if err != nil {
		t.Fatal(err)
	}
	if got := j.Room.PositionMs + (j.ServerTimeMs - j.Room.AtMs); got != 92_000 {
		t.Fatalf("expected position %d", got)
	}
	if paused := open(t, s, person("Chloé"), 0); paused.Playing {
		t.Fatal("without playing, a room opens paused")
	}
}

func TestARoomNeverOpensATitleTheAccountDoesNotSee(t *testing.T) {
	b := person("Bruno")
	s, _, _ := setup(t, b.AccountID)
	r := open(t, s, person("Alice"), 0)
	if _, err := s.Join(context.Background(), b, r.Code); !errors.Is(err, ErrNotFound) {
		t.Fatalf("got %v", err)
	}
	if _, err := s.Join(context.Background(), person("Chloé"), "ZZZZZZ"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong code: %v", err)
	}
}

func TestOnlyMembersReadOrDrive(t *testing.T) {
	s, _, _ := setup(t)
	r := open(t, s, person("Alice"), 0)
	other := person("Eve")
	if _, err := s.Get(other, r.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get: %v", err)
	}
	if _, err := s.Act(context.Background(), other, r.ID, Action{Type: "pause"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("act: %v", err)
	}
	if _, err := s.Create(context.Background(), identity.Principal{AccountID: id.New(), DeviceID: id.New(), Peer: "lnk_x"},
		Action{ItemID: film, PositionMs: ms(0)}); !errors.Is(err, ErrPeer) {
		t.Fatalf("peer: %v", err)
	}
}

func TestEveryMemberDeviceHearsAChange(t *testing.T) {
	s, _, bus := setup(t)
	a, b := person("Alice"), person("Bruno")
	b2 := device(b)
	r := open(t, s, a, 0)
	for _, p := range []identity.Principal{b, b2} {
		if _, err := s.Join(context.Background(), p, r.Code); err != nil {
			t.Fatal(err)
		}
	}
	sub, _, _ := bus.Subscribe(0)
	defer sub.Close()
	if _, err := s.Act(context.Background(), b, r.ID, Action{Type: "seek", PositionMs: ms(90_000)}); err != nil {
		t.Fatal(err)
	}
	got := map[id.ID]bool{}
	for range 3 {
		ev := <-sub.C()
		if ev.Topic != "together" || ev.Type != "state" || ev.Audience.Device == nil {
			t.Fatalf("event %+v", ev)
		}
		got[*ev.Audience.Device] = true
		rep := ev.Data.(Reply)
		if rep.Room.PositionMs != 90_000 || rep.Room.LastBy != "Bruno" {
			t.Fatalf("room %+v", rep.Room)
		}
		yous := 0
		for _, m := range rep.Room.Members {
			if m.You {
				yous++
				if (*ev.Audience.Device == a.DeviceID) != (m.Name == "Alice") {
					t.Fatalf("you flag on %s for device %v", m.Name, *ev.Audience.Device)
				}
			}
		}
		if yous != 1 {
			t.Fatalf("%d members marked you", yous)
		}
	}
	if !got[a.DeviceID] || !got[b.DeviceID] || !got[b2.DeviceID] {
		t.Fatalf("devices %v", got)
	}
}

func TestTheRoomWaitsForWhoLoads(t *testing.T) {
	s, c, _ := setup(t)
	a, b := person("Alice"), person("Bruno")
	r := open(t, s, a, 0)
	ctx := context.Background()
	if _, err := s.Join(ctx, b, r.Code); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Act(ctx, a, r.ID, Action{Type: "play", PositionMs: ms(10_000)}); err != nil {
		t.Fatal(err)
	}
	c.add(4 * time.Second)
	rep, err := s.Heartbeat(b, r.ID, Beat{PositionMs: 13_500, Buffering: true})
	if err != nil {
		t.Fatal(err)
	}
	if rep.Room.Playing || rep.Room.PositionMs != 14_000 || len(rep.Room.WaitingFor) != 1 || rep.Room.WaitingFor[0] != "Bruno" {
		t.Fatalf("waiting room %+v", rep.Room)
	}
	c.add(3 * time.Second)
	rep, _ = s.Heartbeat(b, r.ID, Beat{PositionMs: 14_000})
	if !rep.Room.Playing || rep.Room.PositionMs != 14_000 || rep.Room.AtMs != c.t.Add(ResumeLead).UnixMilli() || len(rep.Room.WaitingFor) != 0 {
		t.Fatalf("resumed room %+v", rep.Room)
	}
	// Before the lead runs out, everyone is still at the position.
	if got := s.rooms[r.ID].expected(c.t.Add(ResumeLead / 2)); got != 14_000 {
		t.Fatalf("expected during the lead: %d", got)
	}
}

func TestAPauseDuringAWaitHolds(t *testing.T) {
	s, c, _ := setup(t)
	a, b := person("Alice"), person("Bruno")
	r := open(t, s, a, 0)
	ctx := context.Background()
	_, _ = s.Join(ctx, b, r.Code)
	_, _ = s.Act(ctx, a, r.ID, Action{Type: "play"})
	_, _ = s.Heartbeat(b, r.ID, Beat{Buffering: true})
	_, _ = s.Act(ctx, a, r.ID, Action{Type: "pause"})
	c.add(time.Second)
	rep, _ := s.Heartbeat(b, r.ID, Beat{})
	if rep.Room.Playing {
		t.Fatal("a pause asked during a wait must hold")
	}
}

func TestSilentMembersLeaveAndEmptyRoomsClose(t *testing.T) {
	s, c, _ := setup(t)
	a, b := person("Alice"), person("Bruno")
	r := open(t, s, a, 0)
	ctx := context.Background()
	_, _ = s.Join(ctx, b, r.Code)
	_, _ = s.Act(ctx, a, r.ID, Action{Type: "play"})
	_, _ = s.Heartbeat(b, r.ID, Beat{Buffering: true})
	c.add(MemberTTL - time.Second)
	_, _ = s.Heartbeat(a, r.ID, Beat{PositionMs: 1})
	c.add(2 * time.Second)
	rep, err := s.Heartbeat(a, r.ID, Beat{PositionMs: 2})
	if err != nil {
		t.Fatal(err)
	}
	// Bruno went silent while loading: gone, and the room no longer waits for him.
	if len(rep.Room.Members) != 1 || !rep.Room.Playing {
		t.Fatalf("room %+v", rep.Room)
	}
	if err := s.Leave(a, r.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Join(ctx, b, r.Code); !errors.Is(err, ErrNotFound) {
		t.Fatalf("closed room: %v", err)
	}
}

func TestNextEpisodeMovesEveryone(t *testing.T) {
	s, c, _ := setup(t)
	a, b := person("Alice"), person("Bruno")
	r := open(t, s, a, 0)
	ctx := context.Background()
	_, _ = s.Join(ctx, b, r.Code)
	c.add(10 * time.Second)
	_, _ = s.Heartbeat(a, r.ID, Beat{})
	_, _ = s.Heartbeat(b, r.ID, Beat{})
	next := id.Encode(id.Item, id.New())
	rep, err := s.Act(ctx, b, r.ID, Action{Type: "item", ItemID: next, TitleID: film, Season: 1, Episode: 2})
	if err != nil {
		t.Fatal(err)
	}
	m := rep.Room.Media
	if m.ItemID != next || m.TitleID != film || m.Season != 1 || m.Episode != 2 || rep.Room.PositionMs != 0 || !rep.Room.Playing {
		t.Fatalf("room %+v", rep.Room)
	}
	v := rep.Room.Version
	// The other member moves too and says so: nothing changes twice.
	rep, _ = s.Act(ctx, a, r.ID, Action{Type: "item", ItemID: next, TitleID: film, Season: 1, Episode: 2})
	if rep.Room.Version != v+1 || rep.Room.Media.ItemID != next {
		t.Fatalf("second move %+v", rep.Room)
	}
}

func TestLimits(t *testing.T) {
	s, _, _ := setup(t)
	ctx := context.Background()
	a := person("Alice")
	r := open(t, s, a, 0)
	var err error
	for range actionsPerSecond + 1 {
		_, err = s.Act(ctx, a, r.ID, Action{Type: "pause"})
	}
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("actions: %v", err)
	}
	g := person("Guesser")
	for range joinsPerMinute + 1 {
		_, err = s.Join(ctx, g, "AAAAAA")
	}
	if !errors.Is(err, ErrRateLimited) {
		t.Fatalf("joins: %v", err)
	}
	if _, err := s.Act(ctx, a, r.ID, Action{Type: "seek"}); err == nil {
		t.Fatal("seek without a position")
	}
	if _, err := s.Create(ctx, a, Action{ItemID: "nope", PositionMs: ms(0)}); err == nil {
		t.Fatal("bad item id")
	}
	// Opening a second room leaves the first.
	r2 := open(t, s, a, 0)
	if _, err := s.Get(a, r.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("first room still there: %v", err)
	}
	if _, err := s.Get(a, r2.ID); err != nil {
		t.Fatal(err)
	}
	// Off closes everything.
	(&Module{S: s}).Configure(ctx, false, nil)
	(&Module{S: s}).Configure(ctx, true, nil)
	if _, err := s.Get(a, r2.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("after off: %v", err)
	}
}
