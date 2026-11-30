// Package sqlstore implements scanner.Store on the embedded SQLite database.
package sqlstore

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/scanner"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/sqlitedb/dbgen"
)

// Store is the SQLite scanner store.
type Store struct {
	db *sqlitedb.DB
	q  *dbgen.Queries
}

// New returns a store on db.
func New(db *sqlitedb.DB) *Store { return &Store{db: db, q: dbgen.New()} }

var _ scanner.Store = (*Store)(nil)

func ms(t time.Time) int64 { return t.UnixMilli() }

// LiveFiles returns the files of a source that are not deleted.
func (s *Store) LiveFiles(ctx context.Context, sourceID id.ID) ([]scanner.Known, error) {
	rows, err := s.q.LiveFiles(ctx, s.db.Reader(), sourceID.Bytes())
	if err != nil {
		return nil, err
	}
	out := make([]scanner.Known, len(rows))
	for i, r := range rows {
		fid, err := id.FromBytes(r.ID)
		if err != nil {
			return nil, fmt.Errorf("scanner store: %w", err)
		}
		out[i] = scanner.Known{ID: fid, RelPath: r.RelPath, Size: r.SizeBytes, MTime: time.UnixMilli(r.Mtime).UTC(),
			Fingerprint: r.QuickFingerprint, Presence: scanner.Presence(r.Presence),
			PresenceSince: time.UnixMilli(r.PresenceSince).UTC(), MissedScans: int(r.MissedScans)}
	}
	return out, nil
}

// Apply writes a batch of operations in one transaction.
func (s *Store) Apply(ctx context.Context, sourceID id.ID, ops []scanner.Op, now time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		for _, op := range ops {
			var err error
			switch op.Kind {
			case scanner.OpInsert:
				err = s.q.InsertFile(ctx, tx, dbgen.InsertFileParams{ID: op.ID.Bytes(), SourceID: sourceID.Bytes(), RelPath: op.RelPath,
					SizeBytes: op.Size, Mtime: ms(op.MTime), QuickFingerprint: op.Fingerprint, Presence: string(op.Presence),
					PresenceSince: ms(now), FirstSeenAt: ms(now), LastSeenAt: ms(now), CreatedAt: ms(now), UpdatedAt: ms(now)})
			case scanner.OpUpdate, scanner.OpMove:
				changed := int64(0)
				if op.ContentChanged {
					changed = 1
				}
				err = s.q.UpdateFileSeen(ctx, tx, dbgen.UpdateFileSeenParams{RelPath: op.RelPath, SizeBytes: op.Size,
					Mtime: ms(op.MTime), QuickFingerprint: op.Fingerprint, Presence: string(op.Presence), PresenceSince: ms(now),
					Now: ms(now), ContentChanged: changed, ID: op.ID.Bytes()})
			case scanner.OpMarkMissing:
				err = s.q.MarkFileMissing(ctx, tx, dbgen.MarkFileMissingParams{Now: ms(now), ID: op.ID.Bytes()})
			case scanner.OpMarkDeleted:
				err = s.q.MarkFileDeleted(ctx, tx, dbgen.MarkFileDeletedParams{Now: ms(now), ID: op.ID.Bytes()})
			}
			if err != nil {
				return fmt.Errorf("scanner store: %s: %w", op.RelPath, err)
			}
		}
		return nil
	})
}

// StartRun records a scan start.
func (s *Store) StartRun(ctx context.Context, r scanner.Run) error {
	kind := "incremental"
	if r.Full {
		kind = "full"
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		return s.q.StartScanRun(ctx, tx, dbgen.StartScanRunParams{ID: r.ID.Bytes(), SourceID: r.SourceID.Bytes(), Kind: kind, StartedAt: ms(r.StartedAt)})
	})
}

// FinishRun records the outcome and counters of a scan.
func (s *Store) FinishRun(ctx context.Context, r scanner.Run) error {
	var fin sql.NullInt64
	if r.FinishedAt != nil {
		fin = sql.NullInt64{Int64: ms(*r.FinishedAt), Valid: true}
	}
	c := r.Counters
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		return s.q.FinishScanRun(ctx, tx, dbgen.FinishScanRunParams{State: r.State, AbortReason: r.AbortReason,
			FilesSeen: int64(c.Seen), FilesNew: int64(c.New), FilesChanged: int64(c.Changed), FilesMoved: int64(c.Moved),
			FilesMissing: int64(c.Missing), FilesDeleted: int64(c.Deleted), FilesSettling: int64(c.Settling),
			Errors: int64(r.Errors), FinishedAt: fin, ID: r.ID.Bytes()})
	})
}

// SetFullScan records the time of the last completed full scan.
func (s *Store) SetFullScan(ctx context.Context, sourceID id.ID, at time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		return s.q.SetSourceFullScan(ctx, tx, dbgen.SetSourceFullScanParams{LastFullScanAt: sql.NullInt64{Int64: ms(at), Valid: true}, ID: sourceID.Bytes()})
	})
}
