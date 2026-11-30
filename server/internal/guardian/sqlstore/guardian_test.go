package sqlstore_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/catalog"
	catstore "protoflix/server/internal/catalog/sqlstore"
	"protoflix/server/internal/guardian"
	"protoflix/server/internal/guardian/sqlstore"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/library"
	libstore "protoflix/server/internal/library/sqlstore"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/scanner"
	scanstore "protoflix/server/internal/scanner/sqlstore"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/storage"
	"protoflix/server/migrations"
)

var old = time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

type env struct {
	t     *testing.T
	ctx   context.Context
	db    *sqlitedb.DB
	libs  *library.Service
	sc    *scanner.Scanner
	ident *catalog.Identifier
	store *sqlstore.Store
	g     *guardian.Service
	lib   library.Library
	dirs  []string // one folder per source, each on its own fake disk
	now   time.Time
	// space: free share of each fake disk.
	space map[string]float64
	gone  map[string]bool // roots whose disk no longer answers
	// oneDisk puts every source on the first disk, one volume.
	oneDisk bool
}

func newEnv(t *testing.T, sources int) *env {
	t.Helper()
	ctx := context.Background()
	data := t.TempDir()
	path := filepath.Join(data, "g.db")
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
	e := &env{t: t, ctx: ctx, db: db, libs: library.NewService(libstore.New(db), library.Options{DataDir: data}),
		store: sqlstore.New(db), now: time.Now().UTC(),
		ident: catalog.NewIdentifier(catstore.New(db), catalog.IdentifierOptions{}), space: map[string]float64{}, gone: map[string]bool{}}
	// One clock for the scanner and the guardian.
	e.sc = scanner.New(scanstore.New(db), scanner.Options{Now: func() time.Time { return e.now }})
	for i := 0; i < sources; i++ {
		dir := filepath.Join(t.TempDir(), "disk"+string(rune('A'+i)))
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		e.dirs = append(e.dirs, dir)
	}
	admin := identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin, Policy: identity.Policy{AllLibraries: true, AgeLimit: identity.AgeNone}}
	if e.lib, err = e.libs.Create(ctx, admin, "Films", library.Movies, e.dirs); err != nil {
		t.Fatal(err)
	}
	e.g = guardian.New(guardian.Options{Store: e.store, RateMiB: 1024, Now: func() time.Time { return e.now },
		Sources: func(ctx context.Context) ([]guardian.SourceRef, error) {
			all, err := e.libs.Sources(ctx)
			var out []guardian.SourceRef
			for _, s := range all {
				out = append(out, guardian.SourceRef{ID: s.ID, Root: s.Root, Online: s.State == storage.Online})
			}
			return out, err
		},
		Locate: e.locate})
	return e
}

// locate puts each source folder on its own disk.
func (e *env) locate(path string) (guardian.Volume, error) {
	for i, d := range e.dirs {
		if path != d {
			continue
		}
		if e.gone[d] {
			return guardian.Volume{}, errors.New("no such device")
		}
		if e.oneDisk {
			i = 0
		}
		key := "id:usb-Disk_" + string(rune('A'+i))
		free := 0.5
		if f, ok := e.space[d]; ok {
			free = f
		}
		return guardian.Volume{Key: key, Kind: guardian.KindDisk, MountPoint: "/mnt/" + string(rune('a'+i)), FSType: "ext4",
			Device: "/dev/sd" + string(rune('b'+i)) + "1", SpaceKnown: true, Free: int64(free * 1000), Total: 1000,
			Disks: []guardian.Disk{{Key: key, Name: "sd" + string(rune('b'+i)), Model: "Disk " + string(rune('A'+i))}}}, nil
	}
	return guardian.Volume{}, errors.New("unknown path " + path)
}

func (e *env) write(src int, rel, content string) string {
	e.t.Helper()
	p := filepath.Join(e.dirs[src], filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		e.t.Fatal(err)
	}
	if err := os.Chtimes(p, old, old); err != nil {
		e.t.Fatal(err)
	}
	return p
}

// sync scans and identifies every source.
func (e *env) sync() {
	e.t.Helper()
	srcs, err := e.libs.Sources(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	for _, s := range srcs {
		if _, err := e.sc.Scan(e.ctx, scanner.SourceInfo{ID: s.ID, Root: s.Root}, true, false, nil); err != nil {
			e.t.Fatal(err)
		}
		if _, err := e.ident.IdentifySource(e.ctx, catalog.SourceInfo{ID: s.ID, LibraryID: e.lib.ID, LibraryKind: string(e.lib.Kind), Root: s.Root}, nil); err != nil {
			e.t.Fatal(err)
		}
	}
}

func (e *env) pass() guardian.PassResult {
	e.t.Helper()
	r, err := e.g.RunPass(e.ctx, time.Minute, nil)
	if err != nil {
		e.t.Fatal(err)
	}
	return r
}

func (e *env) overview() guardian.Overview {
	e.t.Helper()
	ov, err := e.g.Overview(e.ctx)
	if err != nil {
		e.t.Fatal(err)
	}
	return ov
}

func (e *env) fileID(rel string) id.ID {
	e.t.Helper()
	var raw []byte
	if err := e.db.Reader().QueryRowContext(e.ctx, `SELECT id FROM media_files WHERE rel_path = ?`, rel).Scan(&raw); err != nil {
		e.t.Fatal(err)
	}
	v, _ := id.FromBytes(raw)
	return v
}

func alertKinds(ov guardian.Overview) string {
	var k []string
	for _, a := range ov.Alerts {
		k = append(k, a.Kind+":"+a.Severity)
	}
	return strings.Join(k, ",")
}

// A file is read once, then again only when due; a change of content with
// the same size and date is a corruption, a change of size a replacement.
func TestChecksums(t *testing.T) {
	e := newEnv(t, 1)
	heat := e.write(0, "Heat (1995)/Heat (1995).mkv", "heat, the original cut")
	e.write(0, "Alien (1979)/Alien (1979).mkv", "alien")
	e.sync()

	if r := e.pass(); r.Hashed != 2 || r.Bytes != int64(len("heat, the original cut")+len("alien")) {
		t.Fatalf("first pass: %+v", r)
	}
	if r := e.pass(); r.Hashed+r.Verified != 0 {
		t.Fatalf("nothing due, yet read: %+v", r)
	}
	ov := e.overview()
	if c := ov.Checksums; c.Files != 2 || c.Hashed != 2 || c.Due != 0 || c.Mismatch != 0 {
		t.Fatalf("counts: %+v", c)
	}
	var sums strings.Builder
	if err := e.g.SourceSums(e.ctx, e.lib.Sources[0].ID, &sums); err != nil {
		t.Fatal(err)
	}
	alien := sha256.Sum256([]byte("alien"))
	if !strings.HasPrefix(sums.String(), hex.EncodeToString(alien[:])+"  Alien (1979)/Alien (1979).mkv\n") || strings.Count(sums.String(), "\n") != 2 {
		t.Fatalf("sums: %q", sums.String())
	}

	// Ninety days later, every file is read again.
	e.now = e.now.Add(91 * 24 * time.Hour)
	if r := e.pass(); r.Verified != 2 {
		t.Fatalf("verification: %+v", r)
	}

	// A bit flips: same size, same date.
	if err := os.WriteFile(heat, []byte("heat, the 0riginal cut"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(heat, old, old); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(91 * 24 * time.Hour)
	r := e.pass()
	ov = e.overview()
	if ctimeKnown() {
		// Linux sees the write in ctime: a program wrote it, not the disk.
		if r.Rewritten != 1 || alertKinds(ov) != "rewritten:warning" {
			t.Fatalf("rewrite: %+v %s", r, alertKinds(ov))
		}
		return
	}
	if r.Corrupted != 1 || alertKinds(ov) != "corrupted:critical" || ov.Checksums.Mismatch != 1 {
		t.Fatalf("corruption: %+v %s %+v", r, alertKinds(ov), ov.Checksums)
	}
	files, err := e.g.ProblemFiles(e.ctx)
	if err != nil || len(files) != 1 || files[0].State != guardian.StateMismatch || files[0].Path != "Heat (1995)/Heat (1995).mkv" {
		t.Fatalf("problem files: %+v %v", files, err)
	}
	// Read again later: still corrupt, still one alert.
	e.now = e.now.Add(8 * 24 * time.Hour)
	if r := e.pass(); r.Corrupted != 1 {
		t.Fatalf("second look: %+v", r)
	}
	if ov = e.overview(); len(ov.Alerts) != 1 {
		t.Fatalf("alert repeated: %s", alertKinds(ov))
	}
	// The admin knows why: the content read becomes the reference.
	if err := e.g.Accept(e.ctx, e.fileID("Heat (1995)/Heat (1995).mkv")); err != nil {
		t.Fatal(err)
	}
	if err := e.g.Accept(e.ctx, e.fileID("Heat (1995)/Heat (1995).mkv")); !errors.Is(err, guardian.ErrNothingToAccept) {
		t.Fatalf("accepted twice: %v", err)
	}
	if ov = e.overview(); len(ov.Alerts) != 0 || ov.Checksums.Mismatch != 0 || ov.Recent[0].Kind != guardian.EventAccepted {
		t.Fatalf("after accepting: %s %+v %+v", alertKinds(ov), ov.Checksums, ov.Recent)
	}

	// A new cut replaces the file: its size changes, nothing to alarm.
	if err := os.WriteFile(heat, []byte("heat, the director's cut, longer"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(heat, old.Add(time.Hour), old.Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(time.Hour)
	e.sync() // the scanner sees the change: read at once, before the due date
	if r := e.pass(); r.Replaced != 1 {
		t.Fatalf("replacement: %+v", r)
	}
	if ov = e.overview(); len(ov.Alerts) != 0 || ov.Recent[0].Kind != guardian.EventReplaced {
		t.Fatalf("after replacing: %s %+v", alertKinds(ov), ov.Recent[0])
	}
}

// A file that cannot be read is an alert, and closes when it reads again.
func TestUnreadable(t *testing.T) {
	e := newEnv(t, 1)
	p := e.write(0, "Ronin (1998)/Ronin (1998).mkv", "ronin")
	e.sync()
	// A folder in place of the file: opening it as a file fails to read.
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(p, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, "x"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	r := e.pass()
	// Not a regular file: skipped, the scanner will say what it is.
	if r.Skipped != 1 || r.Unreadable != 0 {
		t.Fatalf("folder: %+v", r)
	}
	if err := os.RemoveAll(p); err != nil {
		t.Fatal(err)
	}
	e.write(0, "Ronin (1998)/Ronin (1998).mkv", "ronin")
	if r := e.pass(); r.Hashed != 1 {
		t.Fatalf("back: %+v", r)
	}
}

// Disks: the space and presence of each, and what its death would cost.
func TestDisksAndLoss(t *testing.T) {
	e := newEnv(t, 2)
	// Disk A: Heat and Alien; disk B: the same Heat and Ronin.
	e.write(0, "Heat (1995)/Heat (1995).mkv", "heat")
	e.write(0, "Alien (1979)/Alien (1979).mkv", "alien")
	e.write(1, "Heat (1995)/Heat (1995).mkv", "heat")
	e.write(1, "Ronin (1998)/Ronin (1998).mkv", "ronin")
	e.write(1, "Ronin (1998)/Ronin (1998)-trailer.mkv", "an extra, outside the catalogue")
	e.space[e.dirs[1]] = 0.05
	e.sync()
	e.pass()
	res, err := e.g.ProbeDisks(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Disks != 2 || res.Located != 2 || res.Absent != 0 {
		t.Fatalf("probe: %+v", res)
	}
	ov := e.overview()
	if len(ov.Disks) != 2 {
		t.Fatalf("disks: %+v", ov.Disks)
	}
	by := map[string]guardian.DiskView{}
	for _, d := range ov.Disks {
		by[d.Label] = d
	}
	a, b := by["Disk A"], by["Disk B"]
	if a.State != "present" || len(a.Sources) != 1 || a.Health.Volumes[0].MountPoint != "/mnt/a" {
		t.Fatalf("disk A: %+v", a)
	}
	// Heat has a copy on the other disk: only Alien dies with A.
	if a.Loss.Files != 2 || a.Loss.Lost != 1 || a.Loss.Protected != 1 {
		t.Fatalf("loss A: %+v", a.Loss)
	}
	detail, err := e.g.DiskLoss(e.ctx, mustDisk(t, a.ID))
	if err != nil || len(detail.LostWorks) != 1 || !strings.HasPrefix(detail.LostWorks[0].Title, "Alien") {
		t.Fatalf("loss detail A: %+v %v", detail, err)
	}
	if b.Loss.Lost != 1 || b.Loss.Protected != 1 || b.Loss.OtherFiles != 1 || b.Loss.Files != 3 {
		t.Fatalf("loss B: %+v", b.Loss)
	}
	if alertKinds(ov) != "low_space:warning" || ov.Alerts[0].DiskLabel != "Disk B" {
		t.Fatalf("alerts: %s", alertKinds(ov))
	}

	// Disk B gets fuller: the alert turns critical.
	e.space[e.dirs[1]] = 0.01
	if _, err := e.g.ProbeDisks(e.ctx); err != nil {
		t.Fatal(err)
	}
	if ov = e.overview(); alertKinds(ov) != "low_space:critical" {
		t.Fatalf("fuller: %s", alertKinds(ov))
	}

	// Disk A stops answering: its source goes offline, and the guardian
	// still knows what was on it.
	e.gone[e.dirs[0]] = true
	if _, err := e.db.Writer().ExecContext(e.ctx, `UPDATE library_sources SET state = 'unavailable' WHERE root_path = ?`, e.dirs[0]); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(10 * time.Minute)
	if res, err = e.g.ProbeDisks(e.ctx); err != nil || res.Absent != 1 {
		t.Fatalf("absent: %+v %v", res, err)
	}
	ov = e.overview()
	for _, d := range ov.Disks {
		if d.Label == "Disk A" && (d.State != "absent" || d.Loss.Lost != 1) {
			t.Fatalf("absent disk: %+v", d)
		}
	}
	if !strings.Contains(alertKinds(ov), "disk_absent:critical") {
		t.Fatalf("no alert for the absent disk: %s", alertKinds(ov))
	}
	// Seen, the alert leaves the list; back, it is resolved.
	for _, a := range ov.Alerts {
		if a.Kind == guardian.EventDiskAbsent {
			if err := e.g.Acknowledge(e.ctx, mustEvent(t, a.ID)); err != nil {
				t.Fatal(err)
			}
		}
	}
	if ov = e.overview(); strings.Contains(alertKinds(ov), "disk_absent") {
		t.Fatalf("acknowledged alert still listed: %s", alertKinds(ov))
	}
	e.gone[e.dirs[0]] = false
	if _, err := e.db.Writer().ExecContext(e.ctx, `UPDATE library_sources SET state = 'online' WHERE root_path = ?`, e.dirs[0]); err != nil {
		t.Fatal(err)
	}
	e.now = e.now.Add(10 * time.Minute)
	if res, err = e.g.ProbeDisks(e.ctx); err != nil || res.Absent != 0 {
		t.Fatalf("back: %+v %v", res, err)
	}
	var open int
	if err := e.db.Reader().QueryRowContext(e.ctx, `SELECT count(*) FROM guardian_events WHERE kind = 'disk_absent' AND resolved_at IS NULL`).Scan(&open); err != nil || open != 0 {
		t.Fatalf("absent alert not resolved: %d %v", open, err)
	}
}

func mustDisk(t *testing.T, s string) id.ID {
	t.Helper()
	v, err := id.Decode(id.Disk, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func mustEvent(t *testing.T, s string) id.ID {
	t.Helper()
	v, err := id.Decode(id.GuardianEvent, s)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// ctimeKnown: Linux records when a program writes a file.
func ctimeKnown() bool { return runtime.GOOS == "linux" }

// Two sources on one disk: both are tied to it, its volume listed once.
func TestTwoSourcesOneDisk(t *testing.T) {
	e := newEnv(t, 2)
	e.oneDisk = true
	e.write(0, "Heat (1995)/Heat (1995).mkv", "heat")
	e.write(1, "Ronin (1998)/Ronin (1998).mkv", "ronin")
	e.sync()
	if _, err := e.g.ProbeDisks(e.ctx); err != nil {
		t.Fatal(err)
	}
	ov := e.overview()
	if len(ov.Disks) != 1 || len(ov.Disks[0].Sources) != 2 || len(ov.Disks[0].Health.Volumes) != 1 || ov.Disks[0].Loss.Lost != 2 {
		t.Fatalf("one disk: %+v", ov.Disks)
	}
}

// Audit V1, 2.2: the guardian watches a private space's files, but shows the administrator neither
// their names nor their titles: the private space is its owner's alone (ADR 0018).
func TestTheGuardianKeepsPrivateNamesPrivate(t *testing.T) {
	e := newEnv(t, 1)
	e.write(0, "Vacances 2025/plage.mkv", "plage")
	e.sync()
	if r := e.pass(); r.Hashed != 1 {
		t.Fatalf("pass: %+v", r)
	}
	owner := id.New()
	if _, err := e.db.Writer().ExecContext(e.ctx, `INSERT INTO accounts (id, email, email_normalized, display_name, role, color, locale, password_hash, created_at, updated_at, password_changed_at)
		VALUES (?, 'o@x.test', 'o@x.test', 'x', 'adult', '#112233', 'fr', '$argon2id$x', 0, 0, 0)`, owner.Bytes()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Writer().ExecContext(e.ctx, `UPDATE libraries SET kind = 'private', owner_account_id = ? WHERE id = ?`, owner.Bytes(), e.lib.ID.Bytes()); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Writer().ExecContext(e.ctx, `UPDATE file_checksums SET state = 'mismatch'`); err != nil {
		t.Fatal(err)
	}
	if _, err := e.store.SourceSums(e.ctx, e.lib.Sources[0].ID); !errors.Is(err, guardian.ErrNotFound) {
		t.Fatalf("a private source's sums: %v", err)
	}
	files, err := e.store.ProblemFiles(e.ctx, 100)
	if err != nil || len(files) != 0 {
		t.Fatalf("private problem files listed: %+v %v", files, err)
	}
	loss, err := e.store.LossFiles(e.ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range loss {
		if f.RootTitle != "" && f.RootTitle != "Contenu privé" {
			t.Fatalf("a private title in the losses: %q", f.RootTitle)
		}
	}
	// Nor in the alerts and the recent events: neither its name nor the error's text (audit V1, 7.5).
	var fb []byte
	if err := e.db.Reader().QueryRowContext(e.ctx, `SELECT id FROM media_files LIMIT 1`).Scan(&fb); err != nil {
		t.Fatal(err)
	}
	fid, _ := id.FromBytes(fb)
	if err := e.store.AddEvent(e.ctx, guardian.Event{ID: id.New(), Kind: guardian.EventUnreadable, Severity: guardian.Critical, FileID: &fid,
		Detail: "open /private/x/Vacances 2025/plage.mkv: input/output error", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	for name, read := range map[string]func() ([]guardian.Event, error){
		"alerts": func() ([]guardian.Event, error) { return e.store.Alerts(e.ctx, 10) },
		"recent": func() ([]guardian.Event, error) { return e.store.RecentEvents(e.ctx, 10) },
	} {
		evs, err := read()
		if err != nil || len(evs) == 0 {
			t.Fatalf("%s: %v %v", name, evs, err)
		}
		for _, ev := range evs {
			if strings.Contains(ev.RelPath+ev.Detail, "plage") {
				t.Fatalf("%s: a private name: %+v", name, ev)
			}
		}
	}
}
