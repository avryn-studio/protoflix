package sqlstore_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
	"protoflix/server/internal/transcoding"
)

func sessionOf(v playback.View) id.ID {
	sid, _ := id.Decode(id.Session, v.ID)
	return sid
}

func hash32(d id.ID) []byte { return append(d.Bytes(), d.Bytes()...) }

func tokenOf(v playback.View) string {
	t := strings.TrimPrefix(v.Delivery.URL, "/api/v1/media/s/")
	if i := strings.IndexByte(t, '/'); i >= 0 {
		t = t[:i]
	}
	return t
}

// A session stops giving the file once the title is out of reach: at the next
// renewal and the next saved heartbeat.
func TestWithdrawingRightsEndsTheSession(t *testing.T) {
	e := newEnv(t)
	v := e.start(e.alice, playback.Request{ItemID: e.itemID})
	if f, err := e.svc.OpenFile(e.ctx, tokenOf(v)); err != nil {
		t.Fatal(err)
	} else {
		f.File.Close()
	}
	barred := e.alice
	barred.Policy.AgeLimit = identity.Age10 // the title has no rating
	if _, err := e.svc.Get(e.ctx, barred, sessionOf(v)); !errors.Is(err, playback.ErrNotFound) {
		t.Fatalf("token renewed after the rights were withdrawn: %v", err)
	}
	if _, err := e.svc.OpenFile(e.ctx, tokenOf(v)); !errors.Is(err, playback.ErrEnded) {
		t.Fatalf("file served after the rights were withdrawn: %v", err)
	}
}

func TestAHeartbeatNoticesWithdrawnRights(t *testing.T) {
	e := newEnv(t)
	v := e.start(e.alice, playback.Request{ItemID: e.itemID})
	barred := e.alice
	barred.Policy.AgeLimit = identity.Age10 // the title has no rating
	err := e.svc.Progress(e.ctx, barred, sessionOf(v), playback.ProgressEvent{PositionMs: 1000, State: "paused", Seq: 1, ClientEventAt: e.clk.now()})
	if !errors.Is(err, playback.ErrNotFound) {
		t.Fatalf("heartbeat accepted on a title out of reach: %v", err)
	}
	if _, err := e.svc.OpenFile(e.ctx, tokenOf(v)); !errors.Is(err, playback.ErrEnded) {
		t.Fatalf("file served after the heartbeat: %v", err)
	}
}

func (e *env) sql(q string, args ...any) {
	e.t.Helper()
	if _, err := e.db.Writer().ExecContext(e.ctx, q, args...); err != nil {
		e.t.Fatal(err)
	}
}

func TestADisabledAccountLosesItsMediaTokens(t *testing.T) {
	e := newEnv(t)
	v := e.start(e.alice, playback.Request{ItemID: e.itemID})
	e.sql(`UPDATE accounts SET state = 'disabled' WHERE id = ?`, e.alice.AccountID.Bytes())
	if _, err := e.svc.OpenFile(e.ctx, tokenOf(v)); !errors.Is(err, playback.ErrEnded) {
		t.Fatalf("file served to a disabled account: %v", err)
	}
}

func TestARevokedDeviceLosesItsMediaTokens(t *testing.T) {
	e := newEnv(t)
	dev := id.New()
	now := e.clk.now().UnixMilli()
	e.sql(`INSERT INTO devices (id, name, client, secret_hash, created_at, last_seen_at, last_network) VALUES (?, 'TV', 'test', ?, ?, ?, 'local')`, dev.Bytes(), hash32(dev), now, now)
	e.sql(`INSERT INTO account_sessions (id, account_id, device_id, token_hash, state, created_at, last_used_at, idle_expires_at, absolute_expires_at)
	       VALUES (?, ?, ?, ?, 'active', ?, ?, ?, ?)`, dev.Bytes(), e.alice.AccountID.Bytes(), dev.Bytes(), hash32(dev), now, now, now+1e7, now+1e7)
	p := e.alice
	p.DeviceID = dev
	v := e.start(p, playback.Request{ItemID: e.itemID})
	if f, err := e.svc.OpenFile(e.ctx, tokenOf(v)); err != nil {
		t.Fatalf("device still allowed: %v", err)
	} else {
		f.File.Close()
	}
	e.sql(`UPDATE account_sessions SET state = 'revoked' WHERE id = ?`, dev.Bytes())
	if _, err := e.svc.OpenFile(e.ctx, tokenOf(v)); !errors.Is(err, playback.ErrEnded) {
		t.Fatalf("file served to a revoked device: %v", err)
	}
}

// One account cannot hold every conversion of the server.
func TestAnAccountHoldsTwoConversionsAtMost(t *testing.T) {
	e := newEnv(t)
	e.withRunner()
	devA, devB, devC := id.New(), id.New(), id.New()
	on := func(d id.ID) identity.Principal {
		now := e.clk.now().UnixMilli()
		e.sql(`INSERT OR IGNORE INTO devices (id, name, client, secret_hash, created_at, last_seen_at, last_network) VALUES (?, 'T', 'test', ?, ?, ?, 'local')`, d.Bytes(), hash32(d), now, now)
		p := e.alice
		p.DeviceID = d
		return p
	}
	a := e.start(on(devA), playback.Request{ItemID: e.mkvID})
	e.clk.t = e.clk.t.Add(time.Second)
	e.start(on(devB), playback.Request{ItemID: e.mkvID})
	e.clk.t = e.clk.t.Add(time.Second)

	r := playback.Request{ItemID: e.mkvID, Client: playback.ClientCaps{Profile: "web-chromium@1"}}
	if _, err := e.svc.Start(e.ctx, on(devC), r); !errors.Is(err, playback.ErrTooManyRuns) {
		t.Fatalf("third conversion from a third device: %v", err)
	}
	// Someone else is not concerned.
	e.start(e.bob, playback.Request{ItemID: e.mkvID})

	// A player that was closed gives way to the next one on the same device.
	if _, err := e.svc.Start(e.ctx, on(devA), r); err != nil {
		t.Fatalf("new conversion on a device that holds one: %v", err)
	}
	if rec, err := e.store.Get(e.ctx, sessionOf(a)); err != nil || rec.EndedAt == nil {
		t.Fatalf("the old session of that device goes on: %+v, %v", rec, err)
	}
}

// The next episode, prepared during the credits, does not end the episode
// still playing on that device, even when the account holds two conversions.
func TestThePreparedNextEpisodeLeavesTheCurrentOnePlaying(t *testing.T) {
	e := newEnv(t)
	e.withRunner()
	devA, devB, devC := id.New(), id.New(), id.New()
	on := func(d id.ID) identity.Principal {
		now := e.clk.now().UnixMilli()
		e.sql(`INSERT OR IGNORE INTO devices (id, name, client, secret_hash, created_at, last_seen_at, last_network) VALUES (?, 'T', 'test', ?, ?, ?, 'local')`, d.Bytes(), hash32(d), now, now)
		p := e.alice
		p.DeviceID = d
		return p
	}
	a := e.start(on(devA), playback.Request{ItemID: e.mkvID})
	e.clk.t = e.clk.t.Add(time.Second)
	b := e.start(on(devB), playback.Request{ItemID: e.mkvID})
	e.clk.t = e.clk.t.Add(time.Second)
	live := func(v playback.View) bool {
		rec, err := e.store.Get(e.ctx, sessionOf(v))
		return err == nil && rec.EndedAt == nil
	}

	follows := sessionOf(a)
	r := playback.Request{ItemID: e.mkvID, Client: playback.ClientCaps{Profile: "web-chromium@1"}, Follows: &follows}
	next, err := e.svc.Start(e.ctx, on(devA), r)
	if err != nil {
		t.Fatalf("next episode prepared: %v", err)
	}
	if !live(a) || !live(b) {
		t.Fatal("preparing the next episode ended a session")
	}
	// Prepared again (another episode chosen): the first preparation gives
	// way, not the episode playing.
	e.clk.t = e.clk.t.Add(time.Second)
	if _, err := e.svc.Start(e.ctx, on(devA), r); err != nil {
		t.Fatalf("second preparation: %v", err)
	}
	if !live(a) || live(next) {
		t.Fatalf("second preparation: playing %v, first preparation %v", live(a), live(next))
	}
	// Another device's session is followed by no one but that device.
	other := sessionOf(b)
	r.Follows = &other
	if _, err := e.svc.Start(e.ctx, on(devC), r); !errors.Is(err, playback.ErrTooManyRuns) {
		t.Fatalf("following another device's session: %v", err)
	}
}

// A session the player never reported on, closed (the next episode prepared,
// then not taken), leaves the title's resume point and date as they were.
func TestAPreparedSessionNotTakenLeavesNoProgress(t *testing.T) {
	e := newEnv(t)
	v := e.start(e.alice, playback.Request{ItemID: e.itemID, StartPositionMs: 60000})
	e.clk.t = e.clk.t.Add(10 * time.Second)
	if err := e.svc.Stop(e.ctx, e.alice, sessionOf(v)); err != nil {
		t.Fatal(err)
	}
	got, err := e.store.ProgressOf(e.ctx, e.alice.AccountID, []id.ID{e.itemID})
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := got[e.itemID]; ok {
		t.Fatalf("progress written by a session never played: %+v", p)
	}
}

// Clearing one's history also clears what the administrator sees of it, and
// only that.
func TestClearingTheHistoryClearsTheAdministratorsView(t *testing.T) {
	e := newEnv(t)
	done := e.start(e.alice, playback.Request{ItemID: e.itemID})
	if err := e.svc.Stop(e.ctx, e.alice, sessionOf(done)); err != nil {
		t.Fatal(err)
	}
	other := e.start(e.bob, playback.Request{ItemID: e.itemID})
	if err := e.svc.Stop(e.ctx, e.bob, sessionOf(other)); err != nil {
		t.Fatal(err)
	}
	live := e.start(e.alice, playback.Request{ItemID: e.itemID})
	if err := e.cat.ClearHistory(e.ctx, e.alice); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Get(e.ctx, sessionOf(done)); !errors.Is(err, playback.ErrNotFound) {
		t.Fatalf("ended session kept: %v", err)
	}
	if _, err := e.store.Get(e.ctx, sessionOf(other)); err != nil {
		t.Fatalf("session of another account gone: %v", err)
	}
	if _, err := e.store.Get(e.ctx, sessionOf(live)); err != nil {
		t.Fatalf("session in progress gone: %v", err)
	}
}

// Taking one viewing out of the history takes what the administrator sees of
// that work with its last entry, not before (revue V1 3.2).
func TestRemovingAHistoryEntryClearsTheWorkWithItsLastEntry(t *testing.T) {
	e := newEnv(t)
	done := e.start(e.alice, playback.Request{ItemID: e.itemID})
	if err := e.svc.Stop(e.ctx, e.alice, sessionOf(done)); err != nil {
		t.Fatal(err)
	}
	first, second := id.New(), id.New()
	for i, h := range []id.ID{first, second} {
		if _, err := e.db.Writer().ExecContext(e.ctx, `INSERT INTO watch_history (id, account_id, item_id, watched_at) VALUES (?, ?, ?, ?)`,
			h.Bytes(), e.alice.AccountID.Bytes(), e.itemID.Bytes(), int64(100+i)); err != nil {
			t.Fatal(err)
		}
	}
	if err := e.cat.RemoveFromHistory(e.ctx, e.bob, first); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("another account's entry: %v", err)
	}
	if err := e.cat.RemoveFromHistory(e.ctx, e.alice, first); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Get(e.ctx, sessionOf(done)); err != nil {
		t.Fatalf("ended session gone while the work is still in the history: %v", err)
	}
	if err := e.cat.RemoveFromHistory(e.ctx, e.alice, first); !errors.Is(err, catalog.ErrNotFound) {
		t.Fatalf("an entry removed twice: %v", err)
	}
	if err := e.cat.RemoveFromHistory(e.ctx, e.alice, second); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.Get(e.ctx, sessionOf(done)); !errors.Is(err, playback.ErrNotFound) {
		t.Fatalf("ended session kept after the last entry: %v", err)
	}
}

// gatedRunner holds its first Start until gate closes, as an FFmpeg that is
// slow to start.
type gatedRunner struct {
	*fakeRunner
	mu      sync.Mutex
	calls   int
	entered chan struct{}
	gate    chan struct{}
}

func (g *gatedRunner) Start(ctx context.Context, sid id.ID, spec transcoding.Spec) error {
	g.mu.Lock()
	g.calls++
	first := g.calls == 1
	g.mu.Unlock()
	if first {
		close(g.entered)
		<-g.gate
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.fakeRunner.Start(ctx, sid, spec)
}

func (g *gatedRunner) Stop(sid id.ID) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.fakeRunner.Stop(sid)
}

// A second device of the same account does not wait for the first one's
// conversion to start; the account's cap still counts both.
func TestTwoDevicesOfAnAccountStartTogether(t *testing.T) {
	e := newEnv(t)
	g := &gatedRunner{fakeRunner: &fakeRunner{live: map[id.ID]transcoding.Spec{}, dir: e.t.TempDir()},
		entered: make(chan struct{}), gate: make(chan struct{})}
	e.svc = playback.NewService(e.store, e.cat.Playable, e.signer, playback.Options{AllowExperimental: true, Now: e.clk.now, Runner: g})
	on := func(d id.ID) identity.Principal {
		now := e.clk.now().UnixMilli()
		e.sql(`INSERT OR IGNORE INTO devices (id, name, client, secret_hash, created_at, last_seen_at, last_network) VALUES (?, 'T', 'test', ?, ?, ?, 'local')`, d.Bytes(), hash32(d), now, now)
		p := e.alice
		p.DeviceID = d
		return p
	}
	devA, devB, devC := on(id.New()), on(id.New()), on(id.New())
	r := playback.Request{ItemID: e.mkvID, Client: playback.ClientCaps{Profile: "web-chromium@1"}}
	first := make(chan error, 1)
	go func() {
		_, err := e.svc.Start(e.ctx, devA, r)
		first <- err
	}()
	<-g.entered
	second := make(chan error, 1)
	go func() {
		_, err := e.svc.Start(e.ctx, devB, r)
		second <- err
	}()
	select {
	case err := <-second:
		if err != nil {
			t.Fatalf("second device: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the second device waited for the first one's conversion")
	}
	// Both are counted, the first one still starting.
	if _, err := e.svc.Start(e.ctx, devC, r); !errors.Is(err, playback.ErrTooManyRuns) {
		t.Fatalf("third device while the first starts: %v", err)
	}
	close(g.gate)
	if err := <-first; err != nil {
		t.Fatalf("first device: %v", err)
	}
}
