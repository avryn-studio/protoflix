// Package sqlstore keeps the translations of books in SQLite.
package sqlstore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"protoflix/server/internal/books"
	"protoflix/server/internal/books/translate"
	"protoflix/server/internal/llm"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
)

// Store implements translate.Store.
type Store struct{ db *sqlitedb.DB }

// New returns a Store.
func New(db *sqlitedb.DB) *Store { return &Store{db: db} }

var _ translate.Store = (*Store)(nil)

const columns = `t.id, t.book_id, t.file_id, t.source_size, t.source_mtime, t.language, t.status, t.code, t.run, t.job, t.passages, t.letters, t.kept,
t.estimate_in, t.estimate_out, t.used_in, t.used_out, t.usd, t.ceiling, t.destination, t.host, t.model, t.glossary, t.outline, t.size_bytes, t.created_at, t.updated_at, t.pictures, t.pages, t.scan,
CASE WHEN t.pictures THEN (SELECT count(*) FROM book_page_texts p WHERE p.file_id = t.file_id AND p.source_size = t.source_size AND p.source_mtime = t.source_mtime) ELSE 0 END,
(SELECT count(*) FROM book_translation_passages p WHERE p.translation_id = t.id)`

func scan(row interface{ Scan(...any) error }) (translate.Translation, error) {
	var t translate.Translation
	var tid, book, file []byte
	var usd sql.NullFloat64
	var glossary, outline string
	var created, updated int64
	err := row.Scan(&tid, &book, &file, &t.Size, &t.MTime, &t.Language, &t.Status, &t.Code, &t.Run, &t.Job, &t.Passages, &t.Letters, &t.Kept,
		&t.Estimate.Input, &t.Estimate.Output, &t.Used.Input, &t.Used.Output, &usd, &t.Ceiling, &t.Destination, &t.Host, &t.Model, &glossary, &outline, &t.OutSize, &created, &updated,
		&t.Pictures, &t.Pages, &t.Scan, &t.PagesRead,
		&t.Translated)
	if err != nil {
		return t, err
	}
	t.ID, _ = id.FromBytes(tid)
	t.Book, _ = id.FromBytes(book)
	t.File, _ = id.FromBytes(file)
	t.CreatedAt, t.UpdatedAt = time.UnixMilli(created).UTC(), time.UnixMilli(updated).UTC()
	if usd.Valid {
		t.USD = &usd.Float64
	}
	return t, errors.Join(json.Unmarshal([]byte(glossary), &t.Terms), json.Unmarshal([]byte(outline), &t.Outline))
}

// Of lists the translations of a book.
func (s *Store) Of(ctx context.Context, book id.ID) ([]translate.Translation, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT `+columns+` FROM book_translations t WHERE t.book_id = ? ORDER BY t.created_at, t.id`, book.Bytes())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []translate.Translation
	for rows.Next() {
		t, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Get reads one.
func (s *Store) Get(ctx context.Context, tr id.ID) (translate.Translation, error) {
	t, err := scan(s.db.Reader().QueryRowContext(ctx, `SELECT `+columns+` FROM book_translations t WHERE t.id = ?`, tr.Bytes()))
	if errors.Is(err, sql.ErrNoRows) {
		return t, books.ErrNotFound
	}
	return t, err
}

func (s *Store) write(ctx context.Context, q string, args ...any) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, q, args...)
		return err
	})
}

// Create replaces what there was for the file and the language.
func (s *Store) Create(ctx context.Context, t translate.Translation) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM book_translations WHERE file_id = ? AND language = ?`, t.File.Bytes(), t.Language); err != nil {
			return err
		}
		// What was read of the file as it was before says nothing of this one.
		if _, err := tx.ExecContext(ctx, `DELETE FROM book_page_texts WHERE file_id = ? AND (source_size <> ? OR source_mtime <> ?)`, t.File.Bytes(), t.Size, t.MTime); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO book_translations (id, book_id, file_id, source_size, source_mtime, language, status, passages, letters, estimate_in, estimate_out, created_at, updated_at, pictures, pages, scan)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, t.ID.Bytes(), t.Book.Bytes(), t.File.Bytes(), t.Size, t.MTime, t.Language, t.Status, t.Passages, t.Letters,
			t.Estimate.Input, t.Estimate.Output, t.CreatedAt.UnixMilli(), t.UpdatedAt.UnixMilli(), t.Pictures, t.Pages, t.Scan)
		return err
	})
}

// Save writes the state and what was agreed.
func (s *Store) Save(ctx context.Context, t translate.Translation) error {
	return s.write(ctx, `UPDATE book_translations SET status = ?, code = ?, run = ?, job = ?, passages = ?, letters = ?, estimate_in = ?, estimate_out = ?, ceiling = ?,
destination = ?, host = ?, model = ?, updated_at = ?, pages = ?, scan = ? WHERE id = ?`, t.Status, t.Code, t.Run, t.Job, t.Passages, t.Letters, t.Estimate.Input, t.Estimate.Output, t.Ceiling,
		t.Destination, t.Host, t.Model, t.UpdatedAt.UnixMilli(), t.Pages, t.Scan, t.ID.Bytes())
}

// SetJob names the job of a run.
func (s *Store) SetJob(ctx context.Context, tr id.ID, run, job string) error {
	return s.write(ctx, `UPDATE book_translations SET job = ? WHERE id = ? AND run = ?`, job, tr.Bytes(), run)
}

// End closes a run.
func (s *Store) End(ctx context.Context, tr id.ID, run, status, code string, now time.Time) error {
	return s.write(ctx, `UPDATE book_translations SET status = ?, code = ?, updated_at = ? WHERE id = ? AND run = ? AND status = 'translating'`,
		status, code, now.UnixMilli(), tr.Bytes(), run)
}

// used counts a call; ErrNotFound when the translation is gone, or done.
func used(ctx context.Context, tx *sql.Tx, tr id.ID, use llm.Usage, usd *float64, now time.Time) error {
	// A dollar unknown leaves the sum as it is, unknown at first.
	res, err := tx.ExecContext(ctx, `UPDATE book_translations SET used_in = used_in + ?, used_out = used_out + ?,
usd = CASE WHEN ? IS NULL THEN usd ELSE coalesce(usd, 0) + ? END, updated_at = ? WHERE id = ? AND status <> 'done'`,
		use.Input, use.Output, usd, usd, now.UnixMilli(), tr.Bytes())
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, books.ErrNotFound)
	}
	return nil
}

// Pages gives what was read of a file.
func (s *Store) Pages(ctx context.Context, t translate.Translation) (map[int]translate.PageText, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT page, content FROM book_page_texts WHERE file_id = ? AND source_size = ? AND source_mtime = ?`, t.File.Bytes(), t.Size, t.MTime)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[int]translate.PageText{}
	for rows.Next() {
		var n int
		var content string
		if err := rows.Scan(&n, &content); err != nil {
			return nil, err
		}
		var p translate.PageText
		if err := json.Unmarshal([]byte(content), &p); err != nil {
			return nil, err
		}
		out[n] = p
	}
	return out, rows.Err()
}

// KeepPage adds a page read, and what it took.
func (s *Store) KeepPage(ctx context.Context, t translate.Translation, page int, p translate.PageText, use llm.Usage, usd *float64, now time.Time) error {
	content, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if err := used(ctx, tx, t.ID, use, usd, now); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO book_page_texts (file_id, page, source_size, source_mtime, content) VALUES (?, ?, ?, ?, ?)
ON CONFLICT (file_id, page) DO UPDATE SET source_size = excluded.source_size, source_mtime = excluded.source_mtime, content = excluded.content`,
			t.File.Bytes(), page, t.Size, t.MTime, string(content))
		return err
	})
}

// Size tells how much there is to translate.
func (s *Store) Size(ctx context.Context, tr id.ID, passages, letters int) error {
	return s.write(ctx, `UPDATE book_translations SET passages = ?, letters = ? WHERE id = ?`, passages, letters, tr.Bytes())
}

// Keep adds a batch.
func (s *Store) Keep(ctx context.Context, tr id.ID, texts map[translate.Key]string, use llm.Usage, usd *float64, terms []translate.Term, now time.Time) error {
	if terms == nil {
		terms = []translate.Term{}
	}
	glossary, err := json.Marshal(terms)
	if err != nil {
		return err
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if err := used(ctx, tx, tr, use, usd, now); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE book_translations SET glossary = ? WHERE id = ?`, string(glossary), tr.Bytes()); err != nil {
			return err
		}
		for k, text := range texts {
			if _, err := tx.ExecContext(ctx, `INSERT INTO book_translation_passages (translation_id, passage, text) VALUES (?, ?, ?)
ON CONFLICT (translation_id, passage) DO UPDATE SET text = excluded.text`, tr.Bytes(), k[:], text); err != nil {
				return err
			}
		}
		return nil
	})
}

// Texts gives the passages translated.
func (s *Store) Texts(ctx context.Context, tr id.ID) (map[translate.Key]string, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT passage, text FROM book_translation_passages WHERE translation_id = ?`, tr.Bytes())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[translate.Key]string{}
	for rows.Next() {
		var k []byte
		var text string
		if err := rows.Scan(&k, &text); err != nil {
			return nil, err
		}
		if len(k) == 16 {
			out[translate.Key(k)] = text
		}
	}
	return out, rows.Err()
}

// Finish makes a translation readable.
func (s *Store) Finish(ctx context.Context, tr id.ID, run string, o books.Outline, size int64, kept int, now time.Time) (bool, error) {
	ok := false
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		res, err := tx.ExecContext(ctx, `UPDATE book_translations SET status = 'done', code = '', outline = ?, size_bytes = ?, kept = ?, updated_at = ?
WHERE id = ? AND run = ? AND status = 'translating'`, books.EncodeOutline(o), size, kept, now.UnixMilli(), tr.Bytes(), run)
		if err != nil {
			return err
		}
		n, err := res.RowsAffected()
		if ok = n == 1; err != nil || !ok {
			return err
		}
		_, err = tx.ExecContext(ctx, `DELETE FROM book_translation_passages WHERE translation_id = ?`, tr.Bytes())
		return err
	})
	return ok && err == nil, err
}

// Delete removes a translation, and the bookmarks put in it: they lead nowhere else.
func (s *Store) Delete(ctx context.Context, tr id.ID) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM book_bookmarks WHERE id IN (SELECT bookmark_id FROM book_translation_bookmarks WHERE translation_id = ?)`, tr.Bytes()); err != nil {
			return err
		}
		// The pages read serve every language: they go with the last.
		if _, err := tx.ExecContext(ctx, `DELETE FROM book_page_texts WHERE file_id = (SELECT file_id FROM book_translations WHERE id = ?1)
AND NOT EXISTS (SELECT 1 FROM book_translations o WHERE o.file_id = book_page_texts.file_id AND o.pictures AND o.id <> ?1)`, tr.Bytes()); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `DELETE FROM book_translations WHERE id = ?`, tr.Bytes())
		return err
	})
}

// Known lists them all.
func (s *Store) Known(ctx context.Context) ([]id.ID, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT id FROM book_translations`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []id.ID
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		if t, err := id.FromBytes(b); err == nil {
			out = append(out, t)
		}
	}
	return out, rows.Err()
}

// Reading tells the translation an account reads.
func (s *Store) Reading(ctx context.Context, account, book id.ID) (*id.ID, error) {
	var b []byte
	err := s.db.Reader().QueryRowContext(ctx, `SELECT translation_id FROM book_translation_progress WHERE account_id = ? AND book_id = ?`, account.Bytes(), book.Bytes()).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	t, err := id.FromBytes(b)
	return &t, err
}

// SetReading keeps it.
func (s *Store) SetReading(ctx context.Context, account, book id.ID, tr *id.ID) error {
	if tr == nil {
		return s.write(ctx, `DELETE FROM book_translation_progress WHERE account_id = ? AND book_id = ?`, account.Bytes(), book.Bytes())
	}
	return s.write(ctx, `INSERT INTO book_translation_progress (account_id, book_id, translation_id) VALUES (?, ?, ?)
ON CONFLICT (account_id, book_id) DO UPDATE SET translation_id = excluded.translation_id`, account.Bytes(), book.Bytes(), tr.Bytes())
}

// Marked tells which bookmarks of an account are in a translation.
func (s *Store) Marked(ctx context.Context, account, book id.ID) (map[id.ID]id.ID, error) {
	return s.placed(ctx, `SELECT m.bookmark_id, m.translation_id FROM book_translation_bookmarks m JOIN book_bookmarks b ON b.id = m.bookmark_id
WHERE b.account_id = ? AND b.book_id = ?`, account, book)
}

// Noted tells which notes of an account are in a translation.
func (s *Store) Noted(ctx context.Context, account, book id.ID) (map[id.ID]id.ID, error) {
	return s.placed(ctx, `SELECT m.note_id, m.translation_id FROM book_translation_notes m JOIN book_notes n ON n.id = m.note_id
WHERE n.account_id = ? AND n.book_id = ?`, account, book)
}

func (s *Store) placed(ctx context.Context, query string, account, book id.ID) (map[id.ID]id.ID, error) {
	rows, err := s.db.Reader().QueryContext(ctx, query, account.Bytes(), book.Bytes())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[id.ID]id.ID{}
	for rows.Next() {
		var b, t []byte
		if err := rows.Scan(&b, &t); err != nil {
			return nil, err
		}
		mark, err1 := id.FromBytes(b)
		tr, err2 := id.FromBytes(t)
		if err1 == nil && err2 == nil {
			out[mark] = tr
		}
	}
	return out, rows.Err()
}

// Mark says a bookmark is in a translation.
func (s *Store) Mark(ctx context.Context, bookmark, tr id.ID) error {
	return s.write(ctx, `INSERT INTO book_translation_bookmarks (bookmark_id, translation_id) VALUES (?, ?)`, bookmark.Bytes(), tr.Bytes())
}

// Note says a note is in a translation.
func (s *Store) Note(ctx context.Context, note, tr id.ID) error {
	return s.write(ctx, `INSERT INTO book_translation_notes (note_id, translation_id) VALUES (?, ?)`, note.Bytes(), tr.Bytes())
}
