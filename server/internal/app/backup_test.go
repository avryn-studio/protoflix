package app

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/backup"
	"protoflix/server/internal/sqlitedb"
)

type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

func put(t *testing.T, dir, rel, content string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func tree(t *testing.T, dir string) string {
	t.Helper()
	var out strings.Builder
	_ = filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && d.Name() != sqlitedb.LockFile {
			b, _ := os.ReadFile(p)
			rel, _ := filepath.Rel(dir, p)
			out.WriteString(rel + ":" + string(b) + "\n")
		}
		return nil
	})
	return out.String()
}

// A whole server is backed up by its API, then restored on another machine,
// where it starts with its accounts, its keys and its modules' data.
func TestBackupThenRestoreOnANewMachine(t *testing.T) {
	logs := &lockedBuffer{}
	was := discard
	discard = slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	t.Cleanup(func() { discard = was })

	cfg := testConfig(t)
	cfg.SetupToken = "setup-alice"
	put(t, cfg.DataDir, "modules/org.example/data/notes.json", "module data")
	put(t, cfg.DataDir, "modules/org.example/data/torrents/film.part", "never in a backup")
	put(t, cfg.DataDir, "modules/org.example/data.previous/notes.json", "never in a backup")
	put(t, cfg.CacheDir, "covers/1.jpg", "never in a backup")
	base, stop := startRun(t, cfg)
	stopped := false
	t.Cleanup(func() {
		if !stopped {
			_ = stop()
		}
	})
	const password = "correct horse battery alice"
	s := &e2eServer{t: t, base: base, dir: cfg.DataDir}
	var g struct {
		Token string `json:"token"`
	}
	_ = json.Unmarshal(s.do("POST", "/api/v1/setup", map[string]any{"email": "alice@example.test", "password": password,
		"display_name": "alice", "setup_token": cfg.SetupToken, "session_mode": "token",
		"device": map[string]string{"name": "test", "client": "protoflix-web"}}, 201), &g)
	s.token = g.Token

	var secret [20]byte
	copy(secret[:], "a key made for tests")
	key := backup.FormatRecoveryKey(secret)
	dest := t.TempDir()
	folder := map[string]any{"kind": "folder", "path": dest, "keep": 3, "password": password}
	s.do("POST", "/api/v1/admin/backup/run", nil, 409)
	s.do("PUT", "/api/v1/admin/backup/key", map[string]any{"recovery_key": key, "password": "wrong password"}, 401)
	s.do("PUT", "/api/v1/admin/backup/key", map[string]any{"recovery_key": key[:20], "password": password}, 400)
	answers := string(s.do("PUT", "/api/v1/admin/backup/key", map[string]any{"recovery_key": key, "password": password}, 200))
	answers += string(s.do("POST", "/api/v1/admin/backup/key/check", map[string]any{"recovery_key": key}, 200))
	answers += string(s.do("POST", "/api/v1/admin/backup/destinations", folder, 200))
	answers += string(s.do("POST", "/api/v1/admin/backup/run", nil, 202))
	var v backup.View
	waitFor(t, "the backup", 30*time.Second, func() bool {
		s.get("/api/v1/admin/backup", &v)
		return v.Destinations[0].LastSuccess != nil || v.Destinations[0].Failures > 0
	})
	if d := v.Destinations[0]; d.LastSuccess == nil || d.Copies != 1 || d.Skipped != 0 {
		t.Fatalf("%+v\n%s", d, logs)
	}
	answers += string(s.do("GET", "/api/v1/admin/backup", nil, 200)) + string(s.do("GET", "/api/v1/jobs", nil, 200))
	stopped = true
	if err := stop(); err != nil {
		t.Fatal(err)
	}
	for _, hidden := range []string{key, key[5:14], password} {
		if strings.Contains(answers, hidden) || strings.Contains(logs.String(), hidden) {
			t.Fatal("a secret shows in the API or the log")
		}
	}

	files, _ := filepath.Glob(filepath.Join(dest, "protoflix-*"+backup.Extension))
	if len(files) != 1 {
		t.Fatalf("%v", files)
	}
	sealed, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(sealed, []byte("SQLite format 3")) || bytes.Contains(sealed, []byte("module data")) {
		t.Fatal("clear text in the backup")
	}

	// A new machine that already ran once: refusals leave it as it is.
	fresh := testConfig(t)
	put(t, fresh.DataDir, "protoflix.db", "another database")
	put(t, fresh.DataDir, "protoflix.db-wal", "its journal")
	put(t, fresh.DataDir, "protoflix.key", "another key")
	before := tree(t, fresh.DataDir)
	secret[0]++
	altered := bytes.Clone(sealed)
	altered[len(altered)/2] ^= 1
	for name, c := range map[string]struct {
		file []byte
		key  string
		want error
	}{
		"another key": {sealed, backup.FormatRecoveryKey(secret), backup.ErrWrongKey},
		"a mistyped":  {sealed, key[:len(key)-1] + "?", backup.ErrBadRecoveryKey},
		"altered":     {altered, key, backup.ErrDamaged},
		"cut":         {sealed[:len(sealed)-1000], key, backup.ErrDamaged},
	} {
		if _, err := RestoreBackup(t.Context(), fresh, bytes.NewReader(c.file), c.key); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
		if tree(t, fresh.DataDir) != before {
			t.Fatalf("%s: the data folder changed", name)
		}
	}

	rep, err := RestoreBackup(t.Context(), fresh, bytes.NewReader(sealed), key)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(rep.Before, "protoflix.db")); string(b) != "another database" {
		t.Fatal("what was there is not kept")
	}
	if err := sqlitedb.Verify(t.Context(), fresh.DatabasePath()); err != nil { // PRAGMA integrity_check
		t.Fatal(err)
	}
	for _, same := range []string{"protoflix.key", "push-install.key", "modules/org.example/data/notes.json"} {
		a, err := os.ReadFile(filepath.Join(cfg.DataDir, same))
		b, berr := os.ReadFile(filepath.Join(fresh.DataDir, same))
		if err != nil || berr != nil || !bytes.Equal(a, b) {
			t.Errorf("%s: %v %v", same, err, berr)
		}
	}
	for _, out := range []string{"cache", "backups", "modules/org.example/data/torrents", "modules/org.example/data.previous", SetupCodeFile, "protoflix.db-wal"} {
		if _, err := os.Stat(filepath.Join(fresh.DataDir, out)); err == nil {
			t.Errorf("%s came back", out)
		}
	}

	// It starts, and Alice's session is still hers.
	base, stop = startRun(t, fresh)
	defer func() { _ = stop() }()
	s.base = base
	s.get("/api/v1/admin/backup", &v)
	if v.Key == nil || len(v.Destinations) != 1 {
		t.Fatalf("%+v", v)
	}
}
