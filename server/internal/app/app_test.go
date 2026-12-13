package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/sqlitedb"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func testConfig(t *testing.T) config.Config {
	t.Helper()
	cfg, err := config.Load(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	cfg.DataDir = t.TempDir()
	cfg.CacheDir = filepath.Join(cfg.DataDir, "cache")
	cfg.TranscodeDir = filepath.Join(cfg.CacheDir, "transcode")
	cfg.ShutdownTimeout = 2 * time.Second
	return cfg
}

// startRun launches Run on a random port and waits until /livez answers.
func startRun(t *testing.T, cfg config.Config) (base string, stop func() error) {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, cfg, discard, Options{Listener: ln}) }()

	base = "http://" + ln.Addr().String()
	deadline := time.Now().Add(5 * time.Second)
	for {
		resp, err := http.Get(base + "/livez")
		if err == nil {
			resp.Body.Close()
			break
		}
		select {
		case err := <-done:
			cancel()
			t.Fatalf("Run returned before serving: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			cancel()
			t.Fatalf("server never answered: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
	return base, func() error {
		cancel()
		select {
		case err := <-done:
			return err
		case <-time.After(5 * time.Second):
			t.Fatal("Run did not return after cancellation")
			return nil
		}
	}
}

func TestRunServesAndStopsGracefully(t *testing.T) {
	cfg := testConfig(t)
	base, stop := startRun(t, cfg)

	resp, err := http.Get(base + "/readyz")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("readyz = %d, want 200 with the database open", resp.StatusCode)
	}
	if _, err := os.Stat(cfg.DatabasePath()); err != nil {
		t.Fatalf("database not created: %v", err)
	}

	if err := stop(); err != nil {
		t.Fatalf("Run returned %v", err)
	}
	if _, err := http.Get(base + "/livez"); err == nil {
		t.Error("server still accepting connections after shutdown")
	}
	// The lock is released: the database can be opened by a new coordinator.
	lock, err := sqlitedb.AcquireInstanceLock(context.Background(), cfg.DataDir)
	if err != nil {
		t.Fatalf("instance lock not released on shutdown: %v", err)
	}
	lock.Release()
}

func TestInstanceIDIsStableAcrossRestarts(t *testing.T) {
	cfg := testConfig(t)
	ctx := context.Background()
	first, err := openCoordinatorDB(ctx, cfg, discard)
	if err != nil {
		t.Fatal(err)
	}
	a, err := ensureInstance(ctx, first.db)
	if err != nil {
		t.Fatal(err)
	}
	first.Close()
	second, err := openCoordinatorDB(ctx, cfg, discard)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	b, err := ensureInstance(ctx, second.db)
	if err != nil || a != b {
		t.Fatalf("instance changed across restarts: %v → %v (%v)", a, b, err)
	}
}

func TestSecondCoordinatorIsRefused(t *testing.T) {
	cfg := testConfig(t)
	_, stop := startRun(t, cfg)
	defer stop()

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	err = Run(context.Background(), cfg, discard, Options{Listener: ln})
	if !errors.Is(err, sqlitedb.ErrInstanceLocked) {
		t.Fatalf("second Run: err = %v, want ErrInstanceLocked", err)
	}
}

func TestWorkerOnlyProcessDoesNotTouchTheDatabase(t *testing.T) {
	cfg := testConfig(t)
	cfg.Roles = []config.Role{config.RoleWorker}
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(200*time.Millisecond, cancel)
	if err := Run(ctx, cfg, discard, Options{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(cfg.DatabasePath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("worker-only process created the database (stat err = %v)", err)
	}
}

func withMigrations(t *testing.T, fsys fstest.MapFS) {
	t.Helper()
	old := migrationsFS
	migrationsFS = fsys
	t.Cleanup(func() { migrationsFS = old })
}

var (
	migA = &fstest.MapFile{Data: []byte("-- +goose Up\nCREATE TABLE a (x INTEGER) STRICT;\n-- +goose Down\nDROP TABLE a;\n")}
	migB = &fstest.MapFile{Data: []byte("-- +goose Up\nCREATE TABLE b (x INTEGER) STRICT;\n-- +goose Down\nDROP TABLE b;\n")}
)

func TestExistingDatabaseIsNotMigratedWithoutConsent(t *testing.T) {
	cfg := testConfig(t)
	ctx := context.Background()

	withMigrations(t, fstest.MapFS{"00001_a.sql": migA})
	rep, err := MigrateUp(ctx, cfg, discard)
	if err != nil || rep.To != 1 || rep.Backup != "" {
		t.Fatalf("initial migrate: %+v, %v", rep, err)
	}

	// A new build ships migration 2.
	withMigrations(t, fstest.MapFS{"00001_a.sql": migA, "00002_b.sql": migB})
	_, err = openCoordinatorDB(ctx, cfg, discard)
	if !errors.Is(err, ErrSchemaOutdated) || !strings.Contains(err.Error(), "protoflix migrate up") {
		t.Fatalf("outdated schema: err = %v", err)
	}

	rep, err = MigrateUp(ctx, cfg, discard)
	if err != nil {
		t.Fatal(err)
	}
	if rep.From != 1 || rep.To != 2 {
		t.Fatalf("report = %+v", rep)
	}
	if rep.Backup == "" || filepath.Dir(rep.Backup) != cfg.BackupDir() {
		t.Fatalf("no pre-migration backup in %s: %+v", cfg.BackupDir(), rep)
	}
	if err := sqlitedb.Verify(ctx, rep.Backup); err != nil {
		t.Fatalf("pre-migration backup unusable: %v", err)
	}
}

// A migration that fails here, started again every few seconds: one copy, the first.
func TestAFailingMigrationKeepsOneCopy(t *testing.T) {
	cfg := testConfig(t)
	ctx := context.Background()
	withMigrations(t, fstest.MapFS{"00001_a.sql": migA})
	if _, err := MigrateUp(ctx, cfg, discard); err != nil {
		t.Fatal(err)
	}
	bad := &fstest.MapFile{Data: []byte("-- +goose Up\nINSERT INTO nowhere VALUES (1);\n-- +goose Down\nSELECT 1;\n")}
	withMigrations(t, fstest.MapFS{"00001_a.sql": migA, "00002_bad.sql": bad})
	var first string
	for i := range 3 {
		rep, err := MigrateUp(ctx, cfg, discard)
		if err == nil || rep.Backup == "" {
			t.Fatalf("%+v %v", rep, err)
		}
		if first == "" {
			first = rep.Backup
		}
		left, _ := filepath.Glob(filepath.Join(cfg.BackupDir(), "pre-migrate-v*.db"))
		if len(left) != 1 || rep.Backup != first {
			t.Fatalf("start %d: %v, reported %s", i, left, rep.Backup)
		}
		time.Sleep(1100 * time.Millisecond) // their names carry the second
	}
	if err := sqlitedb.Verify(ctx, first); err != nil {
		t.Fatal(err)
	}
}

func TestNewerDatabaseIsRefused(t *testing.T) {
	cfg := testConfig(t)
	ctx := context.Background()
	withMigrations(t, fstest.MapFS{"00001_a.sql": migA, "00002_b.sql": migB})
	if _, err := MigrateUp(ctx, cfg, discard); err != nil {
		t.Fatal(err)
	}
	// An older build only knows migration 1.
	withMigrations(t, fstest.MapFS{"00001_a.sql": migA})
	_, err := openCoordinatorDB(ctx, cfg, discard)
	if err == nil || !strings.Contains(err.Error(), "newer than this build") {
		t.Fatalf("err = %v", err)
	}
}

func TestMigrateRefusedWhileServerRuns(t *testing.T) {
	cfg := testConfig(t)
	_, stop := startRun(t, cfg)
	defer stop()
	if _, err := MigrateUp(context.Background(), cfg, discard); !errors.Is(err, sqlitedb.ErrInstanceLocked) {
		t.Fatalf("err = %v, want ErrInstanceLocked", err)
	}
}

func TestAdminEndpointExposesMetrics(t *testing.T) {
	cfg := testConfig(t)
	admin, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, cfg, discard, Options{Listener: ln, AdminListener: admin}) }()
	defer func() { cancel(); <-done }()

	api := "http://" + ln.Addr().String()
	var body string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if resp, err := http.Get(api + "/api/v1/server/info"); err == nil {
			resp.Body.Close()
		} else {
			continue
		}
		resp, err := http.Get("http://" + admin.Addr().String() + "/metrics")
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		body = string(b)
		if strings.Contains(body, "http_server_request_duration_seconds") {
			break
		}
	}
	for _, want := range []string{
		`http_server_request_duration_seconds_count{http_request_method="GET",http_response_status_code="200",http_route="/api/v1/server/info"`,
		"protoflix_db_write_transactions_total",
		"protoflix_db_write_wait_seconds",
		"protoflix_build_info",
		"go_goroutines",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("/metrics lacks %s", want)
		}
	}
	resp, err := http.Get("http://" + admin.Addr().String() + "/debug/pprof/")
	if err != nil || resp.StatusCode != http.StatusOK {
		t.Errorf("pprof index: %v %v", resp, err)
	}
	if resp != nil {
		resp.Body.Close()
	}
	// The public listener never exposes operator endpoints.
	resp, err = http.Get(api + "/metrics")
	if err != nil || resp.StatusCode != http.StatusNotFound {
		t.Errorf("/metrics on the public listener: %v %v", resp, err)
	}
	if resp != nil {
		resp.Body.Close()
	}
}
