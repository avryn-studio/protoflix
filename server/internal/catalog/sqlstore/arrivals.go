package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/platform/id"
)

// Files still downloading, already in the catalogue (ADR 0048). Plain SQL:
// these queries are few and only here.

// DeclareArrival records a download's file as arriving: a media_files row,
// "settling", at its .part path, and its media_arrivals row. Declared again
// (a retry, a restart), it returns the same file.
func (s *Store) DeclareArrival(ctx context.Context, a catalog.Arrival, now time.Time) (id.ID, error) {
	if a.Name == "" || a.Total <= 0 || a.RelPath == "" {
		return id.ID{}, errors.New("catalog store: arrival without name, size or path")
	}
	ms := now.UnixMilli()
	var fileID id.ID
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var raw []byte
		switch err := tx.QueryRowContext(ctx, `SELECT file_id FROM media_arrivals WHERE download_id = ?`, a.DownloadID.Bytes()).Scan(&raw); {
		case err == nil:
			var e error
			fileID, e = id.FromBytes(raw)
			return e
		case !errors.Is(err, sql.ErrNoRows):
			return err
		}
		fileID = id.New()
		// Its size is the download's whole size, its time the declaration's:
		// the analysis saves only if neither moved, and they do not until the end.
		if _, err := tx.ExecContext(ctx, `INSERT INTO media_files (id, source_id, rel_path, size_bytes, mtime, quick_fingerprint,
    presence, presence_since, missed_scans, first_seen_at, last_seen_at, created_at, updated_at)
VALUES (?, ?, ?, ?, ?, NULL, 'settling', ?, 0, ?, ?, ?, ?)`,
			fileID.Bytes(), a.SourceID.Bytes(), a.RelPath, a.Total, ms, ms, ms, ms, ms, ms); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO media_arrivals (file_id, download_id, name, tmdb_id, bytes_total, bytes_done, rate_bps, state, updated_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			fileID.Bytes(), a.DownloadID.Bytes(), trimName(a.Name), max(a.TMDB, 0), a.Total, min(max(a.Done, 0), a.Total), max(a.RateBps, 0), arrivalState(a.Paused), ms)
		return err
	})
	return fileID, err
}

func trimName(s string) string {
	if len(s) <= 255 {
		return s
	}
	cut := 255
	for cut > 0 && !utf8Start(s[cut]) {
		cut--
	}
	return s[:cut]
}

func utf8Start(b byte) bool { return b&0xC0 != 0x80 }

func arrivalState(paused bool) string {
	if paused {
		return "paused"
	}
	return "running"
}

// UpdateArrival records how far a download has come. No row: nothing (the
// download was never declared, or has ended).
func (s *Store) UpdateArrival(ctx context.Context, downloadID id.ID, done, rateBps int64, paused bool, now time.Time) error {
	_, err := s.db.Writer().ExecContext(ctx, `UPDATE media_arrivals SET bytes_done = min(max(?, 0), bytes_total), rate_bps = max(?, 0),
    state = ?, updated_at = ? WHERE download_id = ?`, done, rateBps, arrivalState(paused), now.UnixMilli(), downloadID.Bytes())
	return err
}

// FinishArrival moves a download's file row to where the file now is, whole,
// and forgets the arrival: the same file, its links, progress and history
// kept. Its analysis is done again on the whole file. ok is false when it
// was never declared. A row already at that place (put there by hand) wins:
// the arriving row is retired, and the scan takes the file as it would have.
// So too when the file ends in another library than the one it arrived in.
func (s *Store) FinishArrival(ctx context.Context, downloadID, sourceID id.ID, relPath string, size, mtimeMs int64, now time.Time) (fileID id.ID, ok bool, err error) {
	ms := now.UnixMilli()
	err = s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var raw []byte
		switch err := tx.QueryRowContext(ctx, `SELECT file_id FROM media_arrivals WHERE download_id = ?`, downloadID.Bytes()).Scan(&raw); {
		case errors.Is(err, sql.ErrNoRows):
			return nil
		case err != nil:
			return err
		}
		f, err := id.FromBytes(raw)
		if err != nil {
			return err
		}
		fileID, ok = f, true
		if _, err := tx.ExecContext(ctx, `DELETE FROM media_arrivals WHERE file_id = ?`, raw); err != nil {
			return err
		}
		var taken int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM media_files WHERE source_id = ? AND rel_path = ? AND presence <> 'deleted' AND id <> ?`,
			sourceID.Bytes(), relPath, raw).Scan(&taken); err != nil {
			return err
		}
		// Filed in another library than the one it arrived in (a film's
		// folder, an episode at the end): its work there is not its work
		// here. The scan takes it anew, identified as that library reads it.
		var moved int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM media_files f JOIN library_sources a ON a.id = f.source_id
    JOIN library_sources b ON b.id = ? WHERE f.id = ? AND a.library_id <> b.library_id`, sourceID.Bytes(), raw).Scan(&moved); err != nil {
			return err
		}
		if taken > 0 || moved > 0 {
			ok = false
			_, err := tx.ExecContext(ctx, `UPDATE media_files SET presence = 'deleted', presence_since = ?, updated_at = ? WHERE id = ?`, ms, ms, raw)
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE media_files SET source_id = ?, rel_path = ?, size_bytes = ?, mtime = ?, presence = 'present',
    presence_since = ?, missed_scans = 0, last_seen_at = ?, analysis_version = 0, updated_at = ? WHERE id = ?`,
			sourceID.Bytes(), relPath, size, mtimeMs, ms, ms, ms, raw)
		return err
	})
	return fileID, ok, err
}

// WithdrawArrival retires a download's file that will not arrive (failed,
// removed): its row is deleted as a vanished file would be, and the work goes
// with it if it has no other file.
func (s *Store) WithdrawArrival(ctx context.Context, downloadID id.ID, now time.Time) error {
	ms := now.UnixMilli()
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var raw []byte
		switch err := tx.QueryRowContext(ctx, `SELECT file_id FROM media_arrivals WHERE download_id = ?`, downloadID.Bytes()).Scan(&raw); {
		case errors.Is(err, sql.ErrNoRows):
			return nil
		case err != nil:
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM media_arrivals WHERE file_id = ?`, raw); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE media_files SET presence = 'deleted', presence_since = ?, updated_at = ? WHERE id = ?`, ms, ms, raw)
		return err
	})
}

// Arrivals of files, by file: those still arriving among ids.
func (s *Store) Arrivals(ctx context.Context, ids []id.ID) (map[id.ID]catalog.Arrival, error) {
	out := map[id.ID]catalog.Arrival{}
	if len(ids) == 0 {
		return out, nil
	}
	args := make([]any, len(ids))
	for i, f := range ids {
		args[i] = f.Bytes()
	}
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT a.file_id, a.download_id, f.source_id, f.rel_path, a.name, a.tmdb_id,
    a.bytes_total, a.bytes_done, a.rate_bps, a.state, a.updated_at
FROM media_arrivals a JOIN media_files f ON f.id = a.file_id WHERE a.file_id IN (?`+strings.Repeat(", ?", len(ids)-1)+`)`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var fid, did, sid []byte
		var a catalog.Arrival
		var state string
		var at int64
		if err := rows.Scan(&fid, &did, &sid, &a.RelPath, &a.Name, &a.TMDB, &a.Total, &a.Done, &a.RateBps, &state, &at); err != nil {
			return nil, err
		}
		if a.FileID, err = id.FromBytes(fid); err != nil {
			return nil, err
		}
		if a.DownloadID, err = id.FromBytes(did); err != nil {
			return nil, err
		}
		if a.SourceID, err = id.FromBytes(sid); err != nil {
			return nil, err
		}
		a.Paused, a.UpdatedAt = state == "paused", time.UnixMilli(at).UTC()
		out[a.FileID] = a
	}
	return out, rows.Err()
}

// Arrival of one file; ok is false when it is not arriving.
func (s *Store) Arrival(ctx context.Context, fileID id.ID) (catalog.Arrival, bool, error) {
	m, err := s.Arrivals(ctx, []id.ID{fileID})
	if err != nil {
		return catalog.Arrival{}, false, err
	}
	a, ok := m[fileID]
	return a, ok, nil
}

// WorkToIdentify is the work a download's file was taken for, when it waits
// to be identified (the review queue's: ambiguous, or a film or a series the
// provider did not find). The file is found as it arrives (by its download),
// or filed at rel in one of the library's sources. ok is false otherwise.
func (s *Store) WorkToIdentify(ctx context.Context, downloadID, libraryID id.ID, rel string) (itemID id.ID, title string, ok bool, err error) {
	var raw []byte
	err = s.db.Reader().QueryRowContext(ctx, `SELECT r.id, r.title FROM media_files f
    JOIN media_versions v ON v.id = f.version_id
    JOIN editions e ON e.id = v.edition_id
    JOIN media_items i ON i.id = e.item_id
    JOIN media_items r ON r.id = i.root_id
WHERE f.presence <> 'deleted'
  AND (f.id IN (SELECT file_id FROM media_arrivals WHERE download_id = ?)
       OR (? <> '' AND f.rel_path = ? AND f.source_id IN (SELECT id FROM library_sources WHERE library_id = ?)))
  AND (r.match_state = 'pending_review'
       OR (r.match_state = 'unmatched' AND r.kind IN ('movie', 'series') AND r.provider_checked_at IS NOT NULL))
LIMIT 1`, downloadID.Bytes(), rel, rel, libraryID.Bytes()).Scan(&raw, &title)
	if errors.Is(err, sql.ErrNoRows) {
		return id.ID{}, "", false, nil
	}
	if err != nil {
		return id.ID{}, "", false, err
	}
	itemID, err = id.FromBytes(raw)
	return itemID, title, err == nil, err
}

// WorkOfDownload is the work a download's file became in the catalogue (the
// series of an episode, the album of a track), found as WorkToIdentify finds
// it, with its best picture for a wide card: a backdrop without text first,
// then a still, a poster, a thumb. ok is false while the file is not in the
// catalogue; art is nil when the work has no picture yet. gone: the file has
// left its folder since (the scan marked it missing, then deleted).
func (s *Store) WorkOfDownload(ctx context.Context, downloadID, libraryID id.ID, rel string) (itemID id.ID, kind, title string, art *id.ID, gone, ok bool, err error) {
	var raw, rawArt []byte
	err = s.db.Reader().QueryRowContext(ctx, `SELECT r.id, r.kind, r.title, f.presence IN ('missing', 'deleted'),
    (SELECT a.id FROM artwork_assets a WHERE a.item_id = r.id AND a.kind <> 'logo'
     ORDER BY CASE a.kind WHEN 'backdrop' THEN 0 WHEN 'still' THEN 1 WHEN 'poster' THEN 2 ELSE 3 END, a.language <> '' LIMIT 1)
FROM media_files f
    JOIN media_versions v ON v.id = f.version_id
    JOIN editions e ON e.id = v.edition_id
    JOIN media_items i ON i.id = e.item_id
    JOIN media_items r ON r.id = i.root_id
WHERE (f.id IN (SELECT file_id FROM media_arrivals WHERE download_id = ?)
       OR (? <> '' AND f.rel_path = ? AND f.source_id IN (SELECT id FROM library_sources WHERE library_id = ?)))
ORDER BY f.presence IN ('missing', 'deleted'), f.presence = 'deleted'
LIMIT 1`, downloadID.Bytes(), rel, rel, libraryID.Bytes()).Scan(&raw, &kind, &title, &gone, &rawArt)
	if errors.Is(err, sql.ErrNoRows) {
		return id.ID{}, "", "", nil, false, false, nil
	}
	if err != nil {
		return id.ID{}, "", "", nil, false, false, err
	}
	if itemID, err = id.FromBytes(raw); err != nil {
		return id.ID{}, "", "", nil, false, false, err
	}
	if rawArt != nil {
		a, err := id.FromBytes(rawArt)
		if err != nil {
			return id.ID{}, "", "", nil, false, false, err
		}
		art = &a
	}
	return itemID, kind, title, art, gone, true, nil
}
