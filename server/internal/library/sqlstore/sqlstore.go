// Package sqlstore implements library.Store on the embedded SQLite database.
package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/sqlitedb/dbgen"
	"protoflix/server/internal/storage"
)

// Store is the SQLite library store.
type Store struct {
	db *sqlitedb.DB
	q  *dbgen.Queries
	tx *sql.Tx
}

// New returns a store on db.
func New(db *sqlitedb.DB) *Store { return &Store{db: db, q: dbgen.New()} }

var _ library.Store = (*Store)(nil)

func (s *Store) r() dbgen.DBTX {
	if s.tx != nil {
		return s.tx
	}
	return s.db.Reader()
}

func (s *Store) w() dbgen.DBTX {
	if s.tx != nil {
		return s.tx
	}
	return s.db.Writer()
}

// Atomic runs fn in one write transaction.
func (s *Store) Atomic(ctx context.Context, fn func(library.Store) error) error {
	if s.tx != nil {
		return fn(s)
	}
	return s.db.WithTx(ctx, func(tx *sql.Tx) error { return fn(&Store{db: s.db, q: s.q, tx: tx}) })
}

func ms(t time.Time) int64 { return t.UnixMilli() }
func at(v int64) time.Time { return time.UnixMilli(v).UTC() }

func optTime(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := at(v.Int64)
	return &t
}

func nullTime(t *time.Time) sql.NullInt64 {
	if t == nil {
		return sql.NullInt64{}
	}
	return sql.NullInt64{Int64: ms(*t), Valid: true}
}

func mustID(b []byte) id.ID {
	u, err := id.FromBytes(b)
	if err != nil {
		panic("library sqlstore: corrupt id")
	}
	return u
}

func toSource(r dbgen.LibrarySource) library.Source {
	return library.Source{ID: mustID(r.ID), LibraryID: mustID(r.LibraryID), Root: r.RootPath, State: storage.State(r.State),
		StateSince: at(r.StateSince), StateDetail: r.StateDetail, Filesystem: r.Filesystem,
		LastSeenOnline: optTime(r.LastSeenOnlineAt), LastFullScan: optTime(r.LastFullScanAt)}
}

func toLibrary(r dbgen.Library) library.Library {
	return library.Library{ID: mustID(r.ID), Name: r.Name, Kind: library.Kind(r.Kind), PreviewsEnabled: r.PreviewsEnabled != 0, AcceptsDownloads: r.AcceptsDownloads == 1, CreatedAt: at(r.CreatedAt)}
}

func (s *Store) CreateLibrary(ctx context.Context, l library.Library) error {
	err := s.q.CreateLibrary(ctx, s.w(), dbgen.CreateLibraryParams{ID: l.ID.Bytes(), Name: l.Name, Kind: string(l.Kind),
		CreatedAt: ms(l.CreatedAt), UpdatedAt: ms(l.CreatedAt)})
	if sqlitedb.IsUniqueViolation(err) {
		return library.ErrNameTaken
	}
	return err
}

func (s *Store) GetLibrary(ctx context.Context, libraryID id.ID) (library.Library, error) {
	r, err := s.q.GetLibrary(ctx, s.r(), libraryID.Bytes())
	if errors.Is(err, sql.ErrNoRows) || (err == nil && r.OwnerAccountID != nil) {
		return library.Library{}, library.ErrNotFound
	}
	if err == nil {
		fed, ferr := s.federated(ctx)
		if ferr != nil {
			return library.Library{}, ferr
		}
		if fed[libraryID] {
			return library.Library{}, library.ErrNotFound
		}
	}
	if err != nil {
		return library.Library{}, err
	}
	l := toLibrary(r)
	srcs, err := s.q.ListLibrarySources(ctx, s.r(), r.ID)
	if err != nil {
		return library.Library{}, err
	}
	for _, src := range srcs {
		l.Sources = append(l.Sources, toSource(src))
	}
	return l, nil
}

func (s *Store) ListLibraries(ctx context.Context) ([]library.Library, error) {
	rows, err := s.q.ListLibraries(ctx, s.r())
	if err != nil {
		return nil, err
	}
	srcs, err := s.q.ListSources(ctx, s.r())
	if err != nil {
		return nil, err
	}
	fed, err := s.federated(ctx)
	if err != nil {
		return nil, err
	}
	byLib := map[id.ID][]library.Source{}
	for _, src := range srcs {
		x := toSource(src)
		byLib[x.LibraryID] = append(byLib[x.LibraryID], x)
	}
	out := make([]library.Library, 0, len(rows))
	for _, r := range rows {
		l := toLibrary(r)
		if fed[l.ID] {
			continue
		}
		l.Sources = byLib[l.ID]
		out = append(out, l)
	}
	return out, nil
}

// federated lists the libraries received from linked servers (ADR 0050):
// no list, scan, probe or check of this server's own libraries sees them.
func (s *Store) federated(ctx context.Context) (map[id.ID]bool, error) {
	rows, err := s.r().QueryContext(ctx, `SELECT library_id FROM federation_libraries`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[id.ID]bool{}
	for rows.Next() {
		var b []byte
		if err := rows.Scan(&b); err != nil {
			return nil, err
		}
		if l, err := id.FromBytes(b); err == nil {
			out[l] = true
		}
	}
	return out, rows.Err()
}

// FederatedVisible lists the received libraries an account sees: those of
// the links it owns or was let into.
func (s *Store) FederatedVisible(ctx context.Context, account id.ID) ([]id.ID, error) {
	rows, err := s.r().QueryContext(ctx, `
SELECT fl.library_id FROM federation_libraries fl JOIN federation_links l ON l.id = fl.link_id
JOIN accounts o ON o.id = l.account_id AND o.state = 'active'
WHERE l.state = 'active' AND (l.account_id = ?1 OR EXISTS (SELECT 1 FROM federation_viewers v WHERE v.link_id = l.id AND v.account_id = ?1))
  -- The link's owner may still link (ADR 0050): else what it brought is seen by no one here.
  AND (o.role = 'admin' OR (o.role <> 'child' AND EXISTS (SELECT 1 FROM federation_accounts fa WHERE fa.account_id = l.account_id)))`,
		account.Bytes())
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
		if l, err := id.FromBytes(b); err == nil {
			out = append(out, l)
		}
	}
	return out, rows.Err()
}

func (s *Store) SetAcceptsDownloads(ctx context.Context, libraryID id.ID, accepts bool, now time.Time) (bool, error) {
	var v int64
	if accepts {
		v = 1
	}
	n, err := s.q.SetLibraryAcceptsDownloads(ctx, s.w(), dbgen.SetLibraryAcceptsDownloadsParams{AcceptsDownloads: v, UpdatedAt: ms(now), ID: libraryID.Bytes()})
	return n > 0, err
}

func (s *Store) SetPreviewsEnabled(ctx context.Context, libraryID id.ID, enabled bool, now time.Time) (bool, error) {
	var v int64
	if enabled {
		v = 1
	}
	n, err := s.q.SetLibraryPreviews(ctx, s.w(), dbgen.SetLibraryPreviewsParams{PreviewsEnabled: v, UpdatedAt: ms(now), ID: libraryID.Bytes()})
	return n > 0, err
}

func (s *Store) RenameLibrary(ctx context.Context, libraryID id.ID, name string, now time.Time) (bool, error) {
	n, err := s.q.RenameLibrary(ctx, s.w(), dbgen.RenameLibraryParams{Name: name, UpdatedAt: ms(now), ID: libraryID.Bytes()})
	if sqlitedb.IsUniqueViolation(err) {
		return false, library.ErrNameTaken
	}
	return n == 1, err
}

func (s *Store) DeleteLibrary(ctx context.Context, libraryID id.ID) (bool, error) {
	var n int64
	err := s.Atomic(ctx, func(st library.Store) error {
		tx := st.(*Store)
		// The search index has no foreign key: titles must not outlive their works.
		for _, q := range []string{sqlitedb.SearchForgetLibraryWords, sqlitedb.SearchForgetLibraryTrigrams, sqlitedb.SearchForgetLibraryKeys} {
			if _, err := tx.w().ExecContext(ctx, q, libraryID.Bytes()); err != nil {
				return err
			}
		}
		var err error
		n, err = tx.q.DeleteLibrary(ctx, tx.w(), libraryID.Bytes())
		return err
	})
	return n == 1, err
}

// PrivateLibrary finds an account's own library.
func (s *Store) PrivateLibrary(ctx context.Context, account id.ID) (library.Library, error) {
	r, err := s.q.GetPrivateLibrary(ctx, s.r(), account.Bytes())
	if errors.Is(err, sql.ErrNoRows) {
		return library.Library{}, library.ErrNotFound
	}
	if err != nil {
		return library.Library{}, err
	}
	return s.withSources(ctx, r)
}

// LibraryForJobs reads any library.
func (s *Store) LibraryForJobs(ctx context.Context, libraryID id.ID) (library.Library, error) {
	r, err := s.q.GetLibrary(ctx, s.r(), libraryID.Bytes())
	if errors.Is(err, sql.ErrNoRows) {
		return library.Library{}, library.ErrNotFound
	}
	if err != nil {
		return library.Library{}, err
	}
	return s.withSources(ctx, r)
}

func (s *Store) withSources(ctx context.Context, r dbgen.Library) (library.Library, error) {
	l := toLibrary(r)
	srcs, err := s.q.ListLibrarySources(ctx, s.r(), r.ID)
	if err != nil {
		return library.Library{}, err
	}
	for _, src := range srcs {
		l.Sources = append(l.Sources, toSource(src))
	}
	return l, nil
}

// CreatePrivateLibrary records an account's own library.
func (s *Store) CreatePrivateLibrary(ctx context.Context, l library.Library, account id.ID) error {
	return s.q.CreateLibrary(ctx, s.w(), dbgen.CreateLibraryParams{ID: l.ID.Bytes(), Name: l.Name, Kind: string(l.Kind), OwnerAccountID: account.Bytes(),
		CreatedAt: ms(l.CreatedAt), UpdatedAt: ms(l.CreatedAt)})
}

// OwnerOf says whose library it is.
func (s *Store) OwnerOf(ctx context.Context, libraryID id.ID) (*id.ID, error) {
	r, err := s.q.GetLibrary(ctx, s.r(), libraryID.Bytes())
	if errors.Is(err, sql.ErrNoRows) {
		return nil, library.ErrNotFound
	}
	if err != nil || r.OwnerAccountID == nil {
		return nil, err
	}
	owner, err := id.FromBytes(r.OwnerAccountID)
	if err != nil {
		return nil, err
	}
	return &owner, nil
}

func (s *Store) CreateSource(ctx context.Context, src library.Source, now time.Time) error {
	err := s.q.CreateSource(ctx, s.w(), dbgen.CreateSourceParams{ID: src.ID.Bytes(), LibraryID: src.LibraryID.Bytes(),
		RootPath: src.Root, State: string(src.State), StateSince: ms(src.StateSince), StateDetail: src.StateDetail,
		Filesystem: src.Filesystem, LastSeenOnlineAt: nullTime(src.LastSeenOnline), CreatedAt: ms(now)})
	if sqlitedb.IsUniqueViolation(err) {
		return &library.Error{Code: "conflict", Status: 409, Msg: "this folder is already a source"}
	}
	return err
}

// MoveSource gives a source another folder.
func (s *Store) MoveSource(ctx context.Context, sourceID id.ID, root string) error {
	_, err := s.w().ExecContext(ctx, `UPDATE library_sources SET root_path = ? WHERE id = ?`, root, sourceID.Bytes())
	return err
}

func (s *Store) AllSources(ctx context.Context) ([]library.Source, error) {
	rows, err := s.q.ListSources(ctx, s.r())
	if err != nil {
		return nil, err
	}
	fed, err := s.federated(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]library.Source, 0, len(rows))
	for _, r := range rows {
		if src := toSource(r); !fed[src.LibraryID] {
			out = append(out, src)
		}
	}
	return out, nil
}

func (s *Store) DeleteSource(ctx context.Context, libraryID, sourceID id.ID) (bool, error) {
	n, err := s.q.DeleteSource(ctx, s.w(), dbgen.DeleteSourceParams{ID: sourceID.Bytes(), LibraryID: libraryID.Bytes()})
	return n == 1, err
}

func (s *Store) UpdateSourceState(ctx context.Context, src library.Source) error {
	return s.q.UpdateSourceState(ctx, s.w(), dbgen.UpdateSourceStateParams{State: string(src.State), StateSince: ms(src.StateSince),
		StateDetail: src.StateDetail, Filesystem: src.Filesystem, LastSeenOnlineAt: nullTime(src.LastSeenOnline), ID: src.ID.Bytes()})
}

// SourceHasFiles: a file of the source is there, or arriving.
func (s *Store) SourceHasFiles(ctx context.Context, sourceID id.ID) (bool, error) {
	var n int
	err := s.r().QueryRowContext(ctx, `SELECT count(*) FROM (SELECT 1 FROM media_files
WHERE source_id = ? AND presence IN ('present', 'settling') LIMIT 1)`, sourceID.Bytes()).Scan(&n)
	return n > 0, err
}

func (s *Store) FileStats(ctx context.Context) (map[id.ID]library.Stats, error) {
	rows, err := s.q.LibraryFileStats(ctx, s.r())
	if err != nil {
		return nil, err
	}
	out := make(map[id.ID]library.Stats, len(rows))
	for _, r := range rows {
		out[mustID(r.LibraryID)] = library.Stats{Files: int(r.Files), Bytes: r.Bytes}
	}
	scans, err := s.q.LibraryLastScans(ctx, s.r())
	if err != nil {
		return nil, err
	}
	for _, r := range scans {
		st, last := out[mustID(r.LibraryID)], at(r.FinishedAt)
		st.LastScan = &last
		out[mustID(r.LibraryID)] = st
	}
	return out, nil
}

// ItemCounts counts the works of each library under an age limit.
func (s *Store) ItemCounts(ctx context.Context, ageLimit int64) (map[id.ID]library.Counts, error) {
	rows, err := s.q.LibraryItemCounts(ctx, s.r(), ageLimit)
	if err != nil {
		return nil, err
	}
	out := make(map[id.ID]library.Counts, len(rows))
	for _, r := range rows {
		out[mustID(r.LibraryID)] = library.Counts{Items: int(r.Items), PendingMatches: int(r.Pending)}
	}
	// Books are no media items (ADR 0073): counted by the same rules.
	more, err := s.r().QueryContext(ctx, `SELECT b.library_id, count(*) FROM books b
WHERE (?1 >= 99 OR (b.age_min IS NOT NULL AND b.age_min <= ?1))
  AND EXISTS (SELECT 1 FROM book_files bf JOIN media_files f ON f.id = bf.file_id WHERE bf.book_id = b.id AND f.presence NOT IN ('missing', 'deleted'))
GROUP BY b.library_id`, ageLimit)
	if err != nil {
		return nil, err
	}
	defer more.Close()
	for more.Next() {
		var lib []byte
		var n int
		if err := more.Scan(&lib, &n); err != nil {
			return nil, err
		}
		c := out[mustID(lib)]
		c.Items += n
		out[mustID(lib)] = c
	}
	return out, more.Err()
}

func (s *Store) CountLibraries(ctx context.Context, ids []id.ID) (int, error) {
	if len(ids) == 0 {
		return 0, nil
	}
	raw := make([][]byte, len(ids))
	for i, x := range ids {
		raw[i] = x.Bytes()
	}
	n, err := s.q.CountLibrariesByIDs(ctx, s.r(), raw)
	return int(n), err
}
