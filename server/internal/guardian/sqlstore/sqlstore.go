// Package sqlstore implements guardian.Store on the embedded SQLite database.
package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"protoflix/server/internal/guardian"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
)

// Store is the SQLite guardian store.
type Store struct{ db *sqlitedb.DB }

// New returns a store on db.
func New(db *sqlitedb.DB) *Store { return &Store{db: db} }

var _ guardian.Store = (*Store)(nil)

func ms(t time.Time) int64 { return t.UnixMilli() }

func fromMs(v int64) time.Time { return time.UnixMilli(v).UTC() }

func optID(b []byte) (*id.ID, error) {
	if b == nil {
		return nil, nil
	}
	v, err := id.FromBytes(b)
	if err != nil {
		return nil, err
	}
	return &v, nil
}

func idArg(v *id.ID) any {
	if v == nil {
		return nil
	}
	return v.Bytes()
}

// due: never read, due again, or changed since the scanner last saw it.
const dueClause = `(c.file_id IS NULL OR c.due_at <= ?1
	OR ((c.size_bytes <> f.size_bytes OR c.mtime_ns / 1000000 <> f.mtime) AND c.verified_at < f.updated_at))`

const checksumCols = `c.digest, c.size_bytes, c.mtime_ns, c.ctime_ns, c.state, c.seen_digest, c.detail, c.hashed_at, c.verified_at, c.due_at`

type scanner interface{ Scan(dest ...any) error }

func scanChecksum(fileID id.ID, digest []byte, size, mtime, ctime sql.NullInt64, state sql.NullString, seen []byte, detail sql.NullString,
	hashed, verified, due sql.NullInt64) *guardian.Checksum {
	if !state.Valid {
		return nil
	}
	return &guardian.Checksum{FileID: fileID, Digest: digest, Size: size.Int64, MTimeNs: mtime.Int64, CTimeNs: ctime.Int64,
		State: state.String, SeenDigest: seen, Detail: detail.String, HashedAt: fromMs(hashed.Int64),
		VerifiedAt: fromMs(verified.Int64), DueAt: fromMs(due.Int64)}
}

// Candidates lists the files to read, the never read first, then those the
// scanner saw change, then the most overdue.
func (s *Store) Candidates(ctx context.Context, now time.Time, limit int) ([]guardian.Candidate, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `
SELECT f.id, f.source_id, src.root_path, f.rel_path, f.size_bytes, f.mtime, l.owner_account_id IS NOT NULL, `+checksumCols+`
FROM media_files f
JOIN library_sources src ON src.id = f.source_id
JOIN libraries l ON l.id = src.library_id
LEFT JOIN file_checksums c ON c.file_id = f.id
WHERE f.presence = 'present' AND src.state = 'online' AND src.root_path NOT LIKE 'federation:%' AND `+dueClause+`
ORDER BY CASE WHEN c.file_id IS NULL THEN 0 WHEN c.due_at <= ?1 THEN 2 ELSE 1 END, c.due_at, f.id
LIMIT ?2`, ms(now), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []guardian.Candidate
	for rows.Next() {
		var (
			fid, sid              []byte
			c                     guardian.Candidate
			digest, seen          []byte
			size, mtime, ctime    sql.NullInt64
			hashed, verified, due sql.NullInt64
			state, detail         sql.NullString
		)
		if err := rows.Scan(&fid, &sid, &c.Root, &c.RelPath, &c.Size, &c.MTimeMs, &c.Private, &digest, &size, &mtime, &ctime, &state, &seen, &detail,
			&hashed, &verified, &due); err != nil {
			return nil, err
		}
		if c.FileID, err = id.FromBytes(fid); err != nil {
			return nil, err
		}
		if c.SourceID, err = id.FromBytes(sid); err != nil {
			return nil, err
		}
		c.Ref = scanChecksum(c.FileID, digest, size, mtime, ctime, state, seen, detail, hashed, verified, due)
		out = append(out, c)
	}
	return out, rows.Err()
}

// SaveChecksum writes a file's reference sum and state.
func (s *Store) SaveChecksum(ctx context.Context, c guardian.Checksum) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `
INSERT INTO file_checksums (file_id, digest, size_bytes, mtime_ns, ctime_ns, state, seen_digest, detail, hashed_at, verified_at, due_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (file_id) DO UPDATE SET digest = excluded.digest, size_bytes = excluded.size_bytes, mtime_ns = excluded.mtime_ns,
	ctime_ns = excluded.ctime_ns, state = excluded.state, seen_digest = excluded.seen_digest, detail = excluded.detail,
	hashed_at = excluded.hashed_at, verified_at = excluded.verified_at, due_at = excluded.due_at`,
			c.FileID.Bytes(), c.Digest, c.Size, c.MTimeNs, c.CTimeNs, c.State, c.SeenDigest, c.Detail,
			ms(c.HashedAt), ms(c.VerifiedAt), ms(c.DueAt))
		if err != nil {
			return fmt.Errorf("guardian store: checksum: %w", err)
		}
		return nil
	})
}

// Checksum returns a file's reference sum.
func (s *Store) Checksum(ctx context.Context, fileID id.ID) (guardian.Checksum, bool, error) {
	var (
		digest, seen          []byte
		size, mtime, ctime    sql.NullInt64
		hashed, verified, due sql.NullInt64
		state, detail         sql.NullString
	)
	err := s.db.Reader().QueryRowContext(ctx, `SELECT `+checksumCols+` FROM file_checksums c WHERE c.file_id = ?`, fileID.Bytes()).
		Scan(&digest, &size, &mtime, &ctime, &state, &seen, &detail, &hashed, &verified, &due)
	if errors.Is(err, sql.ErrNoRows) {
		return guardian.Checksum{}, false, nil
	}
	if err != nil {
		return guardian.Checksum{}, false, err
	}
	return *scanChecksum(fileID, digest, size, mtime, ctime, state, seen, detail, hashed, verified, due), true, nil
}

// FileOf returns where a file lives.
func (s *Store) FileOf(ctx context.Context, fileID id.ID) (id.ID, string, error) {
	var sid []byte
	var rel string
	err := s.db.Reader().QueryRowContext(ctx, `SELECT source_id, rel_path FROM media_files WHERE id = ?`, fileID.Bytes()).Scan(&sid, &rel)
	if errors.Is(err, sql.ErrNoRows) {
		return id.ID{}, "", guardian.ErrNotFound
	}
	if err != nil {
		return id.ID{}, "", err
	}
	v, err := id.FromBytes(sid)
	return v, rel, err
}

// Counts sums up the checksums of the present files.
func (s *Store) Counts(ctx context.Context, now time.Time) (guardian.Counts, error) {
	var c guardian.Counts
	var last sql.NullInt64
	err := s.db.Reader().QueryRowContext(ctx, `
SELECT count(*), coalesce(sum(f.size_bytes), 0),
	coalesce(sum(c.file_id IS NOT NULL AND c.digest <> zeroblob(32)), 0),
	coalesce(sum(CASE WHEN c.file_id IS NOT NULL AND c.digest <> zeroblob(32) THEN f.size_bytes ELSE 0 END), 0),
	coalesce(sum(`+dueClause+`), 0),
	coalesce(sum(CASE WHEN `+dueClause+` THEN f.size_bytes ELSE 0 END), 0),
	coalesce(sum(c.state = 'mismatch'), 0), coalesce(sum(c.state = 'unreadable'), 0),
	max(c.verified_at)
FROM media_files f
LEFT JOIN file_checksums c ON c.file_id = f.id
WHERE f.presence = 'present'`, ms(now)).Scan(&c.Files, &c.Bytes, &c.Hashed, &c.HashedB, &c.Due, &c.DueBytes, &c.Mismatch, &c.Unreadable, &last)
	if err != nil {
		return c, err
	}
	if last.Valid {
		t := fromMs(last.Int64)
		c.LastPassAt = &t
	}
	return c, nil
}

// ProblemFiles lists the files whose last read went wrong. Those of an account's private space are
// counted (Counts) but never listed by path: the guardian is the administrator's, and the private
// space is its owner's alone (ADR 0018, audit V1 2.2).
func (s *Store) ProblemFiles(ctx context.Context, limit int) ([]guardian.ProblemFile, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `
SELECT f.id, f.source_id, f.rel_path, f.size_bytes, c.state, c.detail, c.verified_at
FROM file_checksums c JOIN media_files f ON f.id = c.file_id
JOIN library_sources src ON src.id = f.source_id JOIN libraries l ON l.id = src.library_id
WHERE c.state <> 'ok' AND f.presence <> 'deleted' AND l.owner_account_id IS NULL
ORDER BY c.verified_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []guardian.ProblemFile{}
	for rows.Next() {
		var p guardian.ProblemFile
		var fid, sid []byte
		var at int64
		if err := rows.Scan(&fid, &sid, &p.RelPath, &p.Size, &p.State, &p.Detail, &at); err != nil {
			return nil, err
		}
		if p.FileID, err = id.FromBytes(fid); err != nil {
			return nil, err
		}
		if p.SourceID, err = id.FromBytes(sid); err != nil {
			return nil, err
		}
		p.VerifiedAt = fromMs(at)
		out = append(out, p)
	}
	return out, rows.Err()
}

// SourceSums returns the sums of a source's present files, by path.
func (s *Store) SourceSums(ctx context.Context, sourceID id.ID) ([]guardian.SumLine, error) {
	var n int
	// A private space's source is not one: its file names are its owner's (audit V1, 2.2).
	if err := s.db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM library_sources src JOIN libraries l ON l.id = src.library_id
WHERE src.id = ? AND l.owner_account_id IS NULL`, sourceID.Bytes()).Scan(&n); err != nil {
		return nil, err
	}
	if n == 0 {
		return nil, guardian.ErrNotFound
	}
	rows, err := s.db.Reader().QueryContext(ctx, `
SELECT f.rel_path, c.digest FROM media_files f JOIN file_checksums c ON c.file_id = f.id
WHERE f.source_id = ? AND f.presence = 'present' AND c.state = 'ok'
ORDER BY f.rel_path`, sourceID.Bytes())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []guardian.SumLine
	for rows.Next() {
		var l guardian.SumLine
		if err := rows.Scan(&l.RelPath, &l.Digest); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// AddEvent records an event.
func (s *Store) AddEvent(ctx context.Context, e guardian.Event) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `INSERT INTO guardian_events (id, kind, severity, file_id, disk_id, detail, at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
			e.ID.Bytes(), e.Kind, e.Severity, idArg(e.FileID), idArg(e.DiskID), e.Detail, ms(e.At))
		return err
	})
}

// A file of someone's private space: neither its name nor the error's text, which carries its path
// (audit V1, 7.5).
const eventCols = `e.id, e.kind, e.severity, e.file_id, e.disk_id,
	CASE WHEN fl.owner_account_id IS NULL THEN e.detail ELSE '' END, e.at, e.acknowledged_at, e.resolved_at,
	f.source_id, CASE WHEN fl.owner_account_id IS NULL THEN coalesce(f.rel_path, '') ELSE '' END, coalesce(d.label, '')`

const eventFrom = ` FROM guardian_events e LEFT JOIN media_files f ON f.id = e.file_id
	LEFT JOIN library_sources fsrc ON fsrc.id = f.source_id LEFT JOIN libraries fl ON fl.id = fsrc.library_id
	LEFT JOIN guardian_disks d ON d.id = e.disk_id `

func scanEvent(r scanner) (guardian.Event, error) {
	var e guardian.Event
	var eid, fid, did, sid []byte
	var at int64
	var ack, res sql.NullInt64
	if err := r.Scan(&eid, &e.Kind, &e.Severity, &fid, &did, &e.Detail, &at, &ack, &res, &sid, &e.RelPath, &e.DiskLabel); err != nil {
		return e, err
	}
	var err error
	if e.ID, err = id.FromBytes(eid); err != nil {
		return e, err
	}
	if e.FileID, err = optID(fid); err != nil {
		return e, err
	}
	if e.DiskID, err = optID(did); err != nil {
		return e, err
	}
	if e.SourceID, err = optID(sid); err != nil {
		return e, err
	}
	e.At = fromMs(at)
	if ack.Valid {
		t := fromMs(ack.Int64)
		e.AcknowledgedAt = &t
	}
	if res.Valid {
		t := fromMs(res.Int64)
		e.ResolvedAt = &t
	}
	return e, nil
}

func (s *Store) events(ctx context.Context, where string, args ...any) ([]guardian.Event, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT `+eventCols+eventFrom+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []guardian.Event
	for rows.Next() {
		e, err := scanEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// OpenEvent returns the unresolved event of a kind about a file or a disk
// (acknowledged or not: the cause is still there).
func (s *Store) OpenEvent(ctx context.Context, kind string, fileID, diskID *id.ID) (guardian.Event, bool, error) {
	list, err := s.events(ctx, `WHERE e.kind = ? AND e.file_id IS ? AND e.disk_id IS ? AND e.resolved_at IS NULL ORDER BY e.at DESC LIMIT 1`,
		kind, idArg(fileID), idArg(diskID))
	if err != nil || len(list) == 0 {
		return guardian.Event{}, false, err
	}
	return list[0], true, nil
}

// Resolve closes the unresolved events of these kinds.
func (s *Store) Resolve(ctx context.Context, kinds []string, fileID, diskID *id.ID, at time.Time) (int, error) {
	if len(kinds) == 0 {
		return 0, nil
	}
	args := []any{ms(at)}
	for _, k := range kinds {
		args = append(args, k)
	}
	args = append(args, idArg(fileID), idArg(diskID))
	var n int64
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		r, err := tx.ExecContext(ctx, `UPDATE guardian_events SET resolved_at = ?
WHERE kind IN (?`+strings.Repeat(", ?", len(kinds)-1)+`) AND file_id IS ? AND disk_id IS ? AND resolved_at IS NULL`, args...)
		if err != nil {
			return err
		}
		n, err = r.RowsAffected()
		return err
	})
	return int(n), err
}

// Acknowledge marks an event as seen; false when there is no such event.
func (s *Store) Acknowledge(ctx context.Context, eventID id.ID, at time.Time) (bool, error) {
	var found bool
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM guardian_events WHERE id = ?`, eventID.Bytes()).Scan(&n); err != nil {
			return err
		}
		found = n > 0
		_, err := tx.ExecContext(ctx, `UPDATE guardian_events SET acknowledged_at = ? WHERE id = ? AND acknowledged_at IS NULL`, ms(at), eventID.Bytes())
		return err
	})
	return found, err
}

// Alerts lists the warnings and critical events neither seen nor resolved.
func (s *Store) Alerts(ctx context.Context, limit int) ([]guardian.Event, error) {
	return s.events(ctx, `WHERE e.severity <> 'info' AND e.acknowledged_at IS NULL AND e.resolved_at IS NULL ORDER BY e.at DESC LIMIT ?`, limit)
}

// RecentEvents lists the latest events of every kind.
func (s *Store) RecentEvents(ctx context.Context, limit int) ([]guardian.Event, error) {
	return s.events(ctx, `ORDER BY e.at DESC, e.id DESC LIMIT ?`, limit)
}

// Disks lists the known disks.
func (s *Store) Disks(ctx context.Context) ([]guardian.DiskRecord, error) {
	return disks(ctx, s.db.Reader())
}

type querier interface {
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
}

func disks(ctx context.Context, q querier) ([]guardian.DiskRecord, error) {
	rows, err := q.QueryContext(ctx, `SELECT id, disk_key, kind, label, server_data, health, first_seen_at, last_seen_at
FROM guardian_disks ORDER BY server_data, label, disk_key`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []guardian.DiskRecord
	for rows.Next() {
		var d guardian.DiskRecord
		var raw []byte
		var health string
		var first, last int64
		if err := rows.Scan(&raw, &d.Key, &d.Kind, &d.Label, &d.ServerData, &health, &first, &last); err != nil {
			return nil, err
		}
		if d.ID, err = id.FromBytes(raw); err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(health), &d.Health); err != nil {
			return nil, fmt.Errorf("guardian store: disk health: %w", err)
		}
		d.FirstSeen, d.LastSeen = fromMs(first), fromMs(last)
		out = append(out, d)
	}
	return out, rows.Err()
}

// SaveDisks records the disks seen now and the links of the sources that
// were located. Links of sources not located (offline) are kept: they say
// what was on a disk that no longer answers. A disk neither seen nor linked
// is forgotten.
func (s *Store) SaveDisks(ctx context.Context, seen []guardian.DiskRecord, links []guardian.SourceLink, online []id.ID, at time.Time) ([]guardian.DiskRecord, error) {
	var out []guardian.DiskRecord
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		ids := map[string]id.ID{}
		for _, d := range seen {
			health, err := json.Marshal(d.Health)
			if err != nil {
				return err
			}
			var raw []byte
			err = tx.QueryRowContext(ctx, `SELECT id FROM guardian_disks WHERE disk_key = ?`, d.Key).Scan(&raw)
			switch {
			case errors.Is(err, sql.ErrNoRows):
				nid := id.New()
				ids[d.Key] = nid
				_, err = tx.ExecContext(ctx, `INSERT INTO guardian_disks (id, disk_key, kind, label, server_data, health, first_seen_at, last_seen_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)`, nid.Bytes(), d.Key, d.Kind, d.Label, d.ServerData, string(health), ms(at), ms(at))
			case err == nil:
				var did id.ID
				if did, err = id.FromBytes(raw); err != nil {
					return err
				}
				ids[d.Key] = did
				_, err = tx.ExecContext(ctx, `UPDATE guardian_disks SET kind = ?, label = ?, server_data = ?, health = ?, last_seen_at = ? WHERE id = ?`,
					d.Kind, d.Label, d.ServerData, string(health), ms(at), did.Bytes())
			}
			if err != nil {
				return fmt.Errorf("guardian store: disk %s: %w", d.Key, err)
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE guardian_disks SET server_data = 0 WHERE last_seen_at < ?`, ms(at)); err != nil {
			return err
		}
		for _, src := range online {
			if _, err := tx.ExecContext(ctx, `DELETE FROM guardian_source_disks WHERE source_id = ?`, src.Bytes()); err != nil {
				return err
			}
		}
		for _, l := range links {
			did, ok := ids[l.DiskKey]
			if !ok {
				continue
			}
			if _, err := tx.ExecContext(ctx, `INSERT INTO guardian_source_disks (source_id, disk_id, redundant, seen_at) VALUES (?, ?, ?, ?)
ON CONFLICT (source_id, disk_id) DO UPDATE SET redundant = excluded.redundant, seen_at = excluded.seen_at`,
				l.SourceID.Bytes(), did.Bytes(), l.Redundant, ms(at)); err != nil {
				return fmt.Errorf("guardian store: link: %w", err)
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM guardian_disks WHERE last_seen_at < ?
AND id NOT IN (SELECT disk_id FROM guardian_source_disks)`, ms(at)); err != nil {
			return err
		}
		var err error
		out, err = disks(ctx, tx)
		return err
	})
	return out, err
}

// Links lists the disks each source depends on.
func (s *Store) Links(ctx context.Context) ([]guardian.SourceLink, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT l.source_id, l.disk_id, d.disk_key, l.redundant
FROM guardian_source_disks l JOIN guardian_disks d ON d.id = l.disk_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []guardian.SourceLink
	for rows.Next() {
		var l guardian.SourceLink
		var sid, did []byte
		if err := rows.Scan(&sid, &did, &l.DiskKey, &l.Redundant); err != nil {
			return nil, err
		}
		if l.SourceID, err = id.FromBytes(sid); err != nil {
			return nil, err
		}
		if l.DiskID, err = id.FromBytes(did); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// LossFiles lists the present files with their version, sum and work.
func (s *Store) LossFiles(ctx context.Context) ([]guardian.LossFile, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `
SELECT f.id, f.source_id, f.size_bytes, f.version_id, c.digest, i.id, i.root_id,
	CASE WHEN l.owner_account_id IS NULL THEN r.title ELSE 'Contenu privé' END,
	CASE WHEN l.owner_account_id IS NULL THEN r.kind ELSE 'private' END,
	CASE WHEN l.owner_account_id IS NULL THEN r.year END
FROM media_files f
JOIN library_sources src ON src.id = f.source_id JOIN libraries l ON l.id = src.library_id
LEFT JOIN file_checksums c ON c.file_id = f.id AND c.state = 'ok'
LEFT JOIN media_versions v ON v.id = f.version_id
LEFT JOIN editions e ON e.id = v.edition_id
LEFT JOIN media_items i ON i.id = e.item_id
LEFT JOIN media_items r ON r.id = i.root_id
WHERE f.presence IN ('present', 'settling')`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []guardian.LossFile
	for rows.Next() {
		var f guardian.LossFile
		var fid, sid, vid, iid, rid []byte
		var title, kind sql.NullString
		var year sql.NullInt64
		if err := rows.Scan(&fid, &sid, &f.Size, &vid, &f.Digest, &iid, &rid, &title, &kind, &year); err != nil {
			return nil, err
		}
		if f.FileID, err = id.FromBytes(fid); err != nil {
			return nil, err
		}
		if f.SourceID, err = id.FromBytes(sid); err != nil {
			return nil, err
		}
		if f.VersionID, err = optID(vid); err != nil {
			return nil, err
		}
		if f.ItemID, err = optID(iid); err != nil {
			return nil, err
		}
		if f.RootID, err = optID(rid); err != nil {
			return nil, err
		}
		f.RootTitle, f.RootKind = title.String, kind.String
		if year.Valid {
			y := int(year.Int64)
			f.RootYear = &y
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
