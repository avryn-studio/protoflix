package sqlstore_test

import (
	"bytes"
	"context"
	"path/filepath"
	"testing"
	"time"

	"protoflix/server/internal/downloads"
	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/notify"
	"protoflix/server/internal/notify/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

func newService(t *testing.T, o notify.Options) (*notify.Service, *sqlitedb.DB) {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "n.db")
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
	o.Store = sqlstore.New(db)
	return notify.New(o), db
}

func account(t *testing.T, db *sqlitedb.DB) id.ID {
	a := id.New()
	if _, err := db.Writer().Exec(`INSERT INTO accounts (id, email, email_normalized, display_name, role, color, locale, password_hash, created_at, updated_at, password_changed_at)
		VALUES (?, ?, ?, 'x', 'adult', '#112233', 'fr', '$argon2id$x', 0, 0, 0)`, a.Bytes(), a.String()+"@x.test", a.String()+"@x.test"); err != nil {
		t.Fatal(err)
	}
	return a
}

// The administrators hear of the server, an account of its own downloads, and
// nobody twice of the same thing.
func TestWhoHearsOfWhat(t *testing.T) {
	ctx := context.Background()
	alerts := []notify.Alert{{ID: "gev_1", Kind: "disk_absent", Severity: "critical"}, {ID: "gev_2", Kind: "recovered", Severity: "info"}}
	state, version := "available", "1.2.0"
	bus := events.NewBus(64)
	svc, db := newService(t, notify.Options{
		Bus:      bus,
		Guardian: func(context.Context) ([]notify.Alert, error) { return alerts, nil },
		Update:   func() (string, string) { return state, version },
	})
	alice := account(t, db)
	bob := account(t, db)

	run, stop := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { svc.Run(run); close(done) }()
	defer func() { stop(); <-done }()
	waitFor(t, func() bool {
		return len(list(t, svc, identity.Principal{AccountID: bob, Role: identity.RoleAdmin}, "")) == 2
	})

	bus.Publish("jobs", "updated", jobs.View{ID: "job_1", Type: "library.scan", Label: "Analyse de Films", State: jobs.StateDeadLetter, Attempts: 3}, events.Audience{Admins: true})
	bus.Publish("jobs", "updated", jobs.View{ID: "job_2", Type: "downloads.fetch", Label: "x", State: jobs.StateDeadLetter}, events.Audience{Admins: true})
	bus.Publish("downloads", "updated", downloads.View{ID: "dwn_1", Name: "film.mkv", State: downloads.Completed}, events.Audience{Admins: true, Account: &alice})
	bus.Publish("downloads", "updated", downloads.View{ID: "dwn_1", Name: "film.mkv", State: downloads.Completed}, events.Audience{Admins: true, Account: &alice})
	bus.Publish("guardian", "updated", map[string]string{}, events.Audience{Admins: true})

	admin := identity.Principal{AccountID: bob, Role: identity.RoleAdmin}
	waitFor(t, func() bool { return len(list(t, svc, admin, "")) == 3 })
	kinds := map[string]int{}
	for _, v := range list(t, svc, admin, "") {
		kinds[v.Kind]++
	}
	if kinds[notify.GuardianAlert] != 1 || kinds[notify.UpdateAvailable] != 1 || kinds[notify.JobFailed] != 1 {
		t.Fatalf("an administrator hears of: %v", kinds)
	}
	mine := list(t, svc, identity.Principal{AccountID: alice, Role: identity.RoleAdult}, "")
	if len(mine) != 1 || mine[0].Kind != notify.DownloadDone || mine[0].Params["name"] != "film.mkv" {
		t.Fatalf("the owner of a download hears of: %+v", mine)
	}
	// A quick-code administrator does not hear the administration's until the password.
	if got := list(t, svc, identity.Principal{AccountID: bob, Role: identity.RoleAdmin, QuickUnlocked: true}, ""); len(got) != 0 {
		t.Fatalf("quick-code administrator heard: %+v", got)
	}
	// After the newest, nothing new.
	newest := list(t, svc, admin, "")[0].ID
	if got := list(t, svc, admin, newest); len(got) != 0 {
		t.Fatalf("after the newest: %+v", got)
	}
}

func TestACursorIsANotification(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	svc, _ := newService(t, notify.Options{Now: func() time.Time { return now }})
	if err := svc.Add(ctx, notify.Notification{Kind: notify.JobFailed, Key: "old"}); err != nil {
		t.Fatal(err)
	}
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}
	if len(list(t, svc, admin, "")) != 1 {
		t.Fatal("not kept")
	}
	if _, err := svc.List(ctx, admin, "not-an-id", 10); err != notify.ErrBadCursor {
		t.Fatalf("bad cursor: %v", err)
	}
}

func list(t *testing.T, svc *notify.Service, p identity.Principal, after string) []notify.View {
	t.Helper()
	l, err := svc.List(context.Background(), p, after, 50)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func waitFor(t *testing.T, ok func() bool) {
	t.Helper()
	for i := 0; i < 200; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("never happened")
}

func TestOldOnesAreForgotten(t *testing.T) {
	ctx := context.Background()
	month := time.Now().Add(-notify.Keep - time.Hour)
	svc, db := newService(t, notify.Options{Now: func() time.Time { return month }})
	if err := svc.Add(ctx, notify.Notification{Kind: notify.JobFailed, Key: "old"}); err != nil {
		t.Fatal(err)
	}
	if n, err := sqlstore.New(db).Purge(ctx, time.Now().Add(-notify.Keep)); err != nil || n != 1 {
		t.Fatalf("purged %d, %v", n, err)
	}
}

func device(t *testing.T, db *sqlitedb.DB) id.ID {
	d := id.New()
	secret := append(d.Bytes(), d.Bytes()...) // 32 bytes, unique per device
	if _, err := db.Writer().Exec(`INSERT INTO devices (id, secret_hash, name, client, created_at, last_seen_at, last_network) VALUES (?, ?, 'phone', 'android-mobile', 0, 0, 'local')`,
		d.Bytes(), secret); err != nil {
		t.Fatal(err)
	}
	return d
}

// session signs acc in on dev, as the phone did before registering.
func session(t *testing.T, db *sqlitedb.DB, acc, dev id.ID) {
	s := id.New()
	if _, err := db.Writer().Exec(`INSERT INTO account_sessions (id, token_hash, account_id, device_id, state, created_at, last_used_at, idle_expires_at, absolute_expires_at)
		VALUES (?, ?, ?, ?, 'active', 0, 0, ?, ?)`, s.Bytes(), append(s.Bytes(), s.Bytes()...), acc.Bytes(), dev.Bytes(), int64(1)<<50, int64(1)<<50); err != nil {
		t.Fatal(err)
	}
}

// A phone registers its handle and key; the key is sealed at rest; an alert
// goes to the active administrators' phones, a download to its owner's.
func TestPhonesRegisterForPush(t *testing.T) {
	ctx := context.Background()
	_, db := newService(t, notify.Options{})
	key, err := secretbox.LoadOrCreateKey(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	box, err := secretbox.New(key)
	if err != nil {
		t.Fatal(err)
	}
	targets := sqlstore.NewTargets(db, box)
	svc := notify.New(notify.Options{Store: sqlstore.New(db), Targets: targets})
	admin, viewer := account(t, db), account(t, db)
	if _, err := db.Writer().Exec(`UPDATE accounts SET role = 'admin' WHERE id = ?`, admin.Bytes()); err != nil {
		t.Fatal(err)
	}
	adminPhone, viewerPhone := device(t, db), device(t, db)
	phoneKey := make([]byte, 32)
	phoneKey[0] = 7
	for _, r := range []struct {
		acc, dev id.ID
		handle   string
	}{{admin, adminPhone, "handle-admin-01"}, {viewer, viewerPhone, "handle-viewer-01"}} {
		session(t, db, r.acc, r.dev)
		if err := svc.Register(ctx, identity.Principal{AccountID: r.acc, DeviceID: r.dev}, r.handle, phoneKey); err != nil {
			t.Fatal(err)
		}
	}
	if err := svc.Register(ctx, identity.Principal{AccountID: viewer}, "handle-x-0001", phoneKey); err != notify.ErrNoDevice {
		t.Fatalf("without a device: %v", err)
	}
	if err := svc.Register(ctx, identity.Principal{AccountID: viewer, DeviceID: viewerPhone}, "handle-x-0001", phoneKey[:16]); err != notify.ErrBadPush {
		t.Fatalf("a short key: %v", err)
	}
	var sealed []byte
	db.Reader().QueryRow(`SELECT key_sealed FROM push_targets WHERE device_id = ?`, adminPhone.Bytes()).Scan(&sealed)
	if bytes.Contains(sealed, phoneKey) {
		t.Fatal("the phone's key is stored in clear")
	}
	admins, err := targets.For(ctx, nil)
	if err != nil || len(admins) != 1 || admins[0].Handle != "handle-admin-01" || !bytes.Equal(admins[0].Key, phoneKey) {
		t.Fatalf("administrators' phones: %+v, %v", admins, err)
	}
	mine, _ := targets.For(ctx, &viewer)
	if len(mine) != 1 || mine[0].Device != viewerPhone {
		t.Fatalf("the viewer's phones: %+v", mine)
	}
	// A phone signed out from elsewhere (lost, stolen) hears nothing more (audit V1, 1.13).
	db.Writer().Exec(`UPDATE account_sessions SET state = 'revoked' WHERE account_id = ?`, viewer.Bytes())
	if mine, _ := targets.For(ctx, &viewer); len(mine) != 0 {
		t.Fatalf("a revoked phone: %+v", mine)
	}
	db.Writer().Exec(`UPDATE account_sessions SET state = 'locked' WHERE account_id = ?`, viewer.Bytes())
	// A disabled administrator hears nothing; a removed device neither.
	db.Writer().Exec(`UPDATE accounts SET state = 'disabled' WHERE id = ?`, admin.Bytes())
	if admins, _ := targets.For(ctx, nil); len(admins) != 0 {
		t.Fatalf("a disabled administrator: %+v", admins)
	}
	if err := svc.Unregister(ctx, identity.Principal{AccountID: viewer, DeviceID: viewerPhone}); err != nil {
		t.Fatal(err)
	}
	if mine, _ := targets.For(ctx, &viewer); len(mine) != 0 {
		t.Fatalf("after unregistering: %+v", mine)
	}
}

// The accounts whose titles stay in the house (outside.Options.Protected).
func TestProtectedAccounts(t *testing.T) {
	ctx := context.Background()
	_, db := newService(t, notify.Options{})
	st := sqlstore.New(db)
	exec := func(q string, args ...any) {
		t.Helper()
		if _, err := db.Writer().ExecContext(ctx, q, args...); err != nil {
			t.Fatal(err)
		}
	}
	policy := `INSERT INTO account_policies (account_id, age_limit, updated_at) VALUES (?, ?, 0)`
	adult, child, limited, coded, off, bare := account(t, db), account(t, db), account(t, db), account(t, db), account(t, db), account(t, db)
	for _, a := range []id.ID{adult, child, coded, off} {
		exec(policy, a.Bytes(), "none")
	}
	exec(policy, limited.Bytes(), "12")
	exec(`UPDATE accounts SET role = 'child' WHERE id = ?`, child.Bytes())
	exec(`UPDATE accounts SET state = 'disabled' WHERE id = ?`, off.Bytes())
	dev := id.New()
	exec(`INSERT INTO devices (id, secret_hash, name, client, created_at, last_seen_at, last_network) VALUES (?, randomblob(32), 'TV', 'tv', 0, 0, 'local')`, dev.Bytes())
	exec(`INSERT INTO device_unlocks (account_id, device_id, quick_code_hash, failed_attempts, updated_at) VALUES (?, ?, '$argon2id$x', 0, 0)`, coded.Bytes(), dev.Bytes())
	for who, c := range map[string]struct {
		account id.ID
		want    bool
	}{"adult": {adult, false}, "child": {child, true}, "age limit": {limited, true}, "quick code": {coded, true}, "disabled": {off, true}, "no policy": {bare, true}, "unknown": {id.New(), true}} {
		if got, err := st.Protected(ctx, c.account); err != nil || got != c.want {
			t.Errorf("%s: %v, %v", who, got, err)
		}
	}
}
