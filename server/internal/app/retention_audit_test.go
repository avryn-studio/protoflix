package app

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

// The daily purge forgets dead sessions after a month, devices gone for more than a year and
// the audit log after a year, and keeps everything younger or still in use (audit V1, 1.3, 13.1).
func TestHistoryIsForgottenInTime(t *testing.T) {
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
	defer db.Close()
	now := time.Date(2026, 12, 1, 12, 0, 0, 0, time.UTC)
	ms := func(d time.Duration) int64 { return now.Add(-d).UnixMilli() }
	day := 24 * time.Hour
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Writer().ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	acc := id.New().Bytes()
	exec(`INSERT INTO accounts (id, email, email_normalized, password_hash, role, display_name, color, created_at, updated_at, password_changed_at)
		VALUES (?, 'a@b.c', 'a@b.c', '$argon2id$x', 'adult', 'A', '#000000', 0, 0, 0)`, acc)
	device := func(seen time.Duration) []byte {
		d := id.New().Bytes()
		exec(`INSERT INTO devices (id, secret_hash, name, client, created_at, last_seen_at, last_network) VALUES (?, randomblob(32), 'TV', 'tv', 0, ?, 'local')`, d, ms(seen))
		return d
	}
	session := func(dev []byte, state string, used, expiresIn time.Duration) []byte {
		s := id.New().Bytes()
		exp := now.Add(expiresIn).UnixMilli()
		exec(`INSERT INTO account_sessions (id, token_hash, account_id, device_id, state, created_at, last_used_at, idle_expires_at, absolute_expires_at)
			VALUES (?, randomblob(32), ?, ?, ?, 0, ?, ?, ?)`, s, acc, dev, state, ms(used), exp, exp)
		return s
	}
	old, recent, live := device(500*day), device(500*day), device(2*day)
	deadOld := session(old, "revoked", 60*day, -50*day)
	deadRecent := session(recent, "revoked", 10*day, -5*day)
	alive := session(live, "active", time.Hour, 30*day)
	exec(`INSERT INTO audit_events (id, at, action) VALUES (?, ?, 'old')`, id.New().Bytes(), ms(400*day))
	exec(`INSERT INTO audit_events (id, at, action) VALUES (?, ?, 'young')`, id.New().Bytes(), ms(10*day))

	gone, err := purgeHistory(ctx, db, now)
	if err != nil {
		t.Fatal(err)
	}
	if gone["dead_sessions"] != 1 || gone["idle_devices"] != 1 || gone["audit_events"] != 1 {
		t.Fatalf("purged %v", gone)
	}
	has := func(table string, key []byte) bool {
		var n int
		_ = db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM `+table+` WHERE id = ?`, key).Scan(&n)
		return n == 1
	}
	switch {
	case has("account_sessions", deadOld):
		t.Error("a session dead for 50 days stayed")
	case !has("account_sessions", deadRecent), !has("account_sessions", alive):
		t.Error("a recent or live session went")
	case has("devices", old):
		t.Error("a device unseen for 500 days, with no live session, stayed")
	case !has("devices", recent):
		t.Error("a device with a session revoked 10 days ago went: its session still names it")
	case !has("devices", live):
		t.Error("a device in use went")
	}
	var actions []string
	rows, _ := db.Reader().QueryContext(ctx, `SELECT action FROM audit_events`)
	for rows.Next() {
		var a string
		_ = rows.Scan(&a)
		actions = append(actions, a)
	}
	rows.Close()
	if len(actions) != 1 || actions[0] != "young" {
		t.Fatalf("audit left: %v", actions)
	}
}
