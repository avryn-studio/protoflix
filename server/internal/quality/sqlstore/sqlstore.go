// Package sqlstore implements quality.Store on the embedded SQLite database.
package sqlstore

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/quality"
	"protoflix/server/internal/sqlitedb"
)

// Store is the SQLite store.
type Store struct{ db *sqlitedb.DB }

// New returns a store on db.
func New(db *sqlitedb.DB) *Store { return &Store{db: db} }

var _ quality.Store = (*Store)(nil)

func ms(t time.Time) int64 { return t.UnixMilli() }

func optTime(v sql.NullInt64) *time.Time {
	if !v.Valid || v.Int64 == 0 {
		return nil
	}
	t := time.UnixMilli(v.Int64).UTC()
	return &t
}

// The files that may be examined: the libraries' films, series and family
// videos, on this server's disks. Never a private space, nor an extra.
const (
	from = `
FROM media_files f
JOIN library_sources src ON src.id = f.source_id
JOIN libraries l ON l.id = src.library_id
JOIN media_analyses a ON a.file_id = f.id
LEFT JOIN quality_files q ON q.file_id = f.id`
	allowed = `f.presence = 'present' AND src.root_path NOT LIKE 'federation:%' AND l.owner_account_id IS NULL
	AND l.kind IN ('movies', 'series', 'personal') AND f.identify_state <> 'extra'`
	reachable = allowed + ` AND src.state = 'online' AND f.analysis_version > 0`
	playable  = `a.status = 'ok' AND a.duration_ms > 0 AND EXISTS (SELECT 1 FROM media_streams v WHERE v.file_id = f.id AND v.kind = 'video')`
	fileCols  = `f.id, src.root_path, f.rel_path, f.size_bytes, f.mtime, l.kind = 'personal', a.status = 'unreadable', a.error, a.analyzed_at, a.duration_ms,
	coalesce(q.read_at IS NOT NULL AND q.read_size = f.size_bytes AND q.read_mtime = f.mtime, 0)`
)

type scanner interface{ Scan(dest ...any) error }

func scanFile(r scanner, more ...any) (quality.File, error) {
	var (
		f   quality.File
		fid []byte
		dur int64
	)
	if err := r.Scan(append([]any{&fid, &f.Root, &f.RelPath, &f.Size, &f.MTimeMs, &f.Personal, &f.Unreadable, &f.Error, &f.AnalyzedAt, &dur, &f.ReadSame}, more...)...); err != nil {
		return f, err
	}
	f.Duration = time.Duration(dur) * time.Millisecond
	var err error
	f.ID, err = id.FromBytes(fid)
	return f, err
}

func (s *Store) files(ctx context.Context, query string, args ...any) ([]quality.File, error) {
	rows, err := s.db.Reader().QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []quality.File
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	return out, s.streams(ctx, len(out), func(i int) *quality.File { return &out[i] })
}

// streams fills the streams of n files, some hundreds per query.
func (s *Store) streams(ctx context.Context, n int, file func(int) *quality.File) error {
	const each = 500
	for i := 0; i < n; i += each {
		some := make(map[id.ID][]*quality.File, each)
		ids := make([]string, 0, each)
		for k := i; k < min(n, i+each); k++ {
			f := file(k)
			some[f.ID] = append(some[f.ID], f)
			ids = append(ids, hex.EncodeToString(f.ID.Bytes()))
		}
		if err := s.streamsOf(ctx, ids, some); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) streamsOf(ctx context.Context, ids []string, files map[id.ID][]*quality.File) error {
	list, err := json.Marshal(ids)
	if err != nil {
		return err
	}
	rows, err := s.db.Reader().QueryContext(ctx, `
SELECT file_id, stream_index, kind, codec, width, height, hdr NOT IN ('', 'none'), interlaced, language, title, is_default, is_forced
FROM media_streams WHERE file_id IN (SELECT unhex(value) FROM json_each(?)) AND kind IN ('video', 'audio', 'subtitle')
ORDER BY file_id, stream_index`, string(list))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var v quality.Stream
		var fid []byte
		if err := rows.Scan(&fid, &v.Index, &v.Kind, &v.Codec, &v.Width, &v.Height, &v.HDR, &v.Interlaced, &v.Language, &v.Title, &v.Default, &v.Forced); err != nil {
			return err
		}
		file, err := id.FromBytes(fid)
		if err != nil {
			return err
		}
		for _, f := range files[file] {
			f.Streams = append(f.Streams, v)
		}
	}
	return rows.Err()
}

// FactsDue lists the files analysed since their labels were last checked.
func (s *Store) FactsDue(ctx context.Context, version, limit int) ([]quality.File, error) {
	return s.files(ctx, `SELECT `+fileCols+from+`
WHERE `+reachable+` AND (q.file_id IS NULL OR q.facts_version <> ? OR q.facts_at <> a.analyzed_at) LIMIT ?`, version, limit)
}

// SamplesDue lists the files whose excerpts were not read since they changed,
// the last arrived first.
func (s *Store) SamplesDue(ctx context.Context, version, limit int) ([]quality.File, error) {
	return s.files(ctx, `SELECT `+fileCols+from+`
WHERE `+reachable+` AND `+playable+` AND (q.file_id IS NULL OR q.samples_version <> ? OR q.samples_size <> f.size_bytes OR q.samples_mtime <> f.mtime)
ORDER BY f.first_seen_at DESC, f.id LIMIT ?`, version, limit)
}

// File is one of the files that may be read.
func (s *Store) File(ctx context.Context, file id.ID) (quality.File, bool, error) {
	l, err := s.files(ctx, `SELECT `+fileCols+from+` WHERE f.id = ? AND `+reachable+` AND `+playable, file.Bytes())
	if err != nil || len(l) == 0 {
		return quality.File{}, false, err
	}
	return l[0], true, nil
}

// save replaces the findings of these kinds about a file. One that is still
// there keeps its date, and stays ignored while what it is about is the same.
func save(ctx context.Context, tx *sql.Tx, file id.ID, kinds []quality.Kind, found []quality.Finding, at time.Time) error {
	keep := map[string]bool{}
	for _, f := range found {
		if err := put(ctx, tx, f, at); err != nil {
			return err
		}
		keep[string(f.Kind)+"\x00"+f.Subject] = true
	}
	for _, k := range kinds {
		subjects, err := column(ctx, tx, `SELECT subject FROM quality_findings WHERE file_id = ? AND kind = ?`, file.Bytes(), string(k))
		if err != nil {
			return err
		}
		for _, v := range subjects {
			if keep[string(k)+"\x00"+v] {
				continue
			}
			if _, err := tx.ExecContext(ctx, `DELETE FROM quality_findings WHERE file_id = ? AND kind = ? AND subject = ?`, file.Bytes(), string(k), v); err != nil {
				return err
			}
		}
	}
	return nil
}

func column(ctx context.Context, tx *sql.Tx, query string, args ...any) ([]string, error) {
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

func put(ctx context.Context, tx *sql.Tx, f quality.Finding, at time.Time) error {
	e, err := json.Marshal(f.Evidence)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `
INSERT INTO quality_findings (id, file_id, kind, subject, certainty, evidence, signature, found_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (file_id, kind, subject) DO UPDATE SET certainty = excluded.certainty, evidence = excluded.evidence, signature = excluded.signature,
	found_at = CASE WHEN signature = excluded.signature THEN found_at ELSE excluded.found_at END,
	ignored_at = CASE WHEN signature = excluded.signature THEN ignored_at END`,
		id.New().Bytes(), f.FileID.Bytes(), string(f.Kind), f.Subject, string(f.Certainty), string(e), f.Signature, ms(at))
	if err != nil {
		return fmt.Errorf("quality store: finding: %w", err)
	}
	return nil
}

// SaveFacts saves what the analysis told. What was found in the file before it
// changed goes away.
func (s *Store) SaveFacts(ctx context.Context, f quality.File, found []quality.Finding, version int, at time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if ok, err := exists(ctx, tx, f.ID); err != nil || !ok {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM quality_findings WHERE file_id = ? AND kind <> 'duplicate' AND signature <> ?`, f.ID.Bytes(), f.Signature()); err != nil {
			return err
		}
		if err := save(ctx, tx, f.ID, quality.FactKinds(), found, at); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO quality_files (file_id, facts_version, facts_at) VALUES (?, ?, ?)
ON CONFLICT (file_id) DO UPDATE SET facts_version = excluded.facts_version, facts_at = excluded.facts_at`, f.ID.Bytes(), version, f.AnalyzedAt)
		return err
	})
}

// exists: the file may have been forgotten while it was read.
func exists(ctx context.Context, tx *sql.Tx, file id.ID) (bool, error) {
	var ok bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS (SELECT 1 FROM media_files WHERE id = ?)`, file.Bytes()).Scan(&ok)
	return ok, err
}

// SaveSamples saves what the excerpts told.
func (s *Store) SaveSamples(ctx context.Context, f quality.File, kinds []quality.Kind, found []quality.Finding, version int, at time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if ok, err := exists(ctx, tx, f.ID); err != nil || !ok {
			return err
		}
		if err := save(ctx, tx, f.ID, kinds, found, at); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO quality_files (file_id, samples_version, samples_at, samples_size, samples_mtime) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (file_id) DO UPDATE SET samples_version = excluded.samples_version, samples_at = excluded.samples_at,
	samples_size = excluded.samples_size, samples_mtime = excluded.samples_mtime`, f.ID.Bytes(), version, ms(at), f.Size, f.MTimeMs)
		return err
	})
}

// The title a file belongs to: i, or for an episode its season p and series r.
const titles = `
LEFT JOIN media_versions v ON v.id = f.version_id
LEFT JOIN editions e ON e.id = v.edition_id
LEFT JOIN media_items i ON i.id = e.item_id
LEFT JOIN media_items p ON p.id = i.parent_id
LEFT JOIN media_items r ON r.id = i.root_id`

// Copies lists the files of the titles that have several. The same film in two
// libraries is one title when TMDB says so.
func (s *Store) Copies(ctx context.Context) ([]quality.Copy, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `
WITH linked AS (
	SELECT f.id AS file_id, CASE
		WHEN x.external_id IS NULL THEN 'item:' || lower(hex(i.id))
		WHEN i.kind = 'movie' THEN 'movie:' || x.external_id
		ELSE 'series:' || x.external_id || ':' || p.index_number || ':' || i.index_number END AS work`+from+titles+`
	LEFT JOIN external_ids x ON x.item_id = r.id AND x.provider = 'tmdb'
	WHERE `+allowed+` AND f.analysis_version > 0 AND i.kind IN ('movie', 'episode')
), several AS (SELECT work FROM linked GROUP BY work HAVING count(*) > 1)
SELECT `+fileCols+`, k.work, v.id, e.label, l.name,
	CASE WHEN c.state = 'ok' AND c.size_bytes = f.size_bytes AND c.mtime_ns / 1000000 = f.mtime THEN c.digest END`+from+titles+`
JOIN linked k ON k.file_id = f.id
LEFT JOIN file_checksums c ON c.file_id = f.id
WHERE k.work IN (SELECT work FROM several)
ORDER BY k.work, f.id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []quality.Copy
	for rows.Next() {
		var (
			c   quality.Copy
			ver []byte
		)
		if c.File, err = scanFile(rows, &c.Work, &ver, &c.Edition, &c.Library, &c.Sum); err != nil {
			return nil, err
		}
		if c.Version, err = id.FromBytes(ver); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return nil, err
	}
	return out, s.streams(ctx, len(out), func(i int) *quality.File { return &out[i].File })
}

// SaveDuplicates replaces the duplicates found.
func (s *Store) SaveDuplicates(ctx context.Context, found []quality.Finding, at time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		keep := map[string]bool{}
		for _, f := range found {
			if ok, err := exists(ctx, tx, f.FileID); err != nil {
				return err
			} else if !ok {
				continue
			}
			if err := put(ctx, tx, f, at); err != nil {
				return err
			}
			keep[f.Signature+f.Subject] = true
		}
		rows, err := column(ctx, tx, `SELECT hex(id) || signature || subject FROM quality_findings WHERE kind = 'duplicate'`)
		if err != nil {
			return err
		}
		for _, v := range rows {
			if keep[v[32:]] {
				continue
			}
			// By its id: looking for the pair would read every duplicate again for each one gone.
			if _, err := tx.ExecContext(ctx, `DELETE FROM quality_findings WHERE id = unhex(?)`, v[:32]); err != nil {
				return err
			}
		}
		return nil
	})
}

// AskRead notes that a whole file is to be read.
func (s *Store) AskRead(ctx context.Context, file id.ID, job string, at time.Time) error {
	return s.exec(ctx, `INSERT INTO quality_files (file_id, read_job, read_asked_at) VALUES (?, ?, ?)
ON CONFLICT (file_id) DO UPDATE SET read_job = excluded.read_job, read_asked_at = coalesce(read_asked_at, excluded.read_asked_at)`, file.Bytes(), job, ms(at))
}

// ForgetRead: nothing waits to be read any more.
func (s *Store) ForgetRead(ctx context.Context, file id.ID) error {
	return s.exec(ctx, `UPDATE quality_files SET read_asked_at = NULL, read_job = '' WHERE file_id = ?`, file.Bytes())
}

// SaveRead saves what the whole file told.
func (s *Store) SaveRead(ctx context.Context, f quality.File, errs int, found []quality.Finding, at time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if ok, err := exists(ctx, tx, f.ID); err != nil || !ok {
			return err
		}
		if err := save(ctx, tx, f.ID, quality.ReadKinds(), found, at); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO quality_files (file_id, read_at, read_size, read_mtime, read_errors) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (file_id) DO UPDATE SET read_asked_at = NULL, read_job = '', read_at = excluded.read_at, read_size = excluded.read_size,
	read_mtime = excluded.read_mtime, read_errors = excluded.read_errors`, f.ID.Bytes(), ms(at), f.Size, f.MTimeMs, errs)
		return err
	})
}

func (s *Store) exec(ctx context.Context, query string, args ...any) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, query, args...)
		return err
	})
}

// Counts sums up the checks.
func (s *Store) Counts(ctx context.Context, version int) (quality.Counts, error) {
	c := quality.Counts{Open: map[quality.Kind]int{}, Ignored: map[quality.Kind]int{}}
	var last sql.NullInt64
	err := s.db.Reader().QueryRowContext(ctx, `
SELECT count(*), coalesce(sum(a.status = 'unreadable' OR (q.samples_version = ? AND q.samples_size = f.size_bytes AND q.samples_mtime = f.mtime)), 0), max(q.samples_at)`+
		from+` WHERE `+allowed+` AND (a.status = 'unreadable' OR `+playable+`)`, version).Scan(&c.Files, &c.Checked, &last)
	if err != nil {
		return c, err
	}
	c.LastAt = optTime(last)
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT d.kind, d.ignored_at IS NOT NULL, count(*) FROM quality_findings d JOIN media_files f ON f.id = d.file_id
JOIN library_sources src ON src.id = f.source_id JOIN libraries l ON l.id = src.library_id WHERE `+allowed+` GROUP BY 1, 2`)
	if err != nil {
		return c, err
	}
	defer rows.Close()
	for rows.Next() {
		var (
			k       quality.Kind
			ignored bool
			n       int
		)
		if err := rows.Scan(&k, &ignored, &n); err != nil {
			return c, err
		}
		if ignored {
			c.Ignored[k] = n
		} else {
			c.Open[k] = n
		}
	}
	return c, rows.Err()
}

const viewCols = `f.id, l.id, l.name, f.rel_path, f.size_bytes, coalesce(r.title, ''), r.year, CASE WHEN i.kind = 'episode' THEN p.index_number END,
	CASE WHEN i.kind = 'episode' THEN i.index_number END, i.id, q.samples_at, q.read_asked_at IS NOT NULL,
	CASE WHEN q.read_size = f.size_bytes AND q.read_mtime = f.mtime THEN q.read_at END, coalesce(q.read_errors, 0),
	CASE WHEN q.read_asked_at IS NOT NULL THEN q.read_job ELSE '' END`

func scanView(r scanner, more ...any) (quality.FileView, error) {
	var (
		v                     quality.FileView
		fid, lid, item        []byte
		year, season, episode sql.NullInt64
		checked, read         sql.NullInt64
		asked                 sql.NullBool
	)
	if err := r.Scan(append([]any{&fid, &lid, &v.Library, &v.RelPath, &v.Size, &v.Title, &year, &season, &episode, &item, &checked, &asked, &read, &v.ReadErrors, &v.Job}, more...)...); err != nil {
		return v, err
	}
	for _, x := range []struct {
		b   []byte
		p   id.Prefix
		out *string
	}{{fid, id.File, &v.ID}, {lid, id.Library, &v.LibraryID}, {item, id.Item, &v.ItemID}} {
		if x.b == nil {
			continue
		}
		u, err := id.FromBytes(x.b)
		if err != nil {
			return v, err
		}
		*x.out = id.Encode(x.p, u)
	}
	v.Year, v.Season, v.Episode = optInt(year), optInt(season), optInt(episode)
	v.CheckedAt, v.ReadAt, v.ReadAsked = optTime(checked), optTime(read), asked.Bool
	if v.ReadAt == nil {
		v.ReadErrors = 0
	}
	return v, nil
}

func optInt(v sql.NullInt64) *int {
	if !v.Valid {
		return nil
	}
	n := int(v.Int64)
	return &n
}

// Findings lists the findings, the most serious kinds first.
func (s *Store) Findings(ctx context.Context, kind quality.Kind, ignored bool, limit int) ([]quality.FindingView, error) {
	order := "CASE d.kind"
	for i, k := range quality.Kinds {
		order += fmt.Sprintf(" WHEN '%s' THEN %d", k, i)
	}
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT `+viewCols+`, d.id, d.kind, d.certainty, d.evidence, d.found_at, d.ignored_at`+from+titles+`
JOIN quality_findings d ON d.file_id = f.id
WHERE `+allowed+` AND (?1 = '' OR d.kind = ?1) AND (d.ignored_at IS NOT NULL) = ?2
ORDER BY `+order+` END, d.found_at DESC, f.rel_path, d.subject LIMIT ?3`, string(kind), ignored, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []quality.FindingView{}
	for rows.Next() {
		var (
			d       quality.FindingView
			fid     []byte
			e       string
			at      int64
			setAway sql.NullInt64
		)
		if d.File, err = scanView(rows, &fid, &d.Kind, &d.Certainty, &e, &at, &setAway); err != nil {
			return nil, err
		}
		u, err := id.FromBytes(fid)
		if err != nil {
			return nil, err
		}
		if err := json.Unmarshal([]byte(e), &d.Evidence); err != nil {
			return nil, err
		}
		d.ID, d.FoundAt, d.IgnoredAt = id.Encode(id.QualityFinding, u), time.UnixMilli(at).UTC(), optTime(setAway)
		out = append(out, d)
	}
	return out, rows.Err()
}

// SetIgnored sets a finding aside (nil: brings it back).
func (s *Store) SetIgnored(ctx context.Context, finding id.ID, at *time.Time) (bool, error) {
	var v any
	if at != nil {
		v = ms(*at)
	}
	ok := false
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		r, err := tx.ExecContext(ctx, `UPDATE quality_findings SET ignored_at = ? WHERE id = ?`, v, finding.Bytes())
		if err != nil {
			return err
		}
		n, err := r.RowsAffected()
		ok = n > 0
		return err
	})
	return ok, err
}

// Files looks files up by title or path.
func (s *Store) Files(ctx context.Context, query string, limit int) ([]quality.FileView, error) {
	like := "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(query) + "%"
	return s.views(ctx, ` WHERE `+reachable+` AND `+playable+` AND (r.title LIKE ?1 ESCAPE '\' OR f.rel_path LIKE ?1 ESCAPE '\')
ORDER BY r.sort_title, p.index_number, i.index_number, f.rel_path LIMIT ?2`, like, limit)
}

// Reads lists the files waiting to be read whole.
func (s *Store) Reads(ctx context.Context) ([]quality.FileView, error) {
	return s.views(ctx, ` WHERE `+allowed+` AND q.read_asked_at IS NOT NULL ORDER BY q.read_asked_at LIMIT 100`)
}

func (s *Store) views(ctx context.Context, where string, args ...any) ([]quality.FileView, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT `+viewCols+from+titles+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []quality.FileView{}
	for rows.Next() {
		v, err := scanView(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Purge forgets everything.
func (s *Store) Purge(ctx context.Context) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM quality_findings`); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM quality_files`)
		return err
	})
}
