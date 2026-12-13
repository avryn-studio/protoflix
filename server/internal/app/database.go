package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/fsinfo"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/sqlitedb/dbgen"
	"protoflix/server/migrations"
)

// migrationsFS is the migration source; tests replace it.
var migrationsFS fs.FS = migrations.FS

// ErrSchemaOutdated means the database needs migrations and automatic
// migration is off.
var ErrSchemaOutdated = errors.New("database schema is out of date")

// coordinatorDB is what the coordinator holds for its lifetime.
type coordinatorDB struct {
	db   *sqlitedb.DB
	lock *sqlitedb.InstanceLock
}

func (c *coordinatorDB) Close() error {
	if c == nil {
		return nil
	}
	return errors.Join(c.db.Close(), c.lock.Release())
}

// prepareDataDir creates the data directory and refuses network filesystems.
func prepareDataDir(cfg config.Config, log *slog.Logger) error {
	if err := os.MkdirAll(cfg.DataDir, 0o700); err != nil {
		return fmt.Errorf("data directory: %w", err)
	}
	// Fail with an actionable message rather than SQLite's "unable to open
	// database file" when the service user cannot write there.
	probe, err := os.CreateTemp(cfg.DataDir, ".write-test-*")
	if err != nil {
		return fmt.Errorf("data directory %s is not writable by this process (uid %d): fix its owner or permissions: %w", cfg.DataDir, os.Getuid(), err)
	}
	probe.Close()
	os.Remove(probe.Name())
	info, err := sqlitedb.CheckLocalFS(cfg.DataDir)
	if err != nil {
		return err
	}
	if info.Kind == fsinfo.Uncertain {
		log.Warn("cannot confirm the data directory is on a local disk; the SQLite database must not be on a network share",
			slog.String("data_dir", cfg.DataDir), slog.String("filesystem", info.Name))
	}
	return nil
}

// openCoordinatorDB runs the startup sequence of the coordinator: data
// directory checks, instance lock, schema check (and migration when
// allowed), open, instance row.
func openCoordinatorDB(ctx context.Context, cfg config.Config, log *slog.Logger) (_ *coordinatorDB, err error) {
	if err := prepareDataDir(cfg, log); err != nil {
		return nil, err
	}
	lock, err := sqlitedb.AcquireInstanceLock(ctx, cfg.DataDir)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			lock.Release()
		}
	}()

	cur, target, pending, err := schemaVersions(ctx, cfg)
	if err != nil {
		return nil, err
	}
	switch {
	case cur > target:
		return nil, fmt.Errorf("database schema version %d is newer than this build supports (%d): downgrades are not supported, run a newer protoflix or restore a backup", cur, target)
	case pending && cur > 0 && !cfg.AutoMigrate:
		// An existing database is only migrated on request, after a
		// backup; a brand-new one (version 0) has nothing to lose and is
		// initialised directly.
		return nil, fmt.Errorf("%w: version %d, this build needs %d — run `protoflix migrate up` (a backup is taken first) or set %sAUTO_MIGRATE=true", ErrSchemaOutdated, cur, target, config.Prefix)
	case pending:
		if _, err := migrateLocked(ctx, cfg, log); err != nil {
			return nil, err
		}
	}

	db, err := sqlitedb.Open(ctx, cfg.DatabasePath(), sqlitedb.Options{})
	if err != nil {
		return nil, err
	}
	defer func() {
		if err != nil {
			db.Close()
		}
	}()
	instance, err := ensureInstance(ctx, db)
	if err != nil {
		return nil, err
	}
	if err := checkSecretsKey(ctx, cfg.DataDir, db); err != nil {
		return nil, err
	}
	sqliteVersion, _ := db.SQLiteVersion(ctx)
	log.InfoContext(ctx, "database ready",
		slog.String("path", cfg.DatabasePath()),
		slog.Int64("schema_version", target),
		slog.String("sqlite", sqliteVersion),
		slog.String("instance", id.Encode(id.Instance, instance)))
	return &coordinatorDB{db: db, lock: lock}, nil
}

func schemaVersions(ctx context.Context, cfg config.Config) (cur, target int64, pending bool, err error) {
	m, err := sqlitedb.NewMigrator(cfg.DatabasePath(), migrationsFS, nil)
	if err != nil {
		return 0, 0, false, err
	}
	defer m.Close()
	if cur, target, err = m.Versions(ctx); err != nil {
		return 0, 0, false, err
	}
	pending, err = m.Pending(ctx)
	return cur, target, pending, err
}

// MigrationReport describes what MigrateUp did.
type MigrationReport struct {
	From, To int64
	Backup   string // empty when the database was new
	Applied  []sqlitedb.MigrationState
}

// MigrateUp takes the instance lock (so the server must be stopped), backs
// the database up when it already has data, and applies pending migrations.
func MigrateUp(ctx context.Context, cfg config.Config, log *slog.Logger) (MigrationReport, error) {
	if err := prepareDataDir(cfg, log); err != nil {
		return MigrationReport{}, err
	}
	lock, err := sqlitedb.AcquireInstanceLock(ctx, cfg.DataDir)
	if err != nil {
		return MigrationReport{}, err
	}
	defer lock.Release()
	return migrateLocked(ctx, cfg, log)
}

// migrateLocked expects the caller to hold the instance lock.
func migrateLocked(ctx context.Context, cfg config.Config, log *slog.Logger) (MigrationReport, error) {
	m, err := sqlitedb.NewMigrator(cfg.DatabasePath(), migrationsFS, log)
	if err != nil {
		return MigrationReport{}, err
	}
	defer m.Close()
	cur, target, err := m.Versions(ctx)
	if err != nil {
		return MigrationReport{}, err
	}
	rep := MigrationReport{From: cur, To: cur}
	if pending, err := m.Pending(ctx); err != nil || !pending || cur > target {
		return rep, err
	}
	if cur > 0 {
		rep.Backup = filepath.Join(cfg.BackupDir(),
			fmt.Sprintf("pre-migrate-v%d-%s.db", cur, time.Now().UTC().Format("20060102T150405Z")))
		log.InfoContext(ctx, "backing up before migration", slog.String("backup", rep.Backup))
		if err := sqlitedb.Backup(ctx, cfg.DatabasePath(), rep.Backup); err != nil {
			return rep, fmt.Errorf("pre-migration backup failed, nothing was migrated: %w", err)
		}
	}
	rep.Applied, err = m.Up(ctx)
	if err != nil {
		if first := earlierMigrationBackup(cfg.BackupDir(), cur, rep.Backup); first != "" {
			// The service manager starts a server that fails again every few
			// seconds: one whole copy each time fills the disk. The first is enough.
			if rerr := os.Remove(rep.Backup); rerr == nil {
				rep.Backup = first
			}
		}
		if rep.Backup != "" {
			return rep, fmt.Errorf("%w (backup of the previous state: %s)", err, rep.Backup)
		}
		return rep, err
	}
	rep.To, _, _ = m.Versions(ctx)
	log.InfoContext(ctx, "migrations applied", slog.Int64("from", rep.From), slog.Int64("to", rep.To))
	if rep.Backup != "" {
		for _, old := range pruneMigrationBackups(cfg.BackupDir(), keptMigrationBackups) {
			log.InfoContext(ctx, "old pre-migration backup removed", slog.String("backup", old))
		}
	}
	return rep, nil
}

// earlierMigrationBackup gives the oldest copy of this schema version made in
// the day before latest, "" if there is none.
func earlierMigrationBackup(dir string, version int64, latest string) string {
	ents, err := os.ReadDir(dir)
	st, serr := os.Stat(latest)
	if err != nil || serr != nil {
		return ""
	}
	for _, e := range ents { // by name, so by age
		if !e.Type().IsRegular() || !strings.HasPrefix(e.Name(), fmt.Sprintf("pre-migrate-v%d-", version)) || !strings.HasSuffix(e.Name(), ".db") ||
			e.Name() == filepath.Base(latest) {
			continue
		}
		if i, err := e.Info(); err == nil && st.ModTime().Sub(i.ModTime()) < 24*time.Hour {
			return filepath.Join(dir, e.Name())
		}
	}
	return ""
}

// keptMigrationBackups: the copies taken before a migration are whole databases. Kept
// forever, each migration added one, and a deleted account's data lived on in all of them
// (audit V1, 7.1). The newest few are enough to go back; the server owner's own backups
// (protoflix backup create) are never touched.
const keptMigrationBackups = 3

// pruneMigrationBackups removes all but the newest keep pre-migrate-v*.db files of dir
// and returns what it removed. Their names carry the UTC time, so they sort by age.
func pruneMigrationBackups(dir string, keep int) []string {
	ents, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	type backup struct {
		name  string
		stamp string
	}
	var all []backup
	for _, e := range ents {
		n := e.Name()
		if !e.Type().IsRegular() || !strings.HasPrefix(n, "pre-migrate-v") || !strings.HasSuffix(n, ".db") {
			continue
		}
		i := strings.LastIndexByte(n, '-')
		all = append(all, backup{n, n[i+1:]})
	}
	if len(all) <= keep {
		return nil
	}
	sort.Slice(all, func(i, j int) bool { return all[i].stamp > all[j].stamp })
	var gone []string
	for _, b := range all[keep:] {
		p := filepath.Join(dir, b.name)
		if os.Remove(p) == nil {
			gone = append(gone, p)
		}
	}
	return gone
}

// MigrationStatus lists migrations without taking the lock (read only).
func MigrationStatus(ctx context.Context, cfg config.Config) ([]sqlitedb.MigrationState, error) {
	if _, err := os.Stat(cfg.DatabasePath()); errors.Is(err, os.ErrNotExist) {
		m, err := sqlitedb.NewMigrator(filepath.Join(os.TempDir(), "protoflix-status-"+id.New().String()+".db"), migrationsFS, nil)
		if err != nil {
			return nil, err
		}
		defer func() { p := m.Path(); m.Close(); os.Remove(p) }()
		return m.Status(ctx)
	}
	m, err := sqlitedb.NewMigrator(cfg.DatabasePath(), migrationsFS, nil)
	if err != nil {
		return nil, err
	}
	defer m.Close()
	return m.Status(ctx)
}

// ensureInstance creates the server_instance row on first start and
// refreshes it afterwards. It returns the stable instance ID.
func ensureInstance(ctx context.Context, db *sqlitedb.DB) (id.ID, error) {
	var out id.ID
	now := time.Now().UnixMilli()
	version := buildinfo.Get().Version
	err := db.WithTx(ctx, func(tx *sql.Tx) error {
		q := dbgen.New()
		row, err := q.GetInstance(ctx, tx)
		if errors.Is(err, sql.ErrNoRows) {
			out = id.New()
			return q.CreateInstance(ctx, tx, dbgen.CreateInstanceParams{
				InstanceID: out.Bytes(), CreatedAt: now, LastStartedAt: now, LastVersion: version,
			})
		}
		if err != nil {
			return err
		}
		if out, err = id.FromBytes(row.InstanceID); err != nil {
			return err
		}
		return q.TouchInstance(ctx, tx, dbgen.TouchInstanceParams{LastStartedAt: now, LastVersion: version})
	})
	return out, err
}
