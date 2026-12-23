package workerapi

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

type bench struct {
	queue *jobs.Queue
	store *memStore
	key   ed25519.PrivateKey
	url   string
	dir   string // where the workers' files arrive

	mu      sync.Mutex
	applied map[id.ID]string // job → what the uploaded file held
	failed  []id.ID
}

func newBench(t *testing.T, prepare func(context.Context, json.RawMessage, []string) (json.RawMessage, bool)) *bench {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "protoflix.db")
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
	q, err := jobs.NewQueue(db, jobs.QueueOptions{BackoffBase: time.Millisecond, BackoffMax: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	_, key, _ := ed25519.GenerateKey(nil)
	b := &bench{queue: q, store: &memStore{}, key: key, applied: map[id.ID]string{}, dir: filepath.Join(t.TempDir(), "up")}
	srv := NewServer(Options{Queue: q, Store: b.store, Key: key, Dir: b.dir, Kinds: map[string]Kind{
		"convert": {
			Prepare: prepare,
			Apply: func(_ context.Context, j jobs.Job, _ json.RawMessage, output string) (json.RawMessage, error) {
				data, err := os.ReadFile(output)
				if err != nil {
					return nil, err
				}
				b.mu.Lock()
				b.applied[j.ID] = string(data)
				b.mu.Unlock()
				return json.RawMessage(`{"ok":true}`), nil
			},
			Failed: func(_ context.Context, j jobs.Job, _ jobs.JobError) {
				b.mu.Lock()
				b.failed = append(b.failed, j.ID)
				b.mu.Unlock()
			},
			MaxOutput: 1 << 20,
			Call: func(_ context.Context, j jobs.Job, c Call) (json.RawMessage, error) {
				if c.Op == "refuse" {
					return nil, jobs.Permanent("not_issued", errors.New("not yours"))
				}
				var sent string
				if c.Upload != "" {
					b, _ := os.ReadFile(c.Upload)
					sent = string(b)
				}
				return json.Marshal(map[string]any{"job": id.Encode(id.Job, j.ID), "op": c.Op, "body": c.Body, "sent": sent})
			},
		},
	}})
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	sctx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { _ = srv.ServeListener(sctx, ln); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	b.url = "https://" + ln.Addr().String()
	return b
}

func (b *bench) enroll(t *testing.T, name string) (Worker, string) {
	t.Helper()
	w, token, err := Enroll(context.Background(), b.store, name, Pin(b.key.Public().(ed25519.PublicKey)), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return w, token
}

func (b *bench) client(t *testing.T, token string, roots ...string) *Client {
	t.Helper()
	c, err := NewClient(b.url, token, Hello{Version: "test", Types: []string{"convert", "scan"}, Roots: roots})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func (b *bench) enqueue(t *testing.T, typ, payload string) id.ID {
	t.Helper()
	j, _, err := b.queue.Enqueue(context.Background(), jobs.EnqueueRequest{Type: typ, Payload: json.RawMessage(payload), MaxAttempts: 2})
	if err != nil {
		t.Fatal(err)
	}
	return j.ID
}

func (b *bench) state(t *testing.T, j id.ID) jobs.Job {
	t.Helper()
	got, err := b.queue.Get(context.Background(), j)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

// A worker takes a job through the API, sends its file, and the coordinator
// writes the outcome: the whole path of a remote conversion, in TLS, through
// the same runner as the server's.
func TestARemoteWorkerRunsAJob(t *testing.T) {
	b := newBench(t, nil)
	_, token := b.enroll(t, "gpu")
	c := b.client(t, token, "/srv")
	reply, err := c.Hello(context.Background())
	if err != nil || len(reply.Types) != 1 || reply.Types[0] != "convert" {
		t.Fatalf("hello: %+v %v", reply, err)
	}
	job := b.enqueue(t, "convert", `{"n":1}`)
	scan := b.enqueue(t, "scan", `{}`) // not handed out to workers

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	work := t.TempDir()
	runner, err := jobs.NewRunner(c, []jobs.HandlerSpec{
		{Type: "convert", Handler: func(ctx context.Context, l jobs.Lease, p jobs.Progress) (json.RawMessage, error) {
			p(0.5)
			f := filepath.Join(work, "out")
			if err := os.WriteFile(f, []byte("made far away "+string(l.Payload)), 0o600); err != nil {
				return nil, err
			}
			return nil, c.Upload(ctx, l.JobID, f)
		}},
		{Type: "scan", Handler: func(context.Context, jobs.Lease, jobs.Progress) (json.RawMessage, error) { return nil, nil }},
	}, jobs.RunnerOptions{Worker: jobs.WorkerInfo{ID: c.Instance(), Kind: "remote"}, PollInterval: 20 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	go runner.Run(ctx)
	waitFor(t, func() bool { return b.state(t, job).State == jobs.StateSucceeded })
	cancel()
	b.mu.Lock()
	got := b.applied[job]
	b.mu.Unlock()
	if got != `made far away {"n":1}` {
		t.Fatalf("applied %q", got)
	}
	if j := b.state(t, job); string(j.Result) != `{"ok":true}` {
		t.Fatalf("result %s", j.Result)
	}
	if at, err := b.queue.Attempts(context.Background(), job); err != nil || len(at) != 1 || !jobLeaseRemote(at[0].Worker) {
		t.Fatalf("attempts %+v %v", at, err)
	}
	if s := b.state(t, scan); s.State != jobs.StateQueued {
		t.Fatalf("a job no worker may take went to one: %s", s.State)
	}
	list, _ := b.store.List(context.Background())
	if len(list) != 1 || list[0].LastSeenAt == nil || list[0].Version != "test" {
		t.Fatalf("worker not seen: %+v", list)
	}
}

func jobLeaseRemote(owner string) bool { return len(owner) > 7 && owner[:7] == "remote-" }

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for range 500 {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("timed out")
}

// A token for another server's key is refused before anything is sent: the
// worker takes no certificate but the one its token names.
func TestAWorkerTakesOnlyThePinnedKey(t *testing.T) {
	b := newBench(t, nil)
	_, other, _ := ed25519.GenerateKey(nil)
	_, token, err := Enroll(context.Background(), b.store, "w", Pin(other.Public().(ed25519.PublicKey)), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := b.client(t, token).Hello(context.Background()); !errors.Is(err, ErrNotPinned) {
		t.Fatalf("another key answered: %v", err)
	}
	if _, err := NewClient(b.url, "not-a-token", Hello{}); !errors.Is(err, ErrBadToken) {
		t.Fatalf("bad token: %v", err)
	}
	if _, err := NewClient("http://"+b.url[8:], token, Hello{}); err == nil {
		t.Fatal("plain http accepted")
	}
}

// A revoked worker is refused at once; a worker cannot report on a job another
// one holds; a job a worker cannot read goes back without counting an attempt.
func TestWorkersStayInTheirLane(t *testing.T) {
	b := newBench(t, func(_ context.Context, p json.RawMessage, roots []string) (json.RawMessage, bool) {
		var v struct{ Root string }
		_ = json.Unmarshal(p, &v)
		for _, r := range roots {
			if r == v.Root {
				return p, true
			}
		}
		return nil, false
	})
	ctx := context.Background()
	wa, ta := b.enroll(t, "a")
	_, tb := b.enroll(t, "b")
	ca, cb := b.client(t, ta, "/films"), b.client(t, tb, "/series")
	for _, c := range []*Client{ca, cb} {
		if _, err := c.Hello(ctx); err != nil {
			t.Fatal(err)
		}
	}
	films := b.enqueue(t, "convert", `{"Root":"/films"}`)

	// b does not see /films: the job comes back to the queue, its attempt not counted.
	if got, err := cb.Claim(ctx, jobs.WorkerInfo{}, []string{"convert"}, 4); err != nil || len(got) != 0 {
		t.Fatalf("b got %v %v", got, err)
	}
	if j := b.state(t, films); j.State != jobs.StateQueued || j.Attempts != 0 {
		t.Fatalf("after b: %s, %d attempts", j.State, j.Attempts)
	}
	got, err := ca.Claim(ctx, jobs.WorkerInfo{}, []string{"convert"}, 4)
	if err != nil || len(got) != 1 || got[0].JobID != films {
		t.Fatalf("a got %v %v", got, err)
	}
	// b cannot finish, fail or send a file for a's job.
	if err := cb.Complete(ctx, jobs.WorkerInfo{}, films, nil); !errors.Is(err, jobs.ErrLeaseLost) {
		t.Fatalf("b completed a's job: %v", err)
	}
	if err := cb.Fail(ctx, jobs.WorkerInfo{}, films, jobs.JobError{Code: "x"}); !errors.Is(err, jobs.ErrLeaseLost) {
		t.Fatalf("b failed a's job: %v", err)
	}
	f := filepath.Join(t.TempDir(), "f")
	_ = os.WriteFile(f, []byte("x"), 0o600)
	if err := cb.Upload(ctx, films, f); !errors.Is(err, jobs.ErrLeaseLost) {
		t.Fatalf("b sent a file for a's job: %v", err)
	}
	// a fails it for good: the kind is told.
	if err := ca.Fail(ctx, jobs.WorkerInfo{}, films, jobs.JobError{Code: "conversion_failed", Message: "no"}); err != nil {
		t.Fatal(err)
	}
	b.mu.Lock()
	failed := len(b.failed) == 1 && b.failed[0] == films
	b.mu.Unlock()
	if !failed || b.state(t, films).State != jobs.StateFailed {
		t.Fatalf("permanent failure not told: %v %s", b.failed, b.state(t, films).State)
	}
	// Revoked: refused from the next request.
	if err := b.store.Revoke(ctx, wa.ID); err != nil {
		t.Fatal(err)
	}
	var ae *apiError
	if _, err := ca.Hello(ctx); !errors.As(err, &ae) || ae.Status != 401 {
		t.Fatalf("revoked worker: %v", err)
	}
	select {
	case <-ca.Refused():
	default:
		t.Fatal("a refused token is not told: the worker would ask forever")
	}
}

// A coordinator restarted forgets what each worker sees: the worker says it
// again on its own when asked.
func TestAClaimBeforeHelloSaysHelloFirst(t *testing.T) {
	b := newBench(t, nil)
	_, token := b.enroll(t, "w")
	c := b.client(t, token, "/srv")
	b.enqueue(t, "convert", `{}`)
	got, err := c.Claim(context.Background(), jobs.WorkerInfo{}, []string{"convert"}, 1)
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
}

func TestEnrollRefusesBadAndTakenNames(t *testing.T) {
	b := newBench(t, nil)
	b.enroll(t, "gpu")
	pin := Pin(b.key.Public().(ed25519.PublicKey))
	if _, _, err := Enroll(context.Background(), b.store, "gpu", pin, time.Now()); !errors.Is(err, ErrNameTaken) {
		t.Fatalf("taken: %v", err)
	}
	if _, _, err := Enroll(context.Background(), b.store, " ", pin, time.Now()); !errors.Is(err, ErrBadName) {
		t.Fatalf("empty: %v", err)
	}
}

// memStore keeps workers in memory: the SQLite one has its own test (sqlstore).
type memStore struct {
	mu      sync.Mutex
	workers []Worker
	hashes  [][]byte
}

func (m *memStore) Add(_ context.Context, w Worker, h []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, o := range m.workers {
		if o.Name == w.Name {
			return ErrNameTaken
		}
	}
	m.workers, m.hashes = append(m.workers, w), append(m.hashes, h)
	return nil
}

func (m *memStore) List(context.Context) ([]Worker, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]Worker(nil), m.workers...), nil
}

func (m *memStore) Revoke(_ context.Context, w id.ID) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, o := range m.workers {
		if o.ID == w {
			m.workers, m.hashes = append(m.workers[:i], m.workers[i+1:]...), append(m.hashes[:i], m.hashes[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}

func (m *memStore) ByTokenHash(_ context.Context, h []byte) (Worker, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i, o := range m.hashes {
		if string(o) == string(h) {
			return m.workers[i], nil
		}
	}
	return Worker{}, ErrNotFound
}

func (m *memStore) Seen(_ context.Context, w id.ID, version string, types []string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for i := range m.workers {
		if m.workers[i].ID == w {
			m.workers[i].LastSeenAt, m.workers[i].Version, m.workers[i].Types = &at, version, types
		}
	}
	return nil
}

// A worker asks the coordinator about the job it holds, and only that one;
// what Prepare gives is what the worker gets (ADR 0020, step 3b).
func TestAWorkerCallsAboutItsOwnJob(t *testing.T) {
	b := newBench(t, func(_ context.Context, p json.RawMessage, _ []string) (json.RawMessage, bool) {
		return json.RawMessage(`{"prepared":true}`), true
	})
	ctx := context.Background()
	_, tokA := b.enroll(t, "a")
	_, tokB := b.enroll(t, "b")
	a, other := b.client(t, tokA), b.client(t, tokB)
	for _, c := range []*Client{a, other} {
		if _, err := c.Hello(ctx); err != nil {
			t.Fatal(err)
		}
	}
	j := b.enqueue(t, "convert", `{"secret":"left here"}`)
	got, err := a.Claim(ctx, jobs.WorkerInfo{ID: a.Instance()}, []string{"convert"}, 1)
	if err != nil || len(got) != 1 {
		t.Fatalf("claim: %v %v", got, err)
	}
	if string(got[0].Payload) != `{"prepared":true}` {
		t.Fatalf("payload %s", got[0].Payload)
	}
	var echo struct {
		Job, Op, Sent string
		Body          json.RawMessage
	}
	if err := a.Call(ctx, j, "next", map[string]int{"limit": 3}, &echo); err != nil {
		t.Fatal(err)
	}
	if echo.Job != id.Encode(id.Job, j) || echo.Op != "next" || string(echo.Body) != `{"limit":3}` || echo.Sent != "" {
		t.Fatalf("echo %+v", echo)
	}
	// A file sent before a call goes with it, once.
	part := filepath.Join(t.TempDir(), "part")
	_ = os.WriteFile(part, []byte("sheets"), 0o600)
	if err := a.Upload(ctx, j, part); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"sheets", ""} {
		if err := a.Call(ctx, j, "put", map[string]int{}, &echo); err != nil || echo.Sent != want {
			t.Fatalf("sent %q, want %q: %v", echo.Sent, want, err)
		}
	}
	if err := other.Call(ctx, j, "next", map[string]int{}, &echo); !errors.Is(err, jobs.ErrLeaseLost) {
		t.Fatalf("another worker's call: %v", err)
	}
	var je *jobs.JobError
	if err := a.Call(ctx, j, "refuse", map[string]int{}, &echo); !errors.As(err, &je) || je.Code != "not_issued" || je.Retryable {
		t.Fatalf("a refusal: %v", err)
	}
	if err := a.Call(ctx, j, "Bad-Op", map[string]int{}, &echo); err == nil {
		t.Fatal("a bad op name is answered")
	}
}
