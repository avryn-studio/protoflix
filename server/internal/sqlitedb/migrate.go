package sqlitedb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"time"

	"github.com/pressly/goose/v3"
)

// Migrator applies the embedded migrations (ADR 0005). It uses its own
// connection with the writer pragmas; callers must hold the InstanceLock so
// that no other process migrates concurrently.
type Migrator struct {
	path     string
	db       *sql.DB
	provider *goose.Provider
}

// MigrationState is one line of Status.
type MigrationState struct {
	Version   int64
	Name      string
	Applied   bool
	AppliedAt time.Time
}

// NewMigrator prepares migrations from fsys for the database at path.
// log may be nil.
func NewMigrator(path string, fsys fs.FS, log *slog.Logger) (*Migrator, error) {
	db, err := sql.Open(DriverName, DSN(path, false, 30*time.Second))
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	// Out of order: two lines of work may number their migrations apart, and
	// one merged later brings numbers below those a database already has
	// (00039 and 00040 after 00041 to 00043). Each applies once all the same.
	opts := []goose.ProviderOption{goose.WithDisableGlobalRegistry(true), goose.WithAllowOutofOrder(true)}
	if log != nil {
		opts = append(opts, goose.WithSlog(log.With(slog.String("component", "migrations"))))
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, db, fsys, opts...)
	if err != nil {
		db.Close()
		return nil, fmt.Errorf("migrations: %w", err)
	}
	return &Migrator{path: path, db: db, provider: p}, nil
}

// Versions returns the applied and the latest available versions.
func (m *Migrator) Versions(ctx context.Context) (current, target int64, err error) {
	return m.provider.GetVersions(ctx)
}

// Pending says whether some migration is not applied yet, including one
// numbered below the database's version.
func (m *Migrator) Pending(ctx context.Context) (bool, error) {
	return m.provider.HasPending(ctx)
}

// Up applies every pending migration, each in its own transaction.
func (m *Migrator) Up(ctx context.Context) ([]MigrationState, error) {
	res, err := m.provider.Up(ctx)
	out := make([]MigrationState, 0, len(res))
	for _, r := range res {
		out = append(out, MigrationState{Version: r.Source.Version, Name: r.Source.Path, Applied: r.Error == nil})
	}
	var partial *goose.PartialError
	if errors.As(err, &partial) {
		return out, fmt.Errorf("migration %d failed: %w", partial.Failed.Source.Version, partial.Err)
	}
	return out, err
}

// DownTo rolls back to version. For tests: production migrations go
// forward only (ADR 0005).
func (m *Migrator) DownTo(ctx context.Context, version int64) error {
	_, err := m.provider.DownTo(ctx, version)
	return err
}

// Status lists every known migration and whether it is applied.
func (m *Migrator) Status(ctx context.Context) ([]MigrationState, error) {
	st, err := m.provider.Status(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]MigrationState, 0, len(st))
	for _, s := range st {
		out = append(out, MigrationState{
			Version:   s.Source.Version,
			Name:      s.Source.Path,
			Applied:   s.State == goose.StateApplied,
			AppliedAt: s.AppliedAt,
		})
	}
	return out, nil
}

// Path returns the database path the migrator works on.
func (m *Migrator) Path() string { return m.path }

// Close releases the migration connection.
func (m *Migrator) Close() error { return m.db.Close() }
