// Package sqlstore keeps the books in SQLite.
package sqlstore

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"path"
	"strings"
	"time"

	"protoflix/server/internal/books"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
)

// Store implements books.Store.
type Store struct{ db *sqlitedb.DB }

// New returns a Store.
func New(db *sqlitedb.DB) *Store { return &Store{db: db} }

var _ books.Store = (*Store)(nil)

// claimed keeps a book out of the video analysis, whose version stays far below. A
// changed file goes back to 0 (scanner.sql), which is how it is read again.
const claimed = math.MaxInt32

const isBook = `(lower(rel_path) LIKE '%.epub' OR lower(rel_path) LIKE '%.pdf')`

// Claim takes the books of a source.
func (s *Store) Claim(ctx context.Context, source id.ID, version int, now time.Time) (int, error) {
	var n int
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `INSERT INTO book_files (file_id, format)
SELECT id, CASE WHEN lower(rel_path) LIKE '%.epub' THEN 'epub' ELSE 'pdf' END FROM media_files WHERE source_id = ? AND presence <> 'deleted' AND `+isBook+`
ON CONFLICT (file_id) DO UPDATE SET state = 'pending', format = excluded.format
WHERE parser_version <> ? OR format <> excluded.format OR (SELECT f.analysis_version FROM media_files f WHERE f.id = book_files.file_id) = 0`,
			source.Bytes(), version); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE media_files SET identify_state = 'linked', analysis_version = ?, updated_at = ?
WHERE source_id = ? AND presence <> 'deleted' AND (analysis_version <> ? OR identify_state <> 'linked') AND `+isBook, claimed, now.UnixMilli(), source.Bytes(), claimed); err != nil {
			return err
		}
		return tx.QueryRowContext(ctx, `SELECT count(*) FROM book_files b JOIN media_files f ON f.id = b.file_id
WHERE f.source_id = ? AND f.presence = 'present' AND b.state = 'pending'`, source.Bytes()).Scan(&n)
	})
	return n, err
}

const fileColumns = `f.id, bf.book_id, src.library_id, bf.format, bf.state, bf.problem, f.size_bytes, f.mtime, bf.pages, bf.outline, bf.cover_at, f.rel_path, src.root_path, f.presence`

const fileTables = `book_files bf JOIN media_files f ON f.id = bf.file_id JOIN library_sources src ON src.id = f.source_id`

func scanFile(sc interface{ Scan(...any) error }) (books.File, error) {
	var f books.File
	var fid, book, lib []byte
	var mtime int64
	var outline string
	var cover sql.NullInt64
	err := sc.Scan(&fid, &book, &lib, &f.Format, &f.State, &f.Problem, &f.Size, &mtime, &f.Pages, &outline, &cover, &f.RelPath, &f.Root, &f.Presence)
	if err != nil {
		return f, err
	}
	f.ID, _ = id.FromBytes(fid)
	f.Library, _ = id.FromBytes(lib)
	if book != nil {
		f.Book, _ = id.FromBytes(book)
	}
	f.ModTime, f.CoverAt = time.UnixMilli(mtime).UTC(), cover.Int64
	return f, json.Unmarshal([]byte(outline), &f.Outline)
}

func (s *Store) files(ctx context.Context, where string, args ...any) ([]books.File, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT `+fileColumns+` FROM `+fileTables+` WHERE `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []books.File
	for rows.Next() {
		f, err := scanFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}

// PendingFiles lists files to read.
func (s *Store) PendingFiles(ctx context.Context, source, after id.ID, limit int) ([]books.File, error) {
	return s.files(ctx, `f.source_id = ? AND f.id > ? AND bf.state = 'pending' AND f.presence = 'present' ORDER BY f.id LIMIT ?`, source.Bytes(), after.Bytes(), limit)
}

// FilesOf reads the files of a book still there.
func (s *Store) FilesOf(ctx context.Context, book id.ID) ([]books.File, error) {
	return s.files(ctx, `bf.book_id = ? AND f.presence <> 'deleted' ORDER BY bf.format, f.rel_path`, book.Bytes())
}

// SaveFile records what was read of a file.
func (s *Store) SaveFile(ctx context.Context, f books.File, version int) error {
	return s.write(ctx, `UPDATE book_files SET book_id = ?, state = ?, problem = ?, pages = ?, outline = ?, cover_at = ?, parser_version = ? WHERE file_id = ?`,
		nullID(&f.Book), f.State, f.Problem, f.Pages, books.EncodeOutline(f.Outline), sql.NullInt64{Int64: f.CoverAt, Valid: f.CoverAt > 0}, version, f.ID.Bytes())
}

func nullID(x *id.ID) any {
	if x == nil || *x == id.Nil {
		return nil
	}
	return x.Bytes()
}

func (s *Store) write(ctx context.Context, q string, args ...any) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, q, args...)
		return err
	})
}

func (s *Store) findBook(ctx context.Context, q string, args ...any) (id.ID, error) {
	var b []byte
	err := s.db.Reader().QueryRowContext(ctx, q, args...).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return id.Nil, books.ErrNotFound
	}
	if err != nil {
		return id.Nil, err
	}
	return id.FromBytes(b)
}

// BookBeside finds the book of « same/name.pdf » for « same/name.epub ».
func (s *Store) BookBeside(ctx context.Context, f books.File) (id.ID, error) {
	// The usual spellings of the extension, each found by the index of the paths: comparing
	// lowered paths would read every file of the source for every book.
	stem := strings.TrimSuffix(f.RelPath, path.Ext(f.RelPath))
	return s.findBook(ctx, `SELECT bf.book_id FROM book_files bf JOIN media_files o ON o.id = bf.file_id
JOIN media_files me ON me.id = ? AND me.source_id = o.source_id
WHERE o.id <> me.id AND o.presence <> 'deleted' AND bf.book_id IS NOT NULL AND o.rel_path IN (?, ?, ?, ?, ?, ?) LIMIT 1`, f.ID.Bytes(),
		stem+".epub", stem+".EPUB", stem+".Epub", stem+".pdf", stem+".PDF", stem+".Pdf")
}

// BookByKey finds a book by what groups its files.
func (s *Store) BookByKey(ctx context.Context, library id.ID, key string) (id.ID, error) {
	return s.findBook(ctx, `SELECT id FROM books WHERE library_id = ? AND match_key = ?`, library.Bytes(), key)
}

// Shared says whether a book has other files.
func (s *Store) Shared(ctx context.Context, book, file id.ID) (bool, error) {
	var n int
	err := s.db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM book_files bf JOIN media_files f ON f.id = bf.file_id
WHERE bf.book_id = ? AND f.id <> ? AND f.presence <> 'deleted'`, book.Bytes(), file.Bytes()).Scan(&n)
	return n > 0, err
}

const bookColumns = `b.id, b.library_id, b.match_key, b.meta_rank, b.title, b.series, b.series_index, b.language, b.publisher, b.published, b.isbn, b.synopsis,
b.subjects, b.age_min, b.locked, b.added_at, b.updated_at,
(SELECT c.source FROM book_covers c WHERE c.book_id = b.id), (SELECT c.updated_at FROM book_covers c WHERE c.book_id = b.id)`

const progressColumns = `, p.file_id, p.place, p.offset_at, p.percent, p.finished, p.updated_at`

func scanBook(sc interface{ Scan(...any) error }, extra ...any) (books.Record, error) {
	var r books.Record
	var bid, lib []byte
	var index sql.NullFloat64
	var age, coverAt sql.NullInt64
	var cover sql.NullString
	var subjects, locked string
	var added, updated int64
	if err := sc.Scan(append([]any{&bid, &lib, &r.MatchKey, &r.MetaRank, &r.Title, &r.Series, &index, &r.Language, &r.Publisher, &r.Published, &r.ISBN, &r.Synopsis,
		&subjects, &age, &locked, &added, &updated, &cover, &coverAt}, extra...)...); err != nil {
		return r, err
	}
	r.ID, _ = id.FromBytes(bid)
	r.Library, _ = id.FromBytes(lib)
	if index.Valid {
		r.SeriesIndex = &index.Float64
	}
	if age.Valid {
		n := int(age.Int64)
		r.AgeMin = &n
	}
	r.CoverSource, r.CoverVersion = cover.String, coverAt.Int64
	r.AddedAt, r.UpdatedAt = time.UnixMilli(added).UTC(), time.UnixMilli(updated).UTC()
	if err := json.Unmarshal([]byte(subjects), &r.Subjects); err != nil {
		return r, err
	}
	return r, json.Unmarshal([]byte(locked), &r.Locked)
}

// complete brings the authors and the files, in two queries whatever the number of books.
func (s *Store) complete(ctx context.Context, list []books.Record) error {
	if len(list) == 0 {
		return nil
	}
	at := make(map[id.ID]int, len(list))
	args := make([]any, len(list))
	for i, r := range list {
		at[r.ID], args[i] = i, r.ID.Bytes()
	}
	in := "(?" + strings.Repeat(", ?", len(list)-1) + ")"
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT book_id, name, sort_name, author_key FROM book_authors WHERE book_id IN `+in+` ORDER BY book_id, position`, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var b []byte
		var a books.Author
		if err := rows.Scan(&b, &a.Name, &a.SortName, &a.Key); err != nil {
			return err
		}
		bid, _ := id.FromBytes(b)
		r := &list[at[bid]]
		r.Authors = append(r.Authors, a)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	files, err := s.files(ctx, `bf.book_id IN `+in+` AND f.presence NOT IN ('missing', 'deleted') AND bf.state <> 'pending' ORDER BY bf.format, f.rel_path`, args...)
	if err != nil {
		return err
	}
	for _, f := range files {
		r := &list[at[f.Book]]
		r.Files = append(r.Files, f)
		if r.CoverSource == "" && f.CoverAt > 0 {
			r.CoverSource, r.CoverVersion = "file", f.CoverAt
		}
	}
	return nil
}

// Record reads a book without any check of rights.
func (s *Store) Record(ctx context.Context, book id.ID) (books.Record, error) {
	r, err := scanBook(s.db.Reader().QueryRowContext(ctx, `SELECT `+bookColumns+` FROM books b WHERE b.id = ?`, book.Bytes()))
	if errors.Is(err, sql.ErrNoRows) {
		return r, books.ErrNotFound
	}
	if err != nil {
		return r, err
	}
	one := []books.Record{r}
	err = s.complete(ctx, one)
	return one[0], err
}

func encodeList(l []string) string {
	if l == nil {
		l = []string{}
	}
	b, _ := json.Marshal(l)
	return string(b)
}

// Save writes a book and its authors.
func (s *Store) Save(ctx context.Context, r books.Record, create bool) error {
	first := ""
	if len(r.Authors) > 0 {
		first = books.Fold(r.Authors[0].SortName)
	}
	args := []any{r.MatchKey, r.MetaRank, r.Title, books.SortTitle(r.Title), first, r.Series, r.SeriesKey(), r.SeriesIndex, r.Language, r.Publisher, r.Published, r.ISBN,
		r.Synopsis, encodeList(r.Subjects), r.AgeMin, r.SearchText(), encodeList(r.Locked), r.UpdatedAt.UnixMilli()}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		if create {
			_, err = tx.ExecContext(ctx, `INSERT INTO books (match_key, meta_rank, title, sort_title, author_sort, series, series_key, series_index, language, publisher, published, isbn,
synopsis, subjects, age_min, search_text, locked, updated_at, id, library_id, added_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				append(args, r.ID.Bytes(), r.Library.Bytes(), r.AddedAt.UnixMilli())...)
		} else {
			_, err = tx.ExecContext(ctx, `UPDATE books SET match_key = ?, meta_rank = ?, title = ?, sort_title = ?, author_sort = ?, series = ?, series_key = ?, series_index = ?, language = ?,
publisher = ?, published = ?, isbn = ?, synopsis = ?, subjects = ?, age_min = ?, search_text = ?, locked = ?, updated_at = ? WHERE id = ?`, append(args, r.ID.Bytes())...)
		}
		if err != nil {
			return fmt.Errorf("books: save: %w", err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM book_authors WHERE book_id = ?`, r.ID.Bytes()); err != nil {
			return err
		}
		for i, a := range r.Authors {
			if _, err := tx.ExecContext(ctx, `INSERT INTO book_authors (book_id, position, name, sort_name, author_key) VALUES (?, ?, ?, ?, ?)`, r.ID.Bytes(), i, a.Name, a.SortName, a.Key); err != nil {
				return err
			}
		}
		return nil
	})
}

// ---------- what an account sees ----------

// there: a file still there, and read at least once.
const there = `EXISTS (SELECT 1 FROM book_files bf JOIN media_files f ON f.id = bf.file_id WHERE bf.book_id = b.id AND f.presence NOT IN ('missing', 'deleted'))`

// visible is the condition of every list and of every book opened.
func visible(sc books.Scope) (string, []any) {
	if len(sc.Libraries) == 0 {
		return "0", nil
	}
	args := make([]any, 0, len(sc.Libraries)+1)
	for _, l := range sc.Libraries {
		args = append(args, l.Bytes())
	}
	cond := `b.library_id IN (?` + strings.Repeat(", ?", len(sc.Libraries)-1) + `) AND ` + there
	if sc.AgeLimit < 99 {
		cond += ` AND b.age_min IS NOT NULL AND b.age_min <= ?`
		args = append(args, sc.AgeLimit)
	}
	return cond, args
}

func (s *Store) list(ctx context.Context, sc books.Scope, where string, args []any, tail string, tailArgs ...any) ([]books.Record, error) {
	cond, vis := visible(sc)
	all := append([]any{sc.Account.Bytes()}, vis...)
	all = append(append(all, args...), tailArgs...)
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT `+bookColumns+progressColumns+` FROM books b
LEFT JOIN book_progress p ON p.book_id = b.id AND p.account_id = ? WHERE `+cond+where+tail, all...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []books.Record{}
	for rows.Next() {
		var file []byte
		var place, offset, finished, updated sql.NullInt64
		var percent sql.NullFloat64
		r, err := scanBook(rows, &file, &place, &offset, &percent, &finished, &updated)
		if err != nil {
			return nil, err
		}
		if updated.Valid {
			r.Progress = &books.Progress{Place: int(place.Int64), Offset: int(offset.Int64), Percent: percent.Float64, Finished: finished.Int64 == 1, UpdatedAt: time.UnixMilli(updated.Int64).UTC()}
			if f, err := id.FromBytes(file); err == nil {
				r.Progress.File = &f
			}
		}
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, s.complete(ctx, out)
}

// Get reads a book the scope allows.
func (s *Store) Get(ctx context.Context, sc books.Scope, book id.ID) (books.Record, error) {
	l, err := s.list(ctx, sc, ` AND b.id = ?`, []any{book.Bytes()}, "")
	if err != nil {
		return books.Record{}, err
	}
	if len(l) == 0 {
		return books.Record{}, books.ErrNotFound
	}
	return l[0], nil
}

func filter(q books.Query) (string, []any) {
	var where strings.Builder
	var args []any
	if q.Author != "" {
		where.WriteString(` AND EXISTS (SELECT 1 FROM book_authors a WHERE a.book_id = b.id AND a.author_key = ?)`)
		args = append(args, q.Author)
	}
	if q.Series != "" {
		where.WriteString(` AND b.series_key = ?`)
		args = append(args, q.Series)
	}
	switch q.State {
	case "reading":
		where.WriteString(` AND p.finished = 0`)
	case "finished":
		where.WriteString(` AND p.finished = 1`)
	case "unread":
		where.WriteString(` AND p.book_id IS NULL`)
	}
	terms(&where, &args, "b.search_text", q.Text)
	return where.String(), args
}

// terms asks for every word, wherever it stands. Folded words hold letters and digits
// only: nothing to escape in a LIKE.
func terms(where *strings.Builder, args *[]any, column, text string) {
	if strings.TrimSpace(text) == "" {
		return
	}
	words := strings.Fields(books.Fold(text))
	if len(words) == 0 {
		where.WriteString(` AND 0`)
	}
	for _, w := range words[:min(len(words), 10)] {
		where.WriteString(` AND ` + column + ` LIKE ?`)
		*args = append(*args, "%"+w+"%")
	}
}

var orders = map[string]string{
	"title":  `b.sort_title, b.id`,
	"added":  `b.added_at DESC, b.id DESC`,
	"author": `b.author_sort = '', b.author_sort, b.series_key, b.series_index, b.sort_title, b.id`,
	"series": `b.series_key = '', b.series_key, b.series_index IS NULL, b.series_index, b.sort_title, b.id`,
}

// List lists books.
func (s *Store) List(ctx context.Context, sc books.Scope, q books.Query) ([]books.Record, int, error) {
	where, args := filter(q)
	cond, vis := visible(sc)
	var total int
	if err := s.db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM books b LEFT JOIN book_progress p ON p.book_id = b.id AND p.account_id = ? WHERE `+cond+where,
		append(append([]any{sc.Account.Bytes()}, vis...), args...)...).Scan(&total); err != nil {
		return nil, 0, err
	}
	l, err := s.list(ctx, sc, where, args, ` ORDER BY `+orders[q.Sort]+` LIMIT ? OFFSET ?`, q.Limit, q.Offset)
	return l, total, err
}

// Reading lists the books being read.
func (s *Store) Reading(ctx context.Context, sc books.Scope, limit int) ([]books.Record, error) {
	return s.list(ctx, sc, ` AND p.finished = 0`, nil, ` ORDER BY p.updated_at DESC, b.id LIMIT ?`, limit)
}

// Authors lists the authors of the books in scope.
func (s *Store) Authors(ctx context.Context, sc books.Scope, q books.Query) ([]books.Group, int, error) {
	return s.groups(ctx, sc, q, `a.author_key`, `max(a.name)`, `min(a.sort_name) COLLATE NOCASE`, `''`, `JOIN book_authors a ON a.book_id = b.id`, "a.author_key")
}

// Series lists the series of the books in scope.
func (s *Store) Series(ctx context.Context, sc books.Scope, q books.Query) ([]books.Group, int, error) {
	return s.groups(ctx, sc, q, `b.series_key`, `max(b.series)`, `b.series_key`, `coalesce(max(a.name), '')`,
		`LEFT JOIN book_authors a ON a.book_id = b.id AND a.position = 0`, "b.series_key")
}

func (s *Store) groups(ctx context.Context, sc books.Scope, q books.Query, key, name, order, author, join, column string) ([]books.Group, int, error) {
	var where strings.Builder
	var args []any
	terms(&where, &args, column, q.Text)
	cond, vis := visible(sc)
	base := ` FROM books b ` + join + ` LEFT JOIN book_progress p ON p.book_id = b.id AND p.account_id = ? WHERE ` + cond + ` AND ` + key + ` <> ''` + where.String()
	all := append(append([]any{sc.Account.Bytes()}, vis...), args...)
	var total int
	if err := s.db.Reader().QueryRowContext(ctx, `SELECT count(DISTINCT `+key+`)`+base, all...).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT `+key+`, `+name+`, `+author+`, count(*), coalesce(sum(p.finished), 0),
group_concat(hex(b.id), ',' ORDER BY b.series_key, b.series_index, b.sort_title)`+base+
		` GROUP BY `+key+` ORDER BY `+order+`, `+key+` LIMIT ? OFFSET ?`, append(all, q.Limit, q.Offset)...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := []books.Group{}
	for rows.Next() {
		var g books.Group
		var ids string
		if err := rows.Scan(&g.Key, &g.Name, &g.Author, &g.Books, &g.Finished, &ids); err != nil {
			return nil, 0, err
		}
		for _, h := range strings.Split(ids, ",") {
			if x, err := hexID(h); err == nil && len(g.Covers) < 4 {
				g.Covers = append(g.Covers, x)
			}
		}
		out = append(out, g)
	}
	return out, total, rows.Err()
}

// ---------- where an account stands ----------

// SetProgress keeps a place.
func (s *Store) SetProgress(ctx context.Context, account, book id.ID, p books.Progress, allow func(books.Progress) error) (books.Progress, error) {
	return p, s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var file []byte
		var updated int64
		stored := books.Progress{}
		err := tx.QueryRowContext(ctx, `SELECT file_id, place, offset_at, percent, finished, updated_at FROM book_progress WHERE account_id = ? AND book_id = ?`,
			account.Bytes(), book.Bytes()).Scan(&file, &stored.Place, &stored.Offset, &stored.Percent, &stored.Finished, &updated)
		switch {
		case errors.Is(err, sql.ErrNoRows):
		case err != nil:
			return err
		default:
			if stored.UpdatedAt = time.UnixMilli(updated).UTC(); file != nil {
				f, err := id.FromBytes(file)
				if err != nil {
					return err
				}
				stored.File = &f
			}
			if allow != nil {
				if err := allow(stored); err != nil {
					return err
				}
			}
			// The date names the place: two are never the same, even within a millisecond.
			if !p.UpdatedAt.After(stored.UpdatedAt) {
				p.UpdatedAt = stored.UpdatedAt.Add(time.Millisecond)
			}
		}
		_, err = tx.ExecContext(ctx, `INSERT INTO book_progress (account_id, book_id, file_id, place, offset_at, percent, finished, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT (account_id, book_id) DO UPDATE SET file_id = excluded.file_id, place = excluded.place, offset_at = excluded.offset_at, percent = excluded.percent,
finished = excluded.finished, updated_at = excluded.updated_at`, account.Bytes(), book.Bytes(), nullID(p.File), p.Place, p.Offset, p.Percent, p.Finished, p.UpdatedAt.UnixMilli())
		return err
	})
}

// AddTime adds to a day.
func (s *Store) AddTime(ctx context.Context, account, book id.ID, d books.ReadDay) error {
	return s.write(ctx, `INSERT INTO book_time (account_id, day, book_id, seconds) VALUES (?, ?, ?, ?)
ON CONFLICT (account_id, day, book_id) DO UPDATE SET seconds = min(86400, seconds + excluded.seconds)`, account.Bytes(), d.Day, book.Bytes(), d.Seconds)
}

// ReadingTime adds up the days.
func (s *Store) ReadingTime(ctx context.Context, account id.ID, book *id.ID, from string, finishedSince time.Time) (books.ReadingTime, error) {
	out := books.ReadingTime{Days: []books.ReadDay{}}
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT day, min(86400, sum(seconds)) FROM book_time
WHERE account_id = ?1 AND day >= ?2 AND (?3 IS NULL OR book_id = ?3) GROUP BY day ORDER BY day`, account.Bytes(), from, nullID(book))
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var d books.ReadDay
		if err := rows.Scan(&d.Day, &d.Seconds); err != nil {
			return out, err
		}
		out.Days = append(out.Days, d)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	err = s.db.Reader().QueryRowContext(ctx, `SELECT (SELECT count(*) FROM book_progress WHERE account_id = ?1 AND finished = 1 AND updated_at >= ?2),
coalesce((SELECT minutes FROM book_goals WHERE account_id = ?1), 0)`, account.Bytes(), finishedSince.UnixMilli()).Scan(&out.Finished, &out.Goal)
	return out, err
}

// SetGoal keeps the minutes a day, or forgets them.
func (s *Store) SetGoal(ctx context.Context, account id.ID, minutes int) error {
	if minutes == 0 {
		return s.write(ctx, `DELETE FROM book_goals WHERE account_id = ?`, account.Bytes())
	}
	return s.write(ctx, `INSERT INTO book_goals (account_id, minutes) VALUES (?, ?) ON CONFLICT (account_id) DO UPDATE SET minutes = excluded.minutes`, account.Bytes(), minutes)
}

// ClearProgress forgets it.
func (s *Store) ClearProgress(ctx context.Context, account, book id.ID) error {
	return s.write(ctx, `DELETE FROM book_progress WHERE account_id = ? AND book_id = ?`, account.Bytes(), book.Bytes())
}

// Bookmarks lists them in reading order.
func (s *Store) Bookmarks(ctx context.Context, account, book id.ID) ([]books.Bookmark, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT id, file_id, place, offset_at, percent, label, created_at FROM book_bookmarks
WHERE account_id = ? AND book_id = ? ORDER BY percent, place, offset_at, id`, account.Bytes(), book.Bytes())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []books.Bookmark{}
	for rows.Next() {
		var b books.Bookmark
		var bid, file []byte
		var created int64
		if err := rows.Scan(&bid, &file, &b.Place, &b.Offset, &b.Percent, &b.Label, &created); err != nil {
			return nil, err
		}
		b.ID, _ = id.FromBytes(bid)
		if f, err := id.FromBytes(file); err == nil {
			b.File = &f
		}
		b.CreatedAt = time.UnixMilli(created).UTC()
		out = append(out, b)
	}
	return out, rows.Err()
}

// AddBookmark adds one, up to a number per book.
func (s *Store) AddBookmark(ctx context.Context, account, book id.ID, b books.Bookmark, limit int) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var n int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM book_bookmarks WHERE account_id = ? AND book_id = ?`, account.Bytes(), book.Bytes()).Scan(&n); err != nil {
			return err
		}
		if n >= limit {
			return books.ErrTooMany
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO book_bookmarks (id, account_id, book_id, file_id, place, offset_at, percent, label, created_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			b.ID.Bytes(), account.Bytes(), book.Bytes(), nullID(b.File), b.Place, b.Offset, b.Percent, b.Label, b.CreatedAt.UnixMilli())
		return err
	})
}

// DeleteBookmark removes one of the account's.
func (s *Store) DeleteBookmark(ctx context.Context, account, book, bookmark id.ID) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM book_bookmarks WHERE id = ? AND account_id = ? AND book_id = ?`, bookmark.Bytes(), account.Bytes(), book.Bytes())
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return errors.Join(err, books.ErrNotFound)
		}
		return nil
	})
}

const noteColumns = `id, file_id, place, offset_at, length, percent, color, quote, note, created_at, updated_at`

func scanNote(row interface{ Scan(...any) error }) (books.Note, error) {
	var n books.Note
	var nid, file []byte
	var created, updated int64
	if err := row.Scan(&nid, &file, &n.Place, &n.Offset, &n.Length, &n.Percent, &n.Color, &n.Quote, &n.Text, &created, &updated); err != nil {
		return n, err
	}
	n.ID, _ = id.FromBytes(nid)
	if f, err := id.FromBytes(file); err == nil {
		n.File = &f
	}
	n.CreatedAt, n.UpdatedAt = time.UnixMilli(created).UTC(), time.UnixMilli(updated).UTC()
	return n, nil
}

// Notes lists the highlights in reading order.
func (s *Store) Notes(ctx context.Context, account, book id.ID) ([]books.Note, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT `+noteColumns+` FROM book_notes
WHERE account_id = ? AND book_id = ? ORDER BY percent, place, offset_at, id`, account.Bytes(), book.Bytes())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []books.Note{}
	for rows.Next() {
		n, err := scanNote(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

// AddNote adds one, up to a number per book.
func (s *Store) AddNote(ctx context.Context, account, book id.ID, n books.Note, limit int) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var have int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM book_notes WHERE account_id = ? AND book_id = ?`, account.Bytes(), book.Bytes()).Scan(&have); err != nil {
			return err
		}
		if have >= limit {
			return books.ErrTooManyNote
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO book_notes (account_id, book_id, `+noteColumns+`) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			account.Bytes(), book.Bytes(), n.ID.Bytes(), nullID(n.File), n.Place, n.Offset, n.Length, n.Percent, n.Color, n.Quote, n.Text, n.CreatedAt.UnixMilli(), n.UpdatedAt.UnixMilli())
		return err
	})
}

// EditNote changes what is given of one.
func (s *Store) EditNote(ctx context.Context, account, book, note id.ID, color, text *string, now time.Time) (books.Note, error) {
	var n books.Note
	err := s.db.WithTx(ctx, func(tx *sql.Tx) (err error) {
		n, err = scanNote(tx.QueryRowContext(ctx, `UPDATE book_notes SET color = coalesce(?, color), note = coalesce(?, note), updated_at = ?
WHERE id = ? AND account_id = ? AND book_id = ? RETURNING `+noteColumns, color, text, now.UnixMilli(), note.Bytes(), account.Bytes(), book.Bytes()))
		if errors.Is(err, sql.ErrNoRows) {
			return books.ErrNotFound
		}
		return err
	})
	return n, err
}

// DeleteNote removes one of the account's.
func (s *Store) DeleteNote(ctx context.Context, account, book, note id.ID) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `DELETE FROM book_notes WHERE id = ? AND account_id = ? AND book_id = ?`, note.Bytes(), account.Bytes(), book.Bytes())
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil || n == 0 {
			return errors.Join(err, books.ErrNotFound)
		}
		return nil
	})
}

// ---------- covers, removal ----------

// Cover reads the cover chosen.
func (s *Store) Cover(ctx context.Context, book id.ID) (source string, image []byte, err error) {
	err = s.db.Reader().QueryRowContext(ctx, `SELECT source, image FROM book_covers WHERE book_id = ?`, book.Bytes()).Scan(&source, &image)
	if errors.Is(err, sql.ErrNoRows) {
		err = books.ErrNotFound
	}
	return source, image, err
}

// SetCover keeps a cover.
func (s *Store) SetCover(ctx context.Context, book id.ID, source string, image []byte, now time.Time) error {
	return s.write(ctx, `INSERT INTO book_covers (book_id, source, image, updated_at) VALUES (?, ?, ?, ?)
ON CONFLICT (book_id) DO UPDATE SET source = excluded.source, image = excluded.image, updated_at = excluded.updated_at`, book.Bytes(), source, image, now.UnixMilli())
}

// DeleteCover forgets the cover of a source.
func (s *Store) DeleteCover(ctx context.Context, book id.ID, source string) error {
	return s.write(ctx, `DELETE FROM book_covers WHERE book_id = ? AND source = ?`, book.Bytes(), source)
}

// Forget removes a book and marks its files deleted.
func (s *Store) Forget(ctx context.Context, book id.ID, now time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE media_files SET presence = 'deleted', presence_since = ?, updated_at = ? WHERE id IN (SELECT file_id FROM book_files WHERE book_id = ?)`,
			now.UnixMilli(), now.UnixMilli(), book.Bytes()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM books WHERE id = ?`, book.Bytes())
		return err
	})
}

func hexID(h string) (id.ID, error) {
	b, err := hex.DecodeString(h)
	if err != nil {
		return id.Nil, err
	}
	return id.FromBytes(b)
}

// Gone tells which of these files are no longer known, or known as deleted.
func (s *Store) Gone(ctx context.Context, files []id.ID) ([]id.ID, error) {
	hexes := make([]string, len(files))
	for i, f := range files {
		hexes[i] = hex.EncodeToString(f.Bytes())
	}
	list, err := json.Marshal(hexes)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT unhex(value) FROM json_each(?)
WHERE NOT EXISTS (SELECT 1 FROM media_files f WHERE f.id = unhex(value) AND f.presence <> 'deleted')`, string(list))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []id.ID
	for rows.Next() {
		var raw []byte
		if err := rows.Scan(&raw); err != nil {
			return nil, err
		}
		file, err := id.FromBytes(raw)
		if err != nil {
			return nil, err
		}
		out = append(out, file)
	}
	return out, rows.Err()
}
