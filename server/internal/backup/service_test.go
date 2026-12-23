package backup

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

type memStore struct {
	st  Settings
	all []Destination
}

func (m *memStore) Settings(context.Context) (Settings, error) { return m.st, nil }
func (m *memStore) SetKey(_ context.Context, p []byte, at time.Time) error {
	m.st.PublicKey, m.st.KeyCreatedAt = p, at
	return nil
}
func (m *memStore) SetSchedule(_ context.Context, s Schedule) error { m.st.Schedule = s; return nil }
func (m *memStore) Destinations(context.Context) ([]Destination, error) {
	return append([]Destination(nil), m.all...), nil
}
func (m *memStore) Save(_ context.Context, d Destination) error {
	for i := range m.all {
		if m.all[i].ID == d.ID {
			m.all[i] = d
			return nil
		}
	}
	m.all = append(m.all, d)
	return nil
}
func (m *memStore) Record(ctx context.Context, d Destination) error { return m.Save(ctx, d) }
func (m *memStore) Delete(_ context.Context, d id.ID) error {
	for i := range m.all {
		if m.all[i].ID == d {
			m.all = append(m.all[:i], m.all[i+1:]...)
			return nil
		}
	}
	return ErrNotFound
}

type rig struct {
	*Service
	store *memStore
	data  string
	now   time.Time
	log   bytes.Buffer
	asked int
}

func newRig(t *testing.T) *rig {
	r := &rig{store: &memStore{st: Settings{Schedule: Schedule{Enabled: true, EveryDays: 1, Hour: 4}}}, data: t.TempDir(),
		now: time.Date(2026, 12, 1, 15, 0, 0, 0, time.UTC)}
	write(t, filepath.Join(r.data, "db"), "live")
	write(t, filepath.Join(r.data, "key"), "secret of the server")
	write(t, filepath.Join(r.data, "modules", "m", "data", "x"), "module data")
	write(t, filepath.Join(r.data, "cache", "x"), "made again")
	r.Service = New(Options{Store: r.store, WorkDir: filepath.Join(r.data, "backups"), Server: "aaaaaaaa", Version: "test", Schema: 80,
		Source: Source{DataDir: r.data, Database: "db", Required: []string{"key"},
			Exclude: func(rel string, _ bool) bool { return rel == "cache" || rel == "backups" }},
		Snapshot: func(_ context.Context, dest string) error {
			return os.WriteFile(dest, []byte("consistent copy"), 0o600)
		},
		Enqueue: func(context.Context, time.Time, bool) (string, error) { r.asked++; return "job", nil },
		Log:     slog.New(slog.NewTextHandler(&r.log, nil)),
		Now:     func() time.Time { return r.now }})
	return r
}

func TestBackupsToEveryDestination(t *testing.T) {
	r := newRig(t)
	ctx := t.Context()
	f := newFakeS3(t)
	if _, err := r.BackUpNow(ctx); !errors.Is(err, ErrNoKey) {
		t.Fatalf("without a key: %v", err)
	}
	key := testKey(9)
	if err := r.SetRecoveryKey(ctx, key); err != nil {
		t.Fatal(err)
	}
	if _, err := r.BackUpNow(ctx); !errors.Is(err, ErrNoDestination) {
		t.Fatalf("without a destination: %v", err)
	}
	dir := t.TempDir()
	if _, err := r.SaveDestination(ctx, nil, Input{Kind: KindFolder, Path: dir, Keep: 2}); err != nil {
		t.Fatal(err)
	}
	cfg := f.config()
	s3id, err := r.SaveDestination(ctx, nil, Input{Kind: KindS3, S3: &cfg, Secret: s3Secret, Keep: 3})
	if err != nil {
		t.Fatal(err)
	}
	var refusal *Error
	if _, err := r.SaveDestination(ctx, nil, Input{Kind: KindFolder, Path: dir}); !errors.As(err, &refusal) || refusal.Code != "backup_destination_exists" {
		t.Fatalf("twice the same: %v", err)
	}

	// Five days: each destination keeps its own number.
	for range 5 {
		r.now = r.now.AddDate(0, 0, 1)
		if rep, err := r.Do(ctx, r.now, nil); err != nil || rep.Sent != 2 {
			t.Fatalf("%+v %v", rep, err)
		}
	}
	names, _ := filepath.Glob(filepath.Join(dir, "*"+Extension))
	if len(names) != 2 || len(f.objects) != 3 {
		t.Fatalf("%d in the folder, %d in the bucket", len(names), len(f.objects))
	}
	if left, _ := os.ReadDir(filepath.Join(r.data, "backups")); len(left) != 0 {
		t.Fatalf("left on the server: %v", left)
	}

	// The latest one opens with the key, and holds what it must.
	k, _ := ParseRecoveryKey(key)
	file, err := os.Open(names[1])
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	out := t.TempDir()
	m, _, err := ReadArchive(ctx, file, k, out)
	if err != nil || m.SchemaVersion != 80 || m.ServerVersion != "test" {
		t.Fatalf("%+v %v", m, err)
	}
	if read(t, filepath.Join(out, "db")) != "consistent copy" || read(t, filepath.Join(out, "key")) != "secret of the server" || read(t, filepath.Join(out, "modules", "m", "data", "x")) != "module data" {
		t.Fatal("content")
	}
	if _, err := os.Stat(filepath.Join(out, "cache")); err == nil {
		t.Fatal("the cache is in the backup")
	}

	// The storage fails: the folder is served, good copies stay, the second
	// try goes to the storage alone.
	f.fail = func(*http.Request) int { return 500 }
	r.now = r.now.AddDate(0, 0, 1)
	asked := r.now
	rep, err := r.Do(ctx, asked, nil)
	if err == nil || rep.Sent != 1 || rep.Failed != 1 || len(f.objects) != 3 {
		t.Fatalf("%+v %v", rep, err)
	}
	v, _ := r.View(ctx)
	if d := v.Destinations[1]; d.Failures != 1 || d.LastError != S3Refused && d.LastError != S3Unreachable || d.LastSuccess == nil || d.Copies != 3 {
		t.Fatalf("%+v", d)
	}
	f.fail = nil
	r.now = r.now.Add(15 * time.Minute)
	if rep, err := r.Do(ctx, asked, nil); err != nil || rep.Sent != 1 {
		t.Fatalf("second try: %+v %v", rep, err)
	}
	v, _ = r.View(ctx)
	if v.Destinations[1].Failures != 0 || v.Destinations[1].LastError != "" {
		t.Fatalf("%+v", v.Destinations[1])
	}

	// No secret in what the page reads, nor in the log.
	b, _ := json.Marshal(v)
	for _, secret := range []string{s3Secret, key, key[5:14]} {
		if strings.Contains(string(b), secret) || strings.Contains(r.log.String(), secret) {
			t.Fatal("a secret shows")
		}
	}

	// The kept secret does not follow the destination to another address.
	other := cfg
	other.Endpoint = "https://elsewhere.example"
	if _, err := r.SaveDestination(ctx, &s3id, Input{S3: &other}); !errors.As(err, &refusal) || refusal.Code != "backup_s3_invalid" {
		t.Fatalf("moved without its secret: %v", err)
	}
	if _, err := r.SaveDestination(ctx, &s3id, Input{S3: &cfg, Keep: 30}); err != nil || r.store.all[1].Keep != 30 || r.store.all[1].Secret != s3Secret {
		t.Fatalf("change: %v", err)
	}
	if _, same, err := r.CheckRecoveryKey(ctx, key); err != nil || !same {
		t.Fatal("the key is not recognised")
	}
	if _, same, err := r.CheckRecoveryKey(ctx, testKey(3)); err != nil || same {
		t.Fatal("another key is")
	}
}

func TestAFailedArchiveLeavesGoodCopies(t *testing.T) {
	r := newRig(t)
	ctx := t.Context()
	dir := t.TempDir()
	_ = r.SetRecoveryKey(ctx, testKey(1))
	if _, err := r.SaveDestination(ctx, nil, Input{Kind: KindFolder, Path: dir, Keep: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Do(ctx, r.now, nil); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.AddDate(0, 0, 1)
	if err := os.Remove(filepath.Join(r.data, "key")); err != nil { // a backup without it is worthless
		t.Fatal(err)
	}
	if _, err := r.Do(ctx, r.now, nil); ReasonOf(err, "") != ArchiveFailed {
		t.Fatalf("%v", err)
	}
	if names, _ := filepath.Glob(filepath.Join(dir, "*"+Extension)); len(names) != 1 {
		t.Fatalf("%v", names)
	}
	if left, _ := os.ReadDir(filepath.Join(r.data, "backups")); len(left) != 0 {
		t.Fatalf("left: %v", left)
	}
}

func TestSchedule(t *testing.T) {
	at := func(day, hour, minute int) time.Time { return time.Date(2026, 12, day, hour, minute, 0, 0, time.UTC) }
	p := func(t time.Time) *time.Time { return &t }
	daily, weekly := Schedule{true, 1, 4}, Schedule{true, 7, 4}
	for name, c := range map[string]struct {
		s    Schedule
		d    Destination
		want time.Time
	}{
		"just added":               {daily, Destination{CreatedAt: at(1, 15, 0)}, at(2, 4, 0)},
		"added before the hour":    {daily, Destination{CreatedAt: at(1, 2, 0)}, at(1, 4, 0)},
		"daily":                    {daily, Destination{LastAttempt: p(at(2, 4, 0)), LastSuccess: p(at(2, 4, 3))}, at(3, 4, 0)},
		"by hand in the afternoon": {daily, Destination{LastAttempt: p(at(2, 15, 0)), LastSuccess: p(at(2, 15, 3))}, at(3, 4, 0)},
		"weekly":                   {weekly, Destination{LastAttempt: p(at(2, 4, 0)), LastSuccess: p(at(2, 4, 3))}, at(9, 4, 0)},
		"weekly, the last failed":  {weekly, Destination{LastAttempt: p(at(9, 4, 0)), LastSuccess: p(at(2, 4, 3))}, at(10, 4, 0)},
	} {
		if got := nextAt(c.s, c.d, at(20, 0, 0)); !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}

	r := newRig(t)
	ctx := t.Context()
	_ = r.SetRecoveryKey(ctx, testKey(1))
	if _, err := r.SaveDestination(ctx, nil, Input{Kind: KindFolder, Path: t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if _ = r.Tick(ctx); r.asked != 0 {
		t.Fatal("too early")
	}
	r.now = r.now.AddDate(0, 0, 3) // the server was off for three days
	if _ = r.Tick(ctx); r.asked != 1 {
		t.Fatal("not caught up")
	}
	_ = r.SetSchedule(ctx, Schedule{Enabled: false, EveryDays: 1, Hour: 4})
	if _ = r.Tick(ctx); r.asked != 1 {
		t.Fatal("asked while off")
	}
	if err := r.SetSchedule(ctx, Schedule{EveryDays: 3}); err == nil {
		t.Fatal("every 3 days accepted")
	}
}
