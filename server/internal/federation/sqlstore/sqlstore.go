// Package sqlstore is the SQLite adapter of the federation domain (ADR 0050).
// Besides its own tables, it reads this server's catalogue to say what is
// shared, and writes what a link brings into the catalogue, as linked
// libraries whose source no scan, probe or check sees.
package sqlstore

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"crypto/subtle"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"path"
	"protoflix/server/internal/platform/secretbox"
	"sort"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/federation"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
)

// Store implements federation.Store.
type Store struct {
	db  *sqlitedb.DB
	box *secretbox.Box // seals the secrets of invitations and links; nil keeps them clear (tests)
}

// New returns the store.
func New(db *sqlitedb.DB) *Store { return &Store{db: db} }

var _ federation.Store = (*Store)(nil)

func ms(t time.Time) int64 { return t.UnixMilli() }

func optMs(v sql.NullInt64) *time.Time {
	if !v.Valid {
		return nil
	}
	t := time.UnixMilli(v.Int64).UTC()
	return &t
}

func mustID(b []byte) id.ID {
	v, _ := id.FromBytes(b)
	return v
}

func b2i(b bool) int64 {
	if b {
		return 1
	}
	return 0
}

func idsJSON(ids []id.ID) string {
	hs := make([]string, len(ids))
	for i, v := range ids {
		hs[i] = hex.EncodeToString(v.Bytes())
	}
	b, _ := json.Marshal(hs)
	return string(b)
}

// ---------- Accounts allowed ----------

func (s *Store) Allowed(ctx context.Context, account id.ID) (bool, error) {
	var n int
	err := s.db.Reader().QueryRowContext(ctx, `SELECT count(*) FROM federation_accounts WHERE account_id = ?`, account.Bytes()).Scan(&n)
	return n > 0, err
}

func (s *Store) SetAllowed(ctx context.Context, account id.ID, allowed bool, now time.Time) error {
	if allowed {
		_, err := s.db.Writer().ExecContext(ctx, `INSERT INTO federation_accounts (account_id, granted_at) VALUES (?, ?) ON CONFLICT DO NOTHING`,
			account.Bytes(), ms(now))
		return err
	}
	_, err := s.db.Writer().ExecContext(ctx, `DELETE FROM federation_accounts WHERE account_id = ?`, account.Bytes())
	return err
}

func (s *Store) AllowedAccounts(ctx context.Context) ([]id.ID, error) {
	return s.ids(ctx, `SELECT account_id FROM federation_accounts ORDER BY granted_at`)
}

func (s *Store) ids(ctx context.Context, q string, args ...any) ([]id.ID, error) {
	rows, err := s.db.Reader().QueryContext(ctx, q, args...)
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
		out = append(out, mustID(b))
	}
	return out, rows.Err()
}

// ---------- Invitations ----------

func (s *Store) CreateInvite(ctx context.Context, inv federation.Invite, secretHash []byte) error {
	clear, sealed, err := s.sealInvite(inv.ID, secretHash)
	if err != nil {
		return err
	}
	_, err = s.db.Writer().ExecContext(ctx, `INSERT INTO federation_invites (id, account_id, secret_sha256, secret_sealed, label, expires_at, created_at)
VALUES (?, ?, ?, ?, ?, ?, ?)`, inv.ID.Bytes(), inv.AccountID.Bytes(), clear, sealed, inv.Label, ms(inv.ExpiresAt), ms(inv.CreatedAt))
	return err
}

const inviteCols = `id, account_id, label, expires_at, used_at, link_id, created_at, secret_sha256, secret_sealed`

func (s *Store) scanInvite(sc interface{ Scan(...any) error }) (federation.Invite, error) {
	var inv federation.Invite
	var idb, acc, link, sealed []byte
	var exp, created int64
	var used sql.NullInt64
	if err := sc.Scan(&idb, &acc, &inv.Label, &exp, &used, &link, &created, &inv.SecretHash, &sealed); err != nil {
		return inv, err
	}
	inv.ID, inv.AccountID = mustID(idb), mustID(acc)
	if sealed != nil {
		inv.SecretHash = s.open(sealed, inviteAD(inv.ID))
	}
	inv.ExpiresAt, inv.CreatedAt, inv.UsedAt = time.UnixMilli(exp).UTC(), time.UnixMilli(created).UTC(), optMs(used)
	if link != nil {
		l := mustID(link)
		inv.LinkID = &l
	}
	return inv, nil
}

// Invite returns one invitation, its secret's hash with it.
func (s *Store) Invite(ctx context.Context, inviteID id.ID) (federation.Invite, error) {
	inv, err := s.scanInvite(s.db.Reader().QueryRowContext(ctx, `SELECT `+inviteCols+` FROM federation_invites WHERE id = ?`, inviteID.Bytes()))
	if errors.Is(err, sql.ErrNoRows) {
		return inv, federation.ErrNotFound
	}
	return inv, err
}

func (s *Store) Invites(ctx context.Context, account *id.ID) ([]federation.Invite, error) {
	q, args := `SELECT `+inviteCols+` FROM federation_invites ORDER BY created_at DESC LIMIT 200`, []any{}
	if account != nil {
		q, args = `SELECT `+inviteCols+` FROM federation_invites WHERE account_id = ? ORDER BY created_at DESC LIMIT 200`, []any{account.Bytes()}
	}
	rows, err := s.db.Reader().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []federation.Invite
	for rows.Next() {
		inv, err := s.scanInvite(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inv)
	}
	return out, rows.Err()
}

func (s *Store) DeleteInvite(ctx context.Context, inviteID id.ID, account *id.ID) (bool, error) {
	q, args := `DELETE FROM federation_invites WHERE id = ?`, []any{inviteID.Bytes()}
	if account != nil {
		q, args = q+` AND account_id = ?`, append(args, account.Bytes())
	}
	res, err := s.db.Writer().ExecContext(ctx, q, args...)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

func (s *Store) UseInvite(ctx context.Context, inviteID id.ID, secretHash []byte, l federation.Link, now time.Time) (federation.Invite, error) {
	var inv federation.Invite
	err := s.db.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		inv, err = s.scanInvite(tx.QueryRowContext(ctx, `SELECT `+inviteCols+` FROM federation_invites
WHERE id = ? AND used_at IS NULL AND expires_at > ?`, inviteID.Bytes(), ms(now)))
		if errors.Is(err, sql.ErrNoRows) {
			return federation.ErrInviteUsed
		}
		if err != nil {
			return err
		}
		if len(inv.SecretHash) == 0 || subtle.ConstantTimeCompare(inv.SecretHash, secretHash) != 1 {
			return federation.ErrInviteUsed
		}
		l.AccountID = inv.AccountID
		if err := s.createLink(ctx, tx, l); err != nil {
			return err
		}
		_, err = tx.ExecContext(ctx, `UPDATE federation_invites SET used_at = ?, link_id = ? WHERE id = ?`, ms(now), l.ID.Bytes(), inviteID.Bytes())
		return err
	})
	return inv, err
}

// ---------- Links ----------

func (s *Store) createLink(ctx context.Context, x interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
}, l federation.Link) error {
	addrs, _ := json.Marshal(nonNil(l.Addresses))
	clear, sealed, err := s.sealSeed(l.ID, l.MeetSeed)
	if err != nil {
		return err
	}
	_, err = x.ExecContext(ctx, `INSERT INTO federation_links (id, account_id, peer_key, peer_link_id, peer_name, peer_account_name, peer_addresses,
    label, state, max_streams, transcode_allowed, created_at, updated_at, meet_seed, meet_seed_sealed)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, l.ID.Bytes(), l.AccountID.Bytes(), []byte(l.PeerKey), l.PeerLinkID.Bytes(), l.PeerName, l.PeerAccount,
		string(addrs), l.Label, l.State, l.MaxStreams, b2i(l.Transcode), ms(l.CreatedAt), ms(l.CreatedAt), clear, sealed)
	if err != nil && strings.Contains(err.Error(), "UNIQUE") {
		return federation.ErrAlreadyLinked
	}
	return err
}

func nonNil(a []string) []string {
	if a == nil {
		return []string{}
	}
	return a
}

func (s *Store) CreateLink(ctx context.Context, l federation.Link) error {
	return s.createLink(ctx, s.db.Writer(), l)
}

const linkCols = `id, account_id, peer_key, peer_link_id, peer_name, peer_account_name, peer_addresses, label, state, max_streams,
    max_mbps, transcode_allowed, synced_at, sync_error, last_seen_at, created_at, meet_seed, dead_notified_at, meet_seed_sealed`

func (s *Store) scanLink(sc interface{ Scan(...any) error }) (federation.Link, error) {
	var l federation.Link
	var idb, acc, key, plink []byte
	var addrs string
	var tr int64
	var synced, seen, dead sql.NullInt64
	var created int64
	var sealedSeed []byte
	if err := sc.Scan(&idb, &acc, &key, &plink, &l.PeerName, &l.PeerAccount, &addrs, &l.Label, &l.State, &l.MaxStreams, &l.MaxMbps, &tr,
		&synced, &l.SyncError, &seen, &created, &l.MeetSeed, &dead, &sealedSeed); err != nil {
		return l, err
	}
	l.ID, l.AccountID, l.PeerKey, l.PeerLinkID = mustID(idb), mustID(acc), ed25519.PublicKey(key), mustID(plink)
	if sealedSeed != nil {
		l.MeetSeed = s.open(sealedSeed, seedAD(l.ID))
	}
	_ = json.Unmarshal([]byte(addrs), &l.Addresses)
	l.Transcode, l.SyncedAt, l.LastSeen, l.CreatedAt = tr == 1, optMs(synced), optMs(seen), time.UnixMilli(created).UTC()
	l.DeadNotified = optMs(dead)
	return l, nil
}

func (s *Store) Link(ctx context.Context, linkID id.ID) (federation.Link, error) {
	l, err := s.scanLink(s.db.Reader().QueryRowContext(ctx, `SELECT `+linkCols+` FROM federation_links WHERE id = ?`, linkID.Bytes()))
	if errors.Is(err, sql.ErrNoRows) {
		return l, federation.ErrNotFound
	}
	return l, err
}

func (s *Store) Links(ctx context.Context, account *id.ID) ([]federation.Link, error) {
	q, args := `SELECT `+linkCols+` FROM federation_links ORDER BY created_at`, []any{}
	if account != nil {
		q, args = `SELECT `+linkCols+` FROM federation_links WHERE account_id = ? ORDER BY created_at`, []any{account.Bytes()}
	}
	rows, err := s.db.Reader().QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []federation.Link
	for rows.Next() {
		l, err := s.scanLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) UpdateLink(ctx context.Context, l federation.Link, now time.Time) error {
	addrs, _ := json.Marshal(nonNil(l.Addresses))
	res, err := s.db.Writer().ExecContext(ctx, `UPDATE federation_links SET label = ?, state = ?, max_streams = ?, max_mbps = ?, transcode_allowed = ?,
    peer_addresses = ?, updated_at = ? WHERE id = ?`, l.Label, l.State, l.MaxStreams, l.MaxMbps, b2i(l.Transcode), string(addrs), ms(now), l.ID.Bytes())
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return federation.ErrNotFound
	}
	return nil
}

func (s *Store) Seen(ctx context.Context, linkID id.ID, now time.Time) error {
	_, err := s.db.Writer().ExecContext(ctx, `UPDATE federation_links SET last_seen_at = ?, dead_notified_at = NULL WHERE id = ?`, ms(now), linkID.Bytes())
	return err
}

// DeadNotified keeps when the account was told the other server no longer answers.
func (s *Store) DeadNotified(ctx context.Context, linkID id.ID, at time.Time) error {
	_, err := s.db.Writer().ExecContext(ctx, `UPDATE federation_links SET dead_notified_at = ? WHERE id = ?`, ms(at), linkID.Bytes())
	return err
}

func (s *Store) SetPeerName(ctx context.Context, linkID id.ID, name string) error {
	_, err := s.db.Writer().ExecContext(ctx, `UPDATE federation_links SET peer_name = ? WHERE id = ?`, name, linkID.Bytes())
	return err
}

func (s *Store) SetSync(ctx context.Context, linkID id.ID, at time.Time, syncErr string) error {
	_, err := s.db.Writer().ExecContext(ctx, `UPDATE federation_links SET synced_at = ?, sync_error = ? WHERE id = ?`, ms(at), syncErr, linkID.Bytes())
	return err
}

func (s *Store) CatalogTag(ctx context.Context, linkID id.ID) (string, error) {
	var tag string
	err := s.db.Reader().QueryRowContext(ctx, `SELECT catalog_tag FROM federation_links WHERE id = ?`, linkID.Bytes()).Scan(&tag)
	if errors.Is(err, sql.ErrNoRows) {
		return "", federation.ErrNotFound
	}
	return tag, err
}

func (s *Store) SetCatalogTag(ctx context.Context, linkID id.ID, tag string) error {
	_, err := s.db.Writer().ExecContext(ctx, `UPDATE federation_links SET catalog_tag = ? WHERE id = ?`, tag, linkID.Bytes())
	return err
}

func (s *Store) DeleteLink(ctx context.Context, linkID id.ID) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		libs, err := txIDs(ctx, tx, `SELECT library_id FROM federation_libraries WHERE link_id = ?`, linkID.Bytes())
		if err != nil {
			return err
		}
		for _, l := range libs {
			if err := dropLibrary(ctx, tx, l); err != nil {
				return err
			}
		}
		res, err := tx.ExecContext(ctx, `DELETE FROM federation_links WHERE id = ?`, linkID.Bytes())
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return federation.ErrNotFound
		}
		return nil
	})
}

func txIDs(ctx context.Context, tx *sql.Tx, q string, args ...any) ([]id.ID, error) {
	rows, err := tx.QueryContext(ctx, q, args...)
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
		out = append(out, mustID(b))
	}
	return out, rows.Err()
}

// dropLibrary removes a received library and all it holds.
func dropLibrary(ctx context.Context, tx *sql.Tx, libraryID id.ID) error {
	for _, q := range []string{
		sqlitedb.SearchForgetLibraryWords,
		sqlitedb.SearchForgetLibraryTrigrams,
		sqlitedb.SearchForgetLibraryKeys,
		`DELETE FROM media_files WHERE source_id IN (SELECT id FROM library_sources WHERE library_id = ?)`,
		`DELETE FROM libraries WHERE id = ?`,
	} {
		if _, err := tx.ExecContext(ctx, q, libraryID.Bytes()); err != nil {
			return err
		}
	}
	return nil
}

// ---------- Grants and viewers ----------

func (s *Store) Grants(ctx context.Context, linkID id.ID) ([]federation.Grant, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT scope, target_id, level FROM federation_grants WHERE link_id = ? ORDER BY scope, target_id`, linkID.Bytes())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []federation.Grant
	for rows.Next() {
		var g federation.Grant
		var t []byte
		var lv string
		if err := rows.Scan(&g.Scope, &t, &lv); err != nil {
			return nil, err
		}
		g.Target, g.Level = mustID(t), federation.Level(lv)
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) PutGrants(ctx context.Context, linkID id.ID, gs []federation.Grant, now time.Time) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM federation_grants WHERE link_id = ?`, linkID.Bytes()); err != nil {
			return err
		}
		for _, g := range gs {
			if _, err := tx.ExecContext(ctx, `INSERT INTO federation_grants (link_id, scope, target_id, level, updated_at) VALUES (?, ?, ?, ?, ?)`,
				linkID.Bytes(), g.Scope, g.Target.Bytes(), string(g.Level), ms(now)); err != nil {
				return err
			}
		}
		return nil
	})
}

func (s *Store) Viewers(ctx context.Context, linkID id.ID) ([]id.ID, error) {
	return s.ids(ctx, `SELECT account_id FROM federation_viewers WHERE link_id = ?`, linkID.Bytes())
}

func (s *Store) SetViewers(ctx context.Context, linkID id.ID, accounts []id.ID) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `DELETE FROM federation_viewers WHERE link_id = ?`, linkID.Bytes()); err != nil {
			return err
		}
		for _, a := range accounts {
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO federation_viewers (link_id, account_id) VALUES (?, ?)`, linkID.Bytes(), a.Bytes()); err != nil {
				return err
			}
		}
		return nil
	})
}

// ---------- Holder side ----------

func (s *Store) Place(ctx context.Context, itemID id.ID) (federation.Place, error) {
	var p federation.Place
	var idb, root, lib []byte
	var age sql.NullInt64
	var fed int
	err := s.db.Reader().QueryRowContext(ctx, `
SELECT i.id, i.root_id, i.library_id, i.kind, r.age_min, EXISTS (SELECT 1 FROM federation_libraries f WHERE f.library_id = i.library_id)
FROM media_items i JOIN media_items r ON r.id = i.root_id WHERE i.id = ?`, itemID.Bytes()).Scan(&idb, &root, &lib, &p.Kind, &age, &fed)
	if errors.Is(err, sql.ErrNoRows) {
		return p, federation.ErrNotFound
	}
	if err != nil {
		return p, err
	}
	p.ItemID, p.RootID, p.LibraryID, p.Federated = mustID(idb), mustID(root), mustID(lib), fed == 1
	if age.Valid {
		p.AgeMin = &age.Int64
	}
	return p, nil
}

func (s *Store) ArtworkItem(ctx context.Context, artID id.ID) (id.ID, error) {
	var b []byte
	err := s.db.Reader().QueryRowContext(ctx, `SELECT item_id FROM artwork_assets WHERE id = ?`, artID.Bytes()).Scan(&b)
	if errors.Is(err, sql.ErrNoRows) {
		return id.ID{}, federation.ErrNotFound
	}
	return mustID(b), err
}

type itemRow struct {
	id, lib, parent, root   id.ID
	hasParent               bool
	kind, title, sort, orig string
	syn, genres             string
	index, year, age        sql.NullInt64
	added                   int64
}

func (s *Store) Export(ctx context.Context, visible []id.ID, gs []federation.Grant, ageLimit int64) (federation.Catalog, error) {
	db := s.db.Reader()
	vis := map[id.ID]bool{}
	for _, l := range visible {
		vis[l] = true
	}
	libLevel, itemLevel := map[id.ID]federation.Level{}, map[id.ID]federation.Level{}
	for _, g := range gs {
		if g.Scope == federation.ScopeLibrary {
			libLevel[g.Target] = g.Level
		} else {
			itemLevel[g.Target] = g.Level
		}
	}
	cat := federation.Catalog{Libraries: []federation.CatalogLibrary{}, Items: []federation.CatalogItem{}}
	// The libraries this server holds (none received), of a kind a link carries.
	type libInfo struct {
		name, kind string
	}
	libs := map[id.ID]libInfo{}
	rows, err := db.QueryContext(ctx, `SELECT l.id, l.name, l.kind FROM libraries l
WHERE l.kind IN ('movies', 'series') AND l.owner_account_id IS NULL AND NOT EXISTS (SELECT 1 FROM federation_libraries f WHERE f.library_id = l.id)`)
	if err != nil {
		return cat, err
	}
	for rows.Next() {
		var b []byte
		var li libInfo
		if err := rows.Scan(&b, &li.name, &li.kind); err != nil {
			rows.Close()
			return cat, err
		}
		if l := mustID(b); vis[l] {
			libs[l] = li
		}
	}
	rows.Close()
	// Roots: works of shared libraries, and works shared alone.
	var libIDs []id.ID
	for l := range libs {
		libIDs = append(libIDs, l)
	}
	roots := map[id.ID]federation.Level{}
	tops, err := s.items(ctx, `WHERE i.parent_id IS NULL AND i.kind IN ('movie', 'series') AND i.library_id IN (SELECT unhex(value) FROM json_each(?))
  AND EXISTS (SELECT 1 FROM media_items d JOIN editions e ON e.item_id = d.id JOIN media_versions v ON v.edition_id = e.id
              JOIN media_files f ON f.version_id = v.id WHERE d.root_id = i.id AND f.presence = 'present')`, idsJSON(libIDs))
	if err != nil {
		return cat, err
	}
	usedLibs := map[id.ID]bool{}
	var keep []itemRow
	for _, it := range tops {
		lv, ok := itemLevel[it.id]
		if !ok {
			lv, ok = libLevel[it.lib]
		}
		if !ok || lv == federation.LevelNone {
			continue
		}
		if ageLimit < 99 && (!it.age.Valid || it.age.Int64 > ageLimit) {
			continue
		}
		roots[it.id] = lv
		usedLibs[it.lib] = true
		keep = append(keep, it)
	}
	for l := range usedLibs {
		lv, ok := libLevel[l]
		if !ok || lv == federation.LevelNone {
			lv = federation.LevelView
		}
		cat.Libraries = append(cat.Libraries, federation.CatalogLibrary{ID: id.Encode(id.Library, l), Name: libs[l].name, Kind: libs[l].kind, Level: lv})
	}
	sort.Slice(cat.Libraries, func(a, b int) bool { return cat.Libraries[a].ID < cat.Libraries[b].ID })
	// Every item under those roots, by batches.
	rootIDs := make([]id.ID, 0, len(keep))
	for _, it := range keep {
		rootIDs = append(rootIDs, it.id)
	}
	for start := 0; start < len(rootIDs); start += 400 {
		batch := rootIDs[start:min(start+400, len(rootIDs))]
		items, err := s.items(ctx, `WHERE i.root_id IN (SELECT unhex(value) FROM json_each(?))`, idsJSON(batch))
		if err != nil {
			return cat, err
		}
		// Parents first: series, seasons, episodes.
		depth := map[string]int{"movie": 0, "series": 0, "season": 1, "episode": 2}
		sort.SliceStable(items, func(a, b int) bool { return depth[items[a].kind] < depth[items[b].kind] })
		ids := make([]id.ID, len(items))
		for i, it := range items {
			ids[i] = it.id
		}
		ext, err := s.externalIDs(ctx, ids)
		if err != nil {
			return cat, err
		}
		arts, err := s.artworkOf(ctx, ids)
		if err != nil {
			return cat, err
		}
		files, err := s.filesOf(ctx, ids)
		if err != nil {
			return cat, err
		}
		for _, it := range items {
			ci := federation.CatalogItem{ID: id.Encode(id.Item, it.id), Library: id.Encode(id.Library, it.lib), Kind: it.kind,
				Title: it.title, SortTitle: it.sort, OriginalTitle: it.orig, Synopsis: it.syn, AddedAt: it.added,
				Level: roots[it.root], IDs: ext[it.id], Artwork: arts[it.id], Files: files[it.id], Genres: []string{}}
			_ = json.Unmarshal([]byte(it.genres), &ci.Genres)
			if it.hasParent {
				ci.Parent = id.Encode(id.Item, it.parent)
			}
			if it.index.Valid {
				v := it.index.Int64
				ci.Index = &v
			}
			if it.year.Valid {
				v := it.year.Int64
				ci.Year = &v
			}
			if it.age.Valid {
				v := it.age.Int64
				ci.AgeMin = &v
			}
			cat.Items = append(cat.Items, ci)
		}
	}
	return cat, nil
}

func (s *Store) items(ctx context.Context, where string, args ...any) ([]itemRow, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT i.id, i.library_id, i.parent_id, i.root_id, i.kind, i.title, i.sort_title, i.original_title,
    i.synopsis, i.genres, i.index_number, i.year, i.age_min, i.added_at FROM media_items i `+where, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []itemRow
	for rows.Next() {
		var r itemRow
		var idb, lib, parent, root []byte
		if err := rows.Scan(&idb, &lib, &parent, &root, &r.kind, &r.title, &r.sort, &r.orig, &r.syn, &r.genres, &r.index, &r.year, &r.age, &r.added); err != nil {
			return nil, err
		}
		r.id, r.lib, r.root = mustID(idb), mustID(lib), mustID(root)
		if parent != nil {
			r.parent, r.hasParent = mustID(parent), true
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) externalIDs(ctx context.Context, items []id.ID) (map[id.ID]map[string]string, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT item_id, provider, external_id FROM external_ids WHERE item_id IN (SELECT unhex(value) FROM json_each(?))`, idsJSON(items))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[id.ID]map[string]string{}
	for rows.Next() {
		var b []byte
		var p, v string
		if err := rows.Scan(&b, &p, &v); err != nil {
			return nil, err
		}
		it := mustID(b)
		if out[it] == nil {
			out[it] = map[string]string{}
		}
		out[it][p] = v
	}
	return out, rows.Err()
}

func (s *Store) artworkOf(ctx context.Context, items []id.ID) (map[id.ID][]federation.CatalogArtwork, error) {
	// The image shown: the locked one, else the first by source.
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT id, item_id, kind FROM artwork_assets WHERE item_id IN (SELECT unhex(value) FROM json_each(?))
ORDER BY item_id, kind, locked DESC, source, id`, idsJSON(items))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[id.ID][]federation.CatalogArtwork{}
	seen := map[[2]string]bool{}
	for rows.Next() {
		var a, it []byte
		var kind string
		if err := rows.Scan(&a, &it, &kind); err != nil {
			return nil, err
		}
		item := mustID(it)
		k := [2]string{item.String(), kind}
		if seen[k] {
			continue
		}
		seen[k] = true
		out[item] = append(out[item], federation.CatalogArtwork{ID: id.Encode(id.Artwork, mustID(a)), Kind: kind})
	}
	return out, rows.Err()
}

func (s *Store) filesOf(ctx context.Context, items []id.ID) (map[id.ID][]federation.CatalogFile, error) {
	db := s.db.Reader()
	rows, err := db.QueryContext(ctx, `
SELECT e.item_id, f.id, f.size_bytes, f.mtime, a.container, a.duration_ms, a.bit_rate
FROM editions e JOIN media_versions v ON v.edition_id = e.id
JOIN media_files f ON f.version_id = v.id AND f.presence = 'present'
JOIN library_sources src ON src.id = f.source_id
JOIN media_analyses a ON a.file_id = f.id AND a.status = 'ok'
WHERE e.item_id IN (SELECT unhex(value) FROM json_each(?))
ORDER BY e.item_id, e.label, v.created_at, f.id`, idsJSON(items))
	if err != nil {
		return nil, err
	}
	out := map[id.ID][]federation.CatalogFile{}
	pos := map[id.ID][2]any{}
	var fileIDs []id.ID
	for rows.Next() {
		var it, fb []byte
		var cf federation.CatalogFile
		if err := rows.Scan(&it, &fb, &cf.Size, &cf.MTime, &cf.Container, &cf.DurationMs, &cf.BitRate); err != nil {
			rows.Close()
			return nil, err
		}
		item, fid := mustID(it), mustID(fb)
		cf.ID, cf.Streams = id.Encode(id.File, fid), []federation.Stream{}
		out[item] = append(out[item], cf)
		pos[fid] = [2]any{item, len(out[item]) - 1}
		fileIDs = append(fileIDs, fid)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(fileIDs) == 0 {
		return out, nil
	}
	srows, err := db.QueryContext(ctx, `SELECT file_id, stream_index, kind, codec, profile, level, bit_rate, width, height, frame_rate, bit_depth, pix_fmt,
    color_primaries, color_transfer, color_space, color_range, hdr, dv_profile, hdr_peak_nits, interlaced, channels, channel_layout, sample_rate,
    language, title, is_default, is_forced, hearing_impaired, subtitle_format
FROM media_streams WHERE file_id IN (SELECT unhex(value) FROM json_each(?)) ORDER BY file_id, stream_index`, idsJSON(fileIDs))
	if err != nil {
		return nil, err
	}
	defer srows.Close()
	for srows.Next() {
		var fb []byte
		var st federation.Stream
		var inter, def, forced, hi int64
		if err := srows.Scan(&fb, &st.Index, &st.Kind, &st.Codec, &st.Profile, &st.Level, &st.BitRate, &st.Width, &st.Height, &st.FrameRate,
			&st.BitDepth, &st.PixFmt, &st.ColorPrimaries, &st.ColorTransfer, &st.ColorSpace, &st.ColorRange, &st.HDR, &st.DVProfile,
			&st.HDRPeakNits, &inter, &st.Channels, &st.ChannelLayout, &st.SampleRate, &st.Language, &st.Title, &def, &forced, &hi,
			&st.SubtitleFormat); err != nil {
			return nil, err
		}
		st.Interlaced, st.Default, st.Forced, st.HearingImpaired = inter == 1, def == 1, forced == 1, hi == 1
		p := pos[mustID(fb)]
		item, i := p[0].(id.ID), p[1].(int)
		out[item][i].Streams = append(out[item][i].Streams, st)
	}
	if err := srows.Err(); err != nil {
		return nil, err
	}
	at := func(fb []byte) *federation.CatalogFile {
		p := pos[mustID(fb)]
		return &out[p[0].(id.ID)][p[1].(int)]
	}
	crows, err := db.QueryContext(ctx, `SELECT file_id, start_ms, end_ms, title FROM media_chapters
WHERE file_id IN (SELECT unhex(value) FROM json_each(?)) ORDER BY file_id, position`, idsJSON(fileIDs))
	if err != nil {
		return nil, err
	}
	defer crows.Close()
	for crows.Next() {
		var fb []byte
		var c federation.CatalogChapter
		if err := crows.Scan(&fb, &c.StartMs, &c.EndMs, &c.Title); err != nil {
			return nil, err
		}
		f := at(fb)
		f.Chapters = append(f.Chapters, c)
	}
	if err := crows.Err(); err != nil {
		return nil, err
	}
	mrows, err := db.QueryContext(ctx, `SELECT file_id, kind, start_ms, end_ms FROM media_markers
WHERE file_id IN (SELECT unhex(value) FROM json_each(?)) ORDER BY file_id, start_ms`, idsJSON(fileIDs))
	if err != nil {
		return nil, err
	}
	defer mrows.Close()
	for mrows.Next() {
		var fb []byte
		var m federation.CatalogMarker
		if err := mrows.Scan(&fb, &m.Kind, &m.StartMs, &m.EndMs); err != nil {
			return nil, err
		}
		f := at(fb)
		f.Markers = append(f.Markers, m)
	}
	return out, mrows.Err()
}

// CopyFiles lists the files of a work, a season or an episode, and the
// manifest of their copy: the work's name, the files under it.
func (s *Store) CopyFiles(ctx context.Context, itemID id.ID) ([]federation.SourceFile, federation.CopyManifest, error) {
	db := s.db.Reader()
	var man federation.CopyManifest
	var year sql.NullInt64
	var kind string
	var index, parentIndex int64
	err := db.QueryRowContext(ctx, `SELECT r.title, r.year, r.kind, i.kind, coalesce(i.index_number, 0), coalesce(p.index_number, 0)
FROM media_items i JOIN media_items r ON r.id = i.root_id LEFT JOIN media_items p ON p.id = i.parent_id
WHERE i.id = ? AND i.kind IN ('movie', 'series', 'season', 'episode')`, itemID.Bytes()).Scan(&man.Title, &year, &man.Kind, &kind, &index, &parentIndex)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, man, federation.ErrNotFound
	}
	if err != nil {
		return nil, man, err
	}
	if year.Valid {
		man.Year = &year.Int64
	}
	switch kind {
	case "season":
		man.Label = man.Title + " · S" + pad2(index)
	case "episode":
		man.Label = man.Title + " · S" + pad2(parentIndex) + "E" + pad2(index)
	}
	rows, err := db.QueryContext(ctx, `
SELECT src.root_path, f.rel_path, f.size_bytes, f.mtime, i.kind, coalesce(p.index_number, 0), coalesce(i.index_number, 0),
       CASE WHEN c.state = 'ok' AND c.size_bytes = f.size_bytes THEN lower(hex(c.digest)) ELSE '' END
FROM media_items i
LEFT JOIN media_items p ON p.id = i.parent_id
JOIN editions e ON e.item_id = i.id JOIN media_versions v ON v.edition_id = e.id
JOIN media_files f ON f.version_id = v.id AND f.presence = 'present'
JOIN library_sources src ON src.id = f.source_id AND src.state = 'online'
LEFT JOIN file_checksums c ON c.file_id = f.id
WHERE (i.id = ?1 OR i.parent_id = ?1 OR i.root_id = ?1) AND i.kind IN ('movie', 'episode')
ORDER BY coalesce(p.index_number, 0), coalesce(i.index_number, 0), f.id`, itemID.Bytes())
	if err != nil {
		return nil, man, err
	}
	defer rows.Close()
	var out []federation.SourceFile
	used := map[string]bool{}
	for rows.Next() {
		var f federation.SourceFile
		var kind string
		var season, episode int64
		if err := rows.Scan(&f.Root, &f.RelPath, &f.Size, &f.MTime, &kind, &season, &episode, &f.SHA256); err != nil {
			return nil, man, err
		}
		base := path.Base(strings.ReplaceAll(f.RelPath, "\\", "/"))
		dest := base
		if kind == "episode" {
			dest = "Saison " + pad2(season) + "/" + base
		}
		if used[dest] { // the same name twice: the second keeps both apart
			dest = strings.TrimSuffix(dest, path.Ext(dest)) + " (" + strconv.Itoa(len(out)) + ")" + path.Ext(dest)
		}
		used[dest] = true
		f.Dest = dest
		out = append(out, f)
		man.Files = append(man.Files, federation.CopyFile{Path: dest, Size: f.Size, MTime: f.MTime, SHA256: f.SHA256})
	}
	return out, man, rows.Err()
}

func pad2(n int64) string {
	if n < 10 && n >= 0 {
		return "0" + strconv.FormatInt(n, 10)
	}
	return strconv.FormatInt(n, 10)
}

// ---------- Receiving side ----------

func (s *Store) RemoteOf(ctx context.Context, kind string, localID id.ID) (federation.Remote, error) {
	var r federation.Remote
	var l, rem []byte
	var lv string
	err := s.db.Reader().QueryRowContext(ctx, `SELECT link_id, remote_id, level FROM federation_ids WHERE kind = ? AND local_id = ?`, kind, localID.Bytes()).Scan(&l, &rem, &lv)
	if errors.Is(err, sql.ErrNoRows) {
		return r, federation.ErrNotFound
	}
	r.LinkID, r.RemoteID, r.Level = mustID(l), mustID(rem), federation.Level(lv)
	return r, err
}

// Import writes what a link shares into the catalogue (ADR 0050, section 2).
func (s *Store) ImportPage(ctx context.Context, l federation.Link, c federation.Catalog, now time.Time, st *federation.ImportState, last bool) error {
	return s.db.WithTx(ctx, func(tx *sql.Tx) error { return importCatalog(ctx, tx, l, c, now, st, last) })
}

type fedLib struct {
	local, source id.ID
}

// priorIDs is what a link brought before a reading: local ids, and what each entry was
// when written.
type priorIDs struct {
	known   map[[2]string]id.ID
	digests map[[2]string][]byte
}

func readPrior(ctx context.Context, tx *sql.Tx, link []byte) (*priorIDs, error) {
	p := &priorIDs{known: map[[2]string]id.ID{}, digests: map[[2]string][]byte{}}
	rows, err := tx.QueryContext(ctx, `SELECT kind, remote_id, local_id, digest FROM federation_ids WHERE link_id = ?`, link)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		var rem, loc, dg []byte
		if err := rows.Scan(&kind, &rem, &loc, &dg); err != nil {
			return nil, err
		}
		k := [2]string{kind, hex.EncodeToString(rem)}
		p.known[k] = mustID(loc)
		if dg != nil {
			p.digests[k] = dg
		}
	}
	return p, rows.Err()
}

func importCatalog(ctx context.Context, tx *sql.Tx, l federation.Link, c federation.Catalog, now time.Time, st *federation.ImportState, last bool) error {
	link := l.ID.Bytes()
	t := ms(now)
	// What the link brought before this reading: read on the first page, kept over the
	// others. What a page writes is not added; each page holds whole works, and the
	// sweep after the last page only looks for what was known before and not seen.
	prior, ok := st.Prior.(*priorIDs)
	if !ok {
		var err error
		if prior, err = readPrior(ctx, tx, link); err != nil {
			return err
		}
		st.Prior = prior
	}
	known, digests := prior.known, prior.digests
	libs := map[string]fedLib{} // by remote id (hex)
	rows, err := tx.QueryContext(ctx, `SELECT f.remote_id, f.library_id, s.id FROM federation_libraries f JOIN library_sources s ON s.library_id = f.library_id WHERE f.link_id = ?`, link)
	if err != nil {
		return err
	}
	for rows.Next() {
		var rem, lib, src []byte
		if err := rows.Scan(&rem, &lib, &src); err != nil {
			rows.Close()
			return err
		}
		libs[hex.EncodeToString(rem)] = fedLib{local: mustID(lib), source: mustID(src)}
	}
	rows.Close()

	// Libraries.
	keepLibs := map[string]bool{}
	for _, cl := range c.Libraries {
		rem, err := id.Decode(id.Library, cl.ID)
		if err != nil || (cl.Kind != "movies" && cl.Kind != "series") || !cl.Level.Valid() || cl.Level == federation.LevelNone {
			continue
		}
		key := hex.EncodeToString(rem.Bytes())
		keepLibs[key] = true
		name := strings.TrimSpace(cl.Name)
		if r := []rune(name); len(r) > 80 {
			name = string(r[:80])
		}
		if name == "" {
			name = "?"
		}
		if fl, ok := libs[key]; ok {
			if _, err := tx.ExecContext(ctx, `UPDATE federation_libraries SET name = ?, level = ? WHERE library_id = ?`, name, string(cl.Level), fl.local.Bytes()); err != nil {
				return err
			}
			continue
		}
		fl := fedLib{local: id.New(), source: id.New()}
		if _, err := tx.ExecContext(ctx, `INSERT INTO libraries (id, name, kind, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
			fl.local.Bytes(), "federation "+hex.EncodeToString(fl.local.Bytes()), cl.Kind, t, t); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO library_sources (id, library_id, root_path, state, state_since, filesystem, last_seen_online_at, created_at)
VALUES (?, ?, ?, 'online', ?, 'federation', ?, ?)`, fl.source.Bytes(), fl.local.Bytes(), federation.SourceRoot(l.ID, rem), t, t, t); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO federation_libraries (library_id, link_id, remote_id, name, level) VALUES (?, ?, ?, ?, ?)`,
			fl.local.Bytes(), link, rem.Bytes(), name, string(cl.Level)); err != nil {
			return err
		}
		libs[key] = fl
	}
	for key, fl := range libs {
		if !keepLibs[key] {
			if err := dropLibrary(ctx, tx, fl.local); err != nil {
				return err
			}
			delete(libs, key)
		}
	}

	// Works, seasons, episodes; parents come first.
	seenItems, seenFiles := st.Items, st.Files // over the pages
	localOf := map[string]id.ID{}              // remote public id → local
	rootOf := map[id.ID]id.ID{}
	libOf := map[id.ID]id.ID{}
	for _, ci := range c.Items {
		rem, err := id.Decode(id.Item, ci.ID)
		if err != nil {
			continue
		}
		remLib, err := id.Decode(id.Library, ci.Library)
		if err != nil {
			continue
		}
		fl, ok := libs[hex.EncodeToString(remLib.Bytes())]
		if !ok {
			continue
		}
		top := ci.Parent == ""
		if top != (ci.Kind == "movie" || ci.Kind == "series") || (ci.Kind != "movie" && ci.Kind != "series" && ci.Kind != "season" && ci.Kind != "episode") {
			continue
		}
		var parent, root id.ID
		if !top {
			p, ok := localOf[ci.Parent]
			if !ok || ci.Index == nil {
				continue
			}
			if libOf[p] != fl.local {
				continue
			}
			parent, root = p, rootOf[p]
		}
		title := clipText(ci.Title, 300)
		if title == "" {
			continue
		}
		sortTitle := clipText(ci.SortTitle, 300)
		if sortTitle == "" {
			sortTitle = strings.ToLower(title)
		}
		genres := ci.Genres
		if genres == nil {
			genres = []string{}
		}
		if len(genres) > 20 {
			genres = genres[:20]
		}
		// Each name clipped too: they go into the search words (audit V1, 6.1).
		kept := make([]string, 0, len(genres))
		for _, g := range genres {
			if g = clipText(g, 64); g != "" {
				kept = append(kept, g)
			}
		}
		genres = kept
		gj, _ := json.Marshal(genres)
		var age any
		if ci.AgeMin != nil && (*ci.AgeMin == 0 || *ci.AgeMin == 10 || *ci.AgeMin == 12 || *ci.AgeMin == 16 || *ci.AgeMin == 18) {
			age = *ci.AgeMin
		}
		var year any
		if ci.Year != nil && *ci.Year >= 1880 && *ci.Year <= 2200 {
			year = *ci.Year
		}
		var index any
		if ci.Index != nil {
			index = *ci.Index
		}
		lv := ci.Level
		if !lv.Valid() || lv == federation.LevelNone {
			lv = federation.LevelView
		}
		key := [2]string{"item", hex.EncodeToString(rem.Bytes())}
		local, exists := known[key]
		// The same as when written: nothing to write, only to keep.
		raw, _ := json.Marshal(ci)
		sum := sha256.Sum256(raw)
		digest := sum[:16]
		if exists && bytes.Equal(digests[key], digest) {
			if top {
				root = local
			}
			localOf[ci.ID], rootOf[local], libOf[local] = local, root, fl.local
			seenItems[local] = true
			for _, cf := range ci.Files {
				if fr, err := id.Decode(id.File, cf.ID); err == nil {
					if lf, ok := known[[2]string{"file", hex.EncodeToString(fr.Bytes())}]; ok {
						seenFiles[lf] = true
					}
				}
			}
			continue
		}
		if exists {
			var lib []byte
			err := tx.QueryRowContext(ctx, `SELECT library_id FROM media_items WHERE id = ?`, local.Bytes()).Scan(&lib)
			if errors.Is(err, sql.ErrNoRows) || (err == nil && mustID(lib) != fl.local) {
				if err == nil {
					if _, err := tx.ExecContext(ctx, `DELETE FROM media_items WHERE id = ?`, local.Bytes()); err != nil {
						return err
					}
				}
				exists = false
			} else if err != nil {
				return err
			}
		}
		if !exists {
			local = id.New()
		}
		if top {
			root = local
		}
		var parentArg any
		if !top {
			parentArg = parent.Bytes()
		}
		matchKey := ""
		if top {
			matchKey = "federation:" + hex.EncodeToString(rem.Bytes())
		}
		if exists {
			_, err = tx.ExecContext(ctx, `UPDATE media_items SET title = ?, sort_title = ?, original_title = ?, year = ?, synopsis = ?, age_min = ?,
    genres = ?, index_number = ?, updated_at = ? WHERE id = ?`, title, sortTitle, clipText(ci.OriginalTitle, 300), year, clipText(ci.Synopsis, 8000), age,
				string(gj), index, t, local.Bytes())
		} else {
			added := ci.AddedAt
			if added <= 0 {
				added = t
			}
			_, err = tx.ExecContext(ctx, `INSERT INTO media_items (id, library_id, kind, parent_id, root_id, index_number, match_key, title, sort_title,
    original_title, year, synopsis, age_min, genres, match_state, added_at, created_at, updated_at, provider_checked_at)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 'auto', ?, ?, ?, ?)`, local.Bytes(), fl.local.Bytes(), ci.Kind, parentArg, root.Bytes(), index, matchKey,
				title, sortTitle, clipText(ci.OriginalTitle, 300), year, clipText(ci.Synopsis, 8000), age, string(gj), added, t, t, t)
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO federation_ids (link_id, kind, remote_id, local_id, level, digest) VALUES (?, 'item', ?, ?, ?, ?)
ON CONFLICT (link_id, kind, remote_id) DO UPDATE SET local_id = excluded.local_id, level = excluded.level, digest = excluded.digest`,
			link, rem.Bytes(), local.Bytes(), string(lv), digest); err != nil {
			return err
		}
		localOf[ci.ID], rootOf[local], libOf[local] = local, root, fl.local
		seenItems[local] = true
		// Identifiers at providers.
		if _, err := tx.ExecContext(ctx, `DELETE FROM external_ids WHERE item_id = ?`, local.Bytes()); err != nil {
			return err
		}
		for p, v := range ci.IDs {
			if (p == "tmdb" || p == "imdb" || p == "tvdb") && v != "" && len(v) <= 32 {
				if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO external_ids (item_id, library_id, provider, external_id) VALUES (?, ?, ?, ?)`,
					local.Bytes(), fl.local.Bytes(), p, v); err != nil {
					return err
				}
			}
		}
		// Images: fetched from the other server when shown.
		kinds := map[string]bool{}
		for _, a := range ci.Artwork {
			art, err := id.Decode(id.Artwork, a.ID)
			if err != nil || kinds[a.Kind] || !validArtKind(a.Kind) {
				continue
			}
			kinds[a.Kind] = true
			rp := "/" + hex.EncodeToString(l.ID.Bytes()) + "/" + hex.EncodeToString(art.Bytes())
			if _, err := tx.ExecContext(ctx, `INSERT INTO artwork_assets (id, item_id, kind, source, remote_path, created_at) VALUES (?, ?, ?, 'federation', ?, ?)
ON CONFLICT (item_id, kind, source) DO UPDATE SET remote_path = excluded.remote_path`, id.New().Bytes(), local.Bytes(), a.Kind, rp, t); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM artwork_assets WHERE item_id = ? AND source = 'federation' AND kind NOT IN (SELECT value FROM json_each(?))`,
			local.Bytes(), kindsJSON(kinds)); err != nil {
			return err
		}
		// Files of a film or an episode.
		if ci.Kind == "movie" || ci.Kind == "episode" {
			if err := importFiles(ctx, tx, l, fl, local, ci.Files, known, seenFiles, t); err != nil {
				return err
			}
		}
		if top {
			if err := indexItem(ctx, tx, local, !exists, title, clipText(ci.OriginalTitle, 300), genres); err != nil {
				return err
			}
		}
	}
	if !last {
		return nil
	}
	// What is no longer shared goes, once every page is in.
	for key, local := range known {
		switch key[0] {
		case "item":
			if !seenItems[local] {
				for _, q := range []string{sqlitedb.SearchForgetWords, sqlitedb.SearchForgetTrigrams, `DELETE FROM search_keys WHERE item_id = ?`, `DELETE FROM media_items WHERE id = ?`} {
					if _, err := tx.ExecContext(ctx, q, local.Bytes()); err != nil {
						return err
					}
				}
			}
		case "file":
			if !seenFiles[local] {
				if _, err := tx.ExecContext(ctx, `DELETE FROM media_files WHERE id = ?`, local.Bytes()); err != nil {
					return err
				}
			}
		}
	}
	for _, q := range []string{
		`DELETE FROM federation_ids WHERE link_id = ?1 AND kind = 'item' AND NOT EXISTS (SELECT 1 FROM media_items i WHERE i.id = federation_ids.local_id)`,
		`DELETE FROM federation_ids WHERE link_id = ?1 AND kind = 'file' AND NOT EXISTS (SELECT 1 FROM media_files f WHERE f.id = federation_ids.local_id)`,
		`DELETE FROM media_versions WHERE id IN (SELECT v.id FROM media_versions v JOIN editions e ON e.id = v.edition_id
             JOIN media_items i ON i.id = e.item_id JOIN federation_libraries fl ON fl.library_id = i.library_id
             WHERE fl.link_id = ?1 AND NOT EXISTS (SELECT 1 FROM media_files f WHERE f.version_id = v.id))`,
	} {
		if _, err := tx.ExecContext(ctx, q, link); err != nil {
			return err
		}
	}
	return nil
}

func validArtKind(k string) bool {
	return k == "poster" || k == "backdrop" || k == "logo" || k == "still" || k == "thumb"
}

func kindsJSON(m map[string]bool) string {
	ks := make([]string, 0, len(m))
	for k := range m {
		ks = append(ks, k)
	}
	b, _ := json.Marshal(ks)
	return string(b)
}

func clipText(s string, n int) string {
	s = strings.TrimSpace(strings.ToValidUTF8(s, ""))
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}

func importFiles(ctx context.Context, tx *sql.Tx, l federation.Link, fl fedLib, item id.ID, files []federation.CatalogFile,
	known map[[2]string]id.ID, seen map[id.ID]bool, t int64) error {
	var edition []byte
	err := tx.QueryRowContext(ctx, `SELECT id FROM editions WHERE item_id = ? AND label = ''`, item.Bytes()).Scan(&edition)
	if errors.Is(err, sql.ErrNoRows) {
		edition = id.New().Bytes()
		_, err = tx.ExecContext(ctx, `INSERT INTO editions (id, item_id, label, created_at) VALUES (?, ?, '', ?)`, edition, item.Bytes(), t)
	}
	if err != nil {
		return err
	}
	for i, cf := range files {
		if i >= 8 {
			break
		}
		rem, err := id.Decode(id.File, cf.ID)
		if err != nil || cf.Size < 0 || cf.DurationMs < 0 || cf.BitRate < 0 || len(cf.Streams) > 128 {
			continue
		}
		key := [2]string{"file", hex.EncodeToString(rem.Bytes())}
		local, exists := known[key]
		var version []byte
		if exists {
			err := tx.QueryRowContext(ctx, `SELECT version_id FROM media_files WHERE id = ?`, local.Bytes()).Scan(&version)
			if errors.Is(err, sql.ErrNoRows) {
				exists = false
			} else if err != nil {
				return err
			}
		}
		// A version of this edition, the file's own.
		if version != nil {
			var n int
			if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM media_versions WHERE id = ? AND edition_id = ?`, version, edition).Scan(&n); err != nil {
				return err
			}
			if n == 0 {
				version = nil
			}
		}
		if version == nil {
			version = id.New().Bytes()
			if _, err := tx.ExecContext(ctx, `INSERT INTO media_versions (id, edition_id, created_at) VALUES (?, ?, ?)`, version, edition, t); err != nil {
				return err
			}
		}
		if !exists {
			local = id.New()
		}
		rel := hex.EncodeToString(rem.Bytes())
		if exists {
			_, err = tx.ExecContext(ctx, `UPDATE media_files SET size_bytes = ?, mtime = ?, presence = 'present', last_seen_at = ?, version_id = ?,
    analysis_version = ?, identify_state = 'linked', updated_at = ? WHERE id = ?`, cf.Size, cf.MTime, t, version, ma.ParserVersion, t, local.Bytes())
		} else {
			_, err = tx.ExecContext(ctx, `INSERT INTO media_files (id, source_id, rel_path, size_bytes, mtime, presence, presence_since, first_seen_at,
    last_seen_at, analysis_version, created_at, updated_at, version_id, identify_state)
VALUES (?, ?, ?, ?, ?, 'present', ?, ?, ?, ?, ?, ?, ?, 'linked')`, local.Bytes(), fl.source.Bytes(), rel, cf.Size, cf.MTime, t, t, t, ma.ParserVersion, t, t, version)
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO media_analyses (file_id, status, container, duration_ms, bit_rate, parser_version, engine, analyzed_at)
VALUES (?, 'ok', ?, ?, ?, ?, 'federation', ?)
ON CONFLICT (file_id) DO UPDATE SET status = 'ok', container = excluded.container, duration_ms = excluded.duration_ms, bit_rate = excluded.bit_rate,
    parser_version = excluded.parser_version, analyzed_at = excluded.analyzed_at`, local.Bytes(), clipText(cf.Container, 64), cf.DurationMs, cf.BitRate,
			ma.ParserVersion, t); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM media_streams WHERE file_id = ?`, local.Bytes()); err != nil {
			return err
		}
		for _, st := range cf.Streams {
			if st.Index < 0 || !validStreamKind(st.Kind) {
				continue
			}
			hdr := st.HDR
			if hdr != "" && hdr != "none" && hdr != "hdr10" && hdr != "hlg" && hdr != "dolby_vision" {
				hdr = ""
			}
			sf := st.SubtitleFormat
			if sf != "" && sf != "text" && sf != "bitmap" {
				sf = ""
			}
			if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO media_streams (file_id, stream_index, kind, codec, profile, level, bit_rate, width, height,
    frame_rate, bit_depth, pix_fmt, color_primaries, color_transfer, color_space, color_range, hdr, dv_profile, hdr_peak_nits, interlaced,
    channels, channel_layout, sample_rate, language, title, is_default, is_forced, hearing_impaired, subtitle_format)
VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, local.Bytes(), st.Index, st.Kind,
				clipText(st.Codec, 64), clipText(st.Profile, 64), st.Level, max(0, st.BitRate), max(0, st.Width), max(0, st.Height), clipText(st.FrameRate, 32),
				max(0, st.BitDepth), clipText(st.PixFmt, 32), clipText(st.ColorPrimaries, 32), clipText(st.ColorTransfer, 32), clipText(st.ColorSpace, 32),
				clipText(st.ColorRange, 16), hdr, max(0, st.DVProfile), max(0, st.HDRPeakNits), b2i(st.Interlaced), max(0, st.Channels),
				clipText(st.ChannelLayout, 64), max(0, st.SampleRate), clipText(st.Language, 16), clipText(st.Title, 200), b2i(st.Default),
				b2i(st.Forced), b2i(st.HearingImpaired), sf); err != nil {
				return err
			}
		}
		if err := importMarks(ctx, tx, local, cf); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO federation_ids (link_id, kind, remote_id, local_id) VALUES (?, 'file', ?, ?)
ON CONFLICT (link_id, kind, remote_id) DO UPDATE SET local_id = excluded.local_id`, l.ID.Bytes(), rem.Bytes(), local.Bytes()); err != nil {
			return err
		}
		seen[local] = true
	}
	return nil
}

func validStreamKind(k string) bool {
	return k == "video" || k == "audio" || k == "subtitle" || k == "data" || k == "attachment"
}

// indexItem writes a received work into the search index, as the catalogue
// does for its own (catalog/sqlstore.indexItem).
func indexItem(ctx context.Context, tx *sql.Tx, item id.ID, fresh bool, title, original string, genres []string) error {
	// A work just written has nothing indexed yet. Otherwise its entries go by its number: the id
	// is not indexed in the full-text tables (audit V1, 13.1).
	for _, q := range []string{sqlitedb.SearchForgetWords, sqlitedb.SearchForgetTrigrams} {
		if fresh {
			break
		}
		if _, err := tx.ExecContext(ctx, q, item.Bytes()); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, sqlitedb.SearchKey, item.Bytes()); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, sqlitedb.SearchWords, item.Bytes(), title, original, strings.Join(genres, " "), ""); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, sqlitedb.SearchTrigrams, item.Bytes(), title+" "+original)
	return err
}

// ---------- Copies ----------

func (s *Store) CreateCopy(ctx context.Context, c federation.Copy) error {
	_, err := s.db.Writer().ExecContext(ctx, `INSERT INTO federation_copies (id, link_id, account_id, remote_item, title, library_id, state, bytes_done,
    bytes_total, error, created_at, updated_at) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, c.ID.Bytes(), c.LinkID.Bytes(), c.AccountID.Bytes(),
		c.RemoteItem.Bytes(), c.Title, c.LibraryID.Bytes(), c.State, c.BytesDone, c.BytesTotal, c.Error, ms(c.CreatedAt), ms(c.UpdatedAt))
	return err
}

func (s *Store) UpdateCopy(ctx context.Context, c federation.Copy) error {
	_, err := s.db.Writer().ExecContext(ctx, `UPDATE federation_copies SET state = ?, bytes_done = ?, bytes_total = ?, error = ?, title = ?, updated_at = ? WHERE id = ?`,
		c.State, c.BytesDone, c.BytesTotal, c.Error, c.Title, ms(c.UpdatedAt), c.ID.Bytes())
	return err
}

func (s *Store) Copies(ctx context.Context, linkID id.ID) ([]federation.Copy, error) {
	return s.copies(ctx, `link_id = ?`, linkID.Bytes())
}

func (s *Store) CopiesOf(ctx context.Context, account id.ID) ([]federation.Copy, error) {
	return s.copies(ctx, `account_id = ?`, account.Bytes())
}

func (s *Store) copies(ctx context.Context, where string, arg any) ([]federation.Copy, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT id, link_id, account_id, remote_item, title, library_id, state, bytes_done, bytes_total, error,
    created_at, updated_at FROM federation_copies WHERE `+where+` ORDER BY created_at DESC LIMIT 200`, arg)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []federation.Copy
	for rows.Next() {
		var c federation.Copy
		var idb, l, acc, rem, lib []byte
		var created, updated int64
		if err := rows.Scan(&idb, &l, &acc, &rem, &c.Title, &lib, &c.State, &c.BytesDone, &c.BytesTotal, &c.Error, &created, &updated); err != nil {
			return nil, err
		}
		c.ID, c.LinkID, c.AccountID, c.RemoteItem, c.LibraryID = mustID(idb), mustID(l), mustID(acc), mustID(rem), mustID(lib)
		c.CreatedAt, c.UpdatedAt = time.UnixMilli(created).UTC(), time.UnixMilli(updated).UTC()
		out = append(out, c)
	}
	return out, rows.Err()
}

// ReceivedLibraries lists the libraries a link brought, with their works.
func (s *Store) ReceivedLibraries(ctx context.Context, linkID id.ID) ([]federation.ReceivedLibrary, error) {
	// The level shown is the best one of its works: a library shared to see,
	// with a title set apart to copy, lets that title be copied (2026-11-28).
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT f.library_id, f.name, l.kind, f.level,
    (SELECT count(*) FROM media_items i WHERE i.library_id = f.library_id AND i.parent_id IS NULL),
    coalesce((SELECT max(CASE x.level WHEN 'copy' THEN 3 WHEN 'play' THEN 2 WHEN 'view' THEN 1 ELSE 0 END)
      FROM media_items i JOIN federation_ids x ON x.kind = 'item' AND x.local_id = i.id
      WHERE i.library_id = f.library_id AND i.parent_id IS NULL), 0)
FROM federation_libraries f JOIN libraries l ON l.id = f.library_id WHERE f.link_id = ? ORDER BY f.name`, linkID.Bytes())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []federation.ReceivedLibrary
	for rows.Next() {
		var r federation.ReceivedLibrary
		var b []byte
		var lv string
		var best int
		if err := rows.Scan(&b, &r.Name, &r.Kind, &lv, &r.Items, &best); err != nil {
			return nil, err
		}
		r.LibraryID, r.Level = mustID(b), federation.Level(lv)
		if levels := []federation.Level{"", "view", "play", "copy"}; best > 0 && best < len(levels) && !r.Level.AtLeast(levels[best]) {
			r.Level = levels[best]
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// Origins says, for each received library, which link brought it.
func (s *Store) Origins(ctx context.Context) (map[id.ID]catalog.Origin, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT f.library_id, l.id, CASE WHEN l.label <> '' THEN l.label WHEN l.peer_account_name <> '' THEN l.peer_account_name ELSE l.peer_name END, l.peer_name,
    l.state <> ? OR l.sync_error = ?
FROM federation_libraries f JOIN federation_links l ON l.id = f.link_id`, string(federation.StateActive), federation.ErrUnreachable.Code)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[id.ID]catalog.Origin{}
	for rows.Next() {
		var lib, link []byte
		var o catalog.Origin
		if err := rows.Scan(&lib, &link, &o.PeerName, &o.Server, &o.Offline); err != nil {
			return nil, err
		}
		o.LinkID = id.Encode(id.Link, mustID(link))
		out[mustID(lib)] = o
	}
	return out, rows.Err()
}

// LinkArtwork lists the images a link brought, the posters first, then those of
// the latest works. The stills of episodes are left out: too many to keep ahead.
func (s *Store) LinkArtwork(ctx context.Context, linkID id.ID, limit int) ([]catalog.ArtworkRef, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `SELECT a.id, a.item_id, a.kind, a.remote_path, a.analyzed_at IS NOT NULL
FROM federation_libraries f JOIN media_items i ON i.library_id = f.library_id JOIN artwork_assets a ON a.item_id = i.id
WHERE f.link_id = ? AND a.source = 'federation' AND a.kind IN ('poster', 'backdrop', 'logo')
ORDER BY CASE a.kind WHEN 'poster' THEN 0 WHEN 'backdrop' THEN 1 ELSE 2 END, i.added_at DESC, a.id LIMIT ?`, linkID.Bytes(), limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.ArtworkRef
	for rows.Next() {
		var art, item []byte
		a := catalog.ArtworkRef{Source: federation.ArtworkSource}
		if err := rows.Scan(&art, &item, &a.Kind, &a.Path, &a.Analyzed); err != nil {
			return nil, err
		}
		a.ID, a.ItemID = mustID(art), mustID(item)
		out = append(out, a)
	}
	return out, rows.Err()
}

// Fingerprint sums up the shared libraries' works and files, and the grants:
// counts and the latest change of each, in one line.
func (s *Store) Fingerprint(ctx context.Context, visible []id.ID, gs []federation.Grant, ageLimit int64) (string, error) {
	libs := idsJSON(visible)
	var items, files, arts int64
	var itemAt, fileAt, artAt sql.NullInt64
	var marks int64    // markers are found after the files: they change the catalogue too
	var analysed int64 // so is a file's analysis: without it, a file is not shared
	err := s.db.Reader().QueryRowContext(ctx, `
SELECT (SELECT count(*) FROM media_items WHERE library_id IN (SELECT unhex(value) FROM json_each(?1))),
       (SELECT max(updated_at) FROM media_items WHERE library_id IN (SELECT unhex(value) FROM json_each(?1))),
       (SELECT count(*) FROM media_files f JOIN library_sources src ON src.id = f.source_id
          WHERE src.library_id IN (SELECT unhex(value) FROM json_each(?1)) AND f.presence = 'present'),
       (SELECT max(f.updated_at) FROM media_files f JOIN library_sources src ON src.id = f.source_id
          WHERE src.library_id IN (SELECT unhex(value) FROM json_each(?1))),
       (SELECT count(*) FROM artwork_assets a JOIN media_items i ON i.id = a.item_id WHERE i.library_id IN (SELECT unhex(value) FROM json_each(?1))),
       (SELECT max(coalesce(a.analyzed_at, a.created_at)) FROM artwork_assets a JOIN media_items i ON i.id = a.item_id
          WHERE i.library_id IN (SELECT unhex(value) FROM json_each(?1))),
       (SELECT count(*) + coalesce(sum(m.start_ms * 3 + m.end_ms), 0) FROM media_markers m JOIN media_files f ON f.id = m.file_id
          JOIN library_sources src ON src.id = f.source_id WHERE src.library_id IN (SELECT unhex(value) FROM json_each(?1))),
       (SELECT count(*) * 1000003 + coalesce(max(a.analyzed_at), 0) FROM media_analyses a JOIN media_files f ON f.id = a.file_id
          JOIN library_sources src ON src.id = f.source_id WHERE a.status = 'ok' AND src.library_id IN (SELECT unhex(value) FROM json_each(?1)))`,
		libs).Scan(&items, &itemAt, &files, &fileAt, &arts, &artAt, &marks, &analysed)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString(strconv.FormatInt(int64(federation.ProtocolVersion), 10) + "|" + libs + "|" + strconv.FormatInt(ageLimit, 10))
	for _, v := range []int64{items, itemAt.Int64, files, fileAt.Int64, arts, artAt.Int64, marks, analysed} {
		b.WriteString("|" + strconv.FormatInt(v, 10))
	}
	for _, g := range gs {
		b.WriteString("|" + g.Scope + ":" + g.Target.String() + ":" + string(g.Level))
	}
	return b.String(), nil
}

// importMarks keeps the chapters and the markers of a received file, checked:
// the player of this server shows them.
func importMarks(ctx context.Context, tx *sql.Tx, local id.ID, cf federation.CatalogFile) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM media_chapters WHERE file_id = ?`, local.Bytes()); err != nil {
		return err
	}
	for i, c := range cf.Chapters {
		if i >= 256 {
			break
		}
		if c.StartMs < 0 || c.EndMs < c.StartMs {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO media_chapters (file_id, position, start_ms, end_ms, title) VALUES (?, ?, ?, ?, ?)`,
			local.Bytes(), i, c.StartMs, c.EndMs, clipText(c.Title, 200)); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, `DELETE FROM media_markers WHERE file_id = ?`, local.Bytes()); err != nil {
		return err
	}
	markers := cf.Markers
	if len(markers) > 32 { // intro, recap, credits: a few per file (audit V1, 6.1)
		markers = markers[:32]
	}
	for _, m := range markers {
		if (m.Kind != "intro" && m.Kind != "credits" && m.Kind != "recap") || m.StartMs < 0 || m.EndMs <= m.StartMs {
			continue
		}
		if _, err := tx.ExecContext(ctx, `INSERT OR IGNORE INTO media_markers (file_id, kind, start_ms, end_ms) VALUES (?, ?, ?, ?)`,
			local.Bytes(), m.Kind, m.StartMs, m.EndMs); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) FileState(ctx context.Context, fileID id.ID) (id.ID, int64, int64, error) {
	var it []byte
	var size, mtime int64
	err := s.db.Reader().QueryRowContext(ctx, `SELECT e.item_id, f.size_bytes, f.mtime FROM media_files f
JOIN media_versions v ON v.id = f.version_id JOIN editions e ON e.id = v.edition_id
WHERE f.id = ? AND f.presence = 'present'`, fileID.Bytes()).Scan(&it, &size, &mtime)
	if errors.Is(err, sql.ErrNoRows) {
		return id.ID{}, 0, 0, federation.ErrNotFound
	}
	if err != nil {
		return id.ID{}, 0, 0, err
	}
	return mustID(it), size, mtime, nil
}

func (s *Store) LocalOf(ctx context.Context, linkID id.ID, kind string, remoteID id.ID) (id.ID, error) {
	var local []byte
	err := s.db.Reader().QueryRowContext(ctx, `SELECT local_id FROM federation_ids WHERE link_id = ? AND kind = ? AND remote_id = ?`,
		linkID.Bytes(), kind, remoteID.Bytes()).Scan(&local)
	if errors.Is(err, sql.ErrNoRows) {
		return id.ID{}, federation.ErrNotFound
	}
	if err != nil {
		return id.ID{}, err
	}
	return mustID(local), nil
}

// Twins lists the external ids of the top works of libs, with what a link
// allows for each received one: the catalogue shows a work held twice once.
func (s *Store) Twins(ctx context.Context, libs []id.ID) ([]catalog.Twin, error) {
	rows, err := s.db.Reader().QueryContext(ctx, `WITH t AS (
SELECT x.item_id, x.library_id, x.provider || ':' || x.external_id AS k, coalesce(fi.level, fl.level, '') AS lv, i.kind AS kind
FROM external_ids x JOIN media_items i ON i.id = x.item_id AND i.parent_id IS NULL AND i.kind IN ('movie', 'series')
LEFT JOIN federation_libraries fl ON fl.library_id = x.library_id
LEFT JOIN federation_ids fi ON fi.kind = 'item' AND fi.local_id = x.item_id AND fi.level <> ''
WHERE x.provider IN ('tmdb', 'imdb') AND x.library_id IN (SELECT unhex(value) FROM json_each(?1))
UNION ALL
-- Its kind, title and year: what a work without those ids (no metadata
-- service) is matched on; 'idtitle:' for a work that has them, which only
-- draws to it a work that has none (catalog.groupTwins).
SELECT i.id, i.library_id,
    CASE WHEN EXISTS (SELECT 1 FROM external_ids e WHERE e.item_id = i.id AND e.provider IN ('tmdb', 'imdb')) THEN 'idtitle:' ELSE 'title:' END
      || i.kind || ':' || lower(trim(i.title)) || ':' || i.year, coalesce(fi.level, fl.level, ''), i.kind
FROM media_items i
LEFT JOIN federation_libraries fl ON fl.library_id = i.library_id
LEFT JOIN federation_ids fi ON fi.kind = 'item' AND fi.local_id = i.id AND fi.level <> ''
WHERE i.parent_id IS NULL AND i.kind IN ('movie', 'series') AND i.year IS NOT NULL AND trim(i.title) <> ''
  AND i.library_id IN (SELECT unhex(value) FROM json_each(?1))),
-- The episodes that can be watched, of the series only, counted at once.
eps AS MATERIALIZED (SELECT ep.root_id, count(*) AS n FROM media_items ep
    WHERE ep.kind = 'episode' AND ep.root_id IN (SELECT item_id FROM t WHERE kind = 'series')
      AND EXISTS (SELECT 1 FROM editions e JOIN media_versions v ON v.edition_id = e.id
                  JOIN media_files f ON f.version_id = v.id AND f.presence NOT IN ('missing', 'deleted') WHERE e.item_id = ep.id)
    GROUP BY ep.root_id)
SELECT t.item_id, t.library_id, t.k, t.lv, coalesce(eps.n, 0)
FROM t LEFT JOIN eps ON eps.root_id = t.item_id`, idsJSON(libs))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []catalog.Twin
	for rows.Next() {
		var it, lib []byte
		var t catalog.Twin
		if err := rows.Scan(&it, &lib, &t.Key, &t.Level, &t.Episodes); err != nil {
			return nil, err
		}
		t.ItemID, t.LibraryID = mustID(it), mustID(lib)
		out = append(out, t)
	}
	return out, rows.Err()
}

func (s *Store) LevelOfFile(ctx context.Context, localFile id.ID) (federation.Level, error) {
	var lv string
	err := s.db.Reader().QueryRowContext(ctx, `SELECT coalesce(nullif(fi.level, ''), fl.level)
FROM media_files f JOIN media_versions v ON v.id = f.version_id JOIN editions e ON e.id = v.edition_id
JOIN media_items i ON i.id = e.item_id
JOIN federation_libraries fl ON fl.library_id = i.library_id
LEFT JOIN federation_ids fi ON fi.kind = 'item' AND fi.local_id = i.root_id
WHERE f.id = ?`, localFile.Bytes()).Scan(&lv)
	if errors.Is(err, sql.ErrNoRows) {
		return federation.LevelNone, federation.ErrNotFound
	}
	return federation.Level(lv), err
}

func (s *Store) FileSource(ctx context.Context, fileID id.ID) (federation.SourceFile, error) {
	var f federation.SourceFile
	err := s.db.Reader().QueryRowContext(ctx, `SELECT src.root_path, f.rel_path, f.size_bytes, f.mtime FROM media_files f
JOIN library_sources src ON src.id = f.source_id AND src.state = 'online'
WHERE f.id = ? AND f.presence = 'present' AND src.root_path NOT LIKE 'federation:%'`, fileID.Bytes()).Scan(&f.Root, &f.RelPath, &f.Size, &f.MTime)
	if errors.Is(err, sql.ErrNoRows) {
		return f, federation.ErrNotFound
	}
	return f, err
}
