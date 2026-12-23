package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"strings"
	"time"

	"protoflix/server/internal/backup"
	bstore "protoflix/server/internal/backup/sqlstore"
	"protoflix/server/internal/downloads/torrentwire"
	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/config"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/updates"
)

// jobBackup makes one encrypted backup and sends it (ADR 0070).
const (
	jobBackup      = "backup.offsite"
	backupRetry    = 15 * time.Minute
	backupDeadline = 12 * time.Hour // a large database over a slow line
)

type backupPayload struct {
	Requested time.Time `json:"requested_at"`
}

// newBackup wires the encrypted backups to the data folder, the queue and the
// event bus.
func newBackup(ctx context.Context, cfg config.Config, db *sqlitedb.DB, q *jobs.Queue, bus *events.Bus, log *slog.Logger) (*backup.Service, error) {
	key, err := secretbox.LoadOrCreateKey(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	box, err := secretbox.New(key)
	if err != nil {
		return nil, err
	}
	inst, err := ensureInstance(ctx, db)
	if err != nil {
		return nil, err
	}
	var schema int64
	if err := db.Reader().QueryRowContext(ctx, `SELECT COALESCE(MAX(version_id), 0) FROM goose_db_version`).Scan(&schema); err != nil {
		return nil, err
	}
	name := strings.ToLower(inst.String())
	return backup.New(backup.Options{
		Store:    bstore.New(db, box),
		Source:   backupSource(cfg),
		Snapshot: func(ctx context.Context, dest string) error { return sqlitedb.Backup(ctx, cfg.DatabasePath(), dest) },
		WorkDir:  cfg.BackupDir(),
		// The end of the instance's identifier: its start is a date.
		Server:  name[len(name)-8:],
		Version: buildinfo.Get().Version,
		Schema:  schema,
		Enqueue: func(ctx context.Context, requested time.Time, hasten bool) (string, error) {
			j, _, err := q.Enqueue(ctx, jobs.EnqueueRequest{Type: jobBackup, Label: "Sauvegarde chiffrée hors site", MaxAttempts: 3,
				IdempotencyKey: "backup", Hasten: hasten, Payload: backupPayload{requested}})
			if err != nil {
				return "", err
			}
			return id.Encode(id.Job, j.ID), nil
		},
		Changed: func() { bus.Publish("backup", "updated", map[string]string{}, events.Audience{Admins: true}) },
		Log:     log.With(slog.String("component", "backup")),
	}), nil
}

// backupHandlers are local: they read the data folder.
func backupHandlers(b *backup.Service) []jobs.HandlerSpec {
	return []jobs.HandlerSpec{{
		Type: jobBackup, LocalOnly: true, Timeout: backupDeadline,
		Handler: func(ctx context.Context, l jobs.Lease, p jobs.Progress) (json.RawMessage, error) {
			var in backupPayload
			if err := json.Unmarshal(l.Payload, &in); err != nil {
				return nil, jobs.Permanent("bad_payload", err)
			}
			rep, err := b.Do(ctx, in.Requested, p)
			switch {
			case errors.Is(err, backup.ErrNoKey):
				return nil, jobs.Permanent("backup_no_key", err)
			case err != nil && ctx.Err() == nil:
				// The reason only: the detail is in the log.
				reason := backup.ReasonOf(err, backup.ArchiveFailed)
				return nil, &jobs.JobError{Code: "backup_" + string(reason), Message: string(reason), Retryable: true, After: backupRetry}
			case err != nil:
				return nil, err
			}
			return json.Marshal(rep)
		},
	}}
}

// backupSource: all of the data folder but what is made again, what is
// temporary, and the media. What is left out is listed, not what is taken: a
// new file is in the backups without anybody thinking of it.
func backupSource(cfg config.Config) backup.Source {
	out := map[string]bool{
		"downloads": true, "live": true, "exports": true, updates.FolderName: true,
		"modules/.store/staging": true,
		sqlitedb.LockFile:        true, SetupCodeFile: true, identity.LocalResetFile: true, "crash.log": true,
	}
	for _, dir := range []string{cfg.BackupDir(), cfg.CacheDir, cfg.TranscodeDir, cfg.PrivateDir, cfg.LogDir, cfg.SmartDir} {
		if rel, ok := inside(cfg.DataDir, dir); ok {
			out[rel] = true
		}
	}
	db := filepath.Base(cfg.DatabasePath())
	return backup.Source{
		DataDir: cfg.DataDir, Database: db, Required: []string{secretbox.KeyFile},
		Exclude: func(rel string, dir bool) bool {
			base := path.Base(rel)
			if out[rel] || strings.HasSuffix(base, ".sock") {
				return true
			}
			if !strings.Contains(rel, "/") {
				return strings.HasPrefix(rel, db+"-") || strings.HasPrefix(rel, sqlitedb.LockFile+"-") ||
					strings.HasPrefix(rel, backup.StagePrefix) || strings.HasPrefix(rel, backup.BeforePrefix) ||
					strings.Contains(rel, ".before-restore-") || strings.HasPrefix(rel, ".write-test-")
			}
			for _, p := range []string{"modules/*/data/" + torrentwire.Folder, "modules/*/data.previous", "modules/*/data.update.tmp"} {
				if ok, _ := path.Match(p, rel); ok {
					return true
				}
			}
			return false
		},
	}
}

// inside gives dir relative to root, with slashes, when it is a folder in it.
func inside(root, dir string) (string, bool) {
	if dir == "" {
		return "", false
	}
	rel, err := filepath.Rel(root, dir)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return "", false
	}
	return filepath.ToSlash(rel), true
}

// Restored says what a restore put in place.
type Restored struct {
	Manifest backup.Manifest
	Files    int
	Before   string // folder of what was there; empty on a new machine
}

func unpack(ctx context.Context, r io.Reader, recovery, dir string) (Restored, error) {
	var out Restored
	key, err := backup.ParseRecoveryKey(recovery)
	if err != nil {
		return out, err
	}
	if out.Manifest, out.Files, err = backup.ReadArchive(ctx, r, key, dir); err != nil {
		return out, err
	}
	db := filepath.Join(dir, config.DatabaseFile)
	if err := sqlitedb.Verify(ctx, db); err != nil {
		return out, fmt.Errorf("the backup's database: %w", err)
	}
	m, err := sqlitedb.NewMigrator(db, migrationsFS, nil)
	if err != nil {
		return out, err
	}
	defer m.Close()
	cur, target, err := m.Versions(ctx)
	if err != nil {
		return out, err
	}
	if cur > target {
		return out, fmt.Errorf("this backup was made by ProtoFlix %s, newer than this one: install that version or a later one, then restore", out.Manifest.ServerVersion)
	}
	return out, nil
}

// RestoreBackup puts a sealed backup in the data folder. Nothing there changes
// before the whole archive has been read and its database checked; what was
// there is kept aside. The server must be stopped: the caller holds the lock.
func RestoreBackup(ctx context.Context, cfg config.Config, r io.Reader, recovery string) (Restored, error) {
	old, _ := filepath.Glob(filepath.Join(cfg.DataDir, backup.StagePrefix+"*"))
	for _, d := range old { // of a restore that was cut
		_ = os.RemoveAll(d)
	}
	stage, err := os.MkdirTemp(cfg.DataDir, backup.StagePrefix)
	if err != nil {
		return Restored{}, err
	}
	defer os.RemoveAll(stage)
	out, err := unpack(ctx, r, recovery, stage)
	if err != nil {
		return out, err
	}
	db := config.DatabaseFile
	// The side files of the check just made, and a lock: the one here is held.
	for _, name := range []string{db + "-wal", db + "-shm", db + "-journal", sqlitedb.LockFile, sqlitedb.LockFile + "-journal"} {
		_ = os.Remove(filepath.Join(stage, name))
	}
	if out.Before, err = backup.PutInPlace(stage, cfg.DataDir, []string{db + "-wal", db + "-shm"}, time.Now()); err != nil {
		return out, err
	}
	backup.PruneBefore(cfg.DataDir)
	return out, nil
}
