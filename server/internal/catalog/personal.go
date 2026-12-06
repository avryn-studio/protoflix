package catalog

import (
	"context"
	"slices"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// What belongs to the account asking: its list, where it stands, what it
// watched (authn-authz.md §7). Every call acts on p's own account: no route
// reaches another account's data, an administrator's included. Rights are
// those of the browsing list, applied now: a work the account can no longer
// see is hidden, not erased.

const (
	resumeDefault = 20
	resumeMax     = 50
	// resumeScan bounds the rows read to fill a rail: several episodes of a
	// series come down to one entry.
	resumeScan = 200
)

// ErrNotListable refuses a season or an episode: the list holds works.
var ErrNotListable = &Error{"validation_failed", 422, "only films, series and personal videos go in a list"}

// PersonalRow is a row of an account's data with its item.
type PersonalRow struct {
	Item Item
	// EntryID: a history row's own ID (HistoryOf only).
	EntryID    id.ID
	RootTitle  string
	Season     *int
	At         time.Time
	PositionMs int64
	DurationMs int64
	Completed  bool
	// UpNext: not started from here, it follows the episode just finished.
	UpNext bool
}

// ResumeEntry is a work to resume (ResumeEntry in the contract).
type ResumeEntry struct {
	Item Summary `json:"item"`
	// ParentID and ParentTitle are the series of an episode, SeasonNumber its
	// season.
	ParentID     string    `json:"parent_id,omitempty"`
	ParentTitle  string    `json:"parent_title,omitempty"`
	SeasonNumber *int      `json:"season_number,omitempty"`
	PositionMs   int64     `json:"position_ms"`
	DurationMs   int64     `json:"duration_ms"`
	UpdatedAt    time.Time `json:"updated_at"`
	// UpNext: the episode after the one just finished, rather than one under way.
	UpNext bool `json:"up_next"`
	// Private: from the account's own private space. Shown in the app, never on a screen the room shares
	// (screensaver, the TV's home row) (audit V1, 7.5).
	Private bool `json:"private,omitempty"`
}

// HistoryEntry is a work watched to the end (HistoryEntry in the contract).
type HistoryEntry struct {
	// ID names this viewing, for DELETE /me/history/{id}.
	ID           string    `json:"id"`
	Item         Summary   `json:"item"`
	ParentID     string    `json:"parent_id,omitempty"`
	ParentTitle  string    `json:"parent_title,omitempty"`
	SeasonNumber *int      `json:"season_number,omitempty"`
	WatchedAt    time.Time `json:"watched_at"`
}

// HistoryPage is a page of the history.
type HistoryPage struct {
	Items      []HistoryEntry `json:"items"`
	NextCursor *string        `json:"next_cursor"`
}

// rights fills the part of a query that says what p may see. ok is false when
// p sees no library at all.
func (s *Service) rights(ctx context.Context, p identity.Principal, cursor string, limit int) (Query, bool, error) {
	libs, err := s.visible(ctx, p)
	if err != nil {
		return Query{}, false, err
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	return Query{Libraries: libs, AgeLimit: AgeLimitValue(string(p.Policy.AgeLimit)), Cursor: cursor, Limit: limit}, len(libs) > 0, nil
}

// AddToList adds a work the account can see; adding it twice changes nothing
// (its place in the list stays).
func (s *Service) AddToList(ctx context.Context, p identity.Principal, itemID id.ID) error {
	it, _, err := s.visibleRoot(ctx, p, itemID)
	if err != nil {
		return err
	}
	if it.ParentID != nil || it.Kind == Album {
		return ErrNotListable
	}
	return s.store.AddToList(ctx, p.AccountID, itemID, time.Now().UTC())
}

// RemoveFromList needs no right on the work: an account can always clean its
// own list, and removing what is not there changes nothing.
func (s *Service) RemoveFromList(ctx context.Context, p identity.Principal, itemID id.ID) error {
	return s.store.RemoveFromList(ctx, p.AccountID, itemID)
}

// MyList returns the account's list, the latest added first.
func (s *Service) MyList(ctx context.Context, p identity.Principal, cursor string, limit int) (Page, error) {
	q, ok, err := s.rights(ctx, p, cursor, limit)
	if err != nil || !ok {
		return Page{Items: []Summary{}}, err
	}
	items, next, err := s.store.ListOf(ctx, p.AccountID, q)
	if err != nil {
		return Page{}, err
	}
	sums, err := s.summaries(ctx, p, items)
	if err != nil {
		return Page{}, err
	}
	page := Page{Items: sums}
	if next != "" {
		page.NextCursor = &next
	}
	return page, nil
}

// Continue returns what to watch next, the latest first: one entry per work.
// For a series, the last episode played if it is unfinished; if it is
// finished, the next one not yet finished; past the last, any episode left
// under way. A finished film or series leaves the list.
func (s *Service) Continue(ctx context.Context, p identity.Principal, limit int) ([]ResumeEntry, error) {
	if limit <= 0 {
		limit = resumeDefault
	}
	limit = min(limit, resumeMax)
	q, ok, err := s.rights(ctx, p, "", resumeScan)
	if err != nil || !ok {
		return []ResumeEntry{}, err
	}
	rows, err := s.store.ResumePoints(ctx, p.AccountID, q)
	if err != nil {
		return nil, err
	}
	byWork := map[id.ID][]PersonalRow{}
	var order []id.ID
	for _, r := range rows {
		if byWork[r.Item.RootID] == nil {
			order = append(order, r.Item.RootID)
		}
		byWork[r.Item.RootID] = append(byWork[r.Item.RootID], r)
	}
	kept := make([]PersonalRow, 0, limit)
	for _, root := range order {
		if len(kept) == limit {
			break
		}
		r, ok, err := s.nextOf(ctx, p, byWork[root])
		if err != nil {
			return nil, err
		}
		if ok {
			kept = append(kept, r)
		}
	}
	sums, err := s.summariesOf(ctx, p, kept)
	if err != nil {
		return nil, err
	}
	var own id.ID
	hasOwn := false
	if s.privateOf != nil {
		own, hasOwn = s.privateOf(ctx, p)
	}
	out := make([]ResumeEntry, len(kept))
	for i, r := range kept {
		out[i] = ResumeEntry{Item: sums[i], PositionMs: r.PositionMs, DurationMs: r.DurationMs, UpdatedAt: r.At, UpNext: r.UpNext,
			Private: hasOwn && r.Item.LibraryID == own}
		if out[i].DurationMs == 0 && sums[i].DurationMs != nil {
			out[i].DurationMs = *sums[i].DurationMs
		}
		if r.Item.ParentID != nil {
			out[i].ParentID, out[i].ParentTitle, out[i].SeasonNumber = id.Encode(id.Item, r.Item.RootID), r.RootTitle, r.Season
		}
	}
	return out, nil
}

// nextOf decides from one work's rows, the latest first.
func (s *Service) nextOf(ctx context.Context, p identity.Principal, rows []PersonalRow) (PersonalRow, bool, error) {
	latest := rows[0]
	if !latest.Completed {
		return latest, true, nil
	}
	if latest.Item.Kind == Episode && latest.Season != nil && latest.Item.Index != nil {
		next, ok, err := s.store.NextEpisode(ctx, p.AccountID, latest.Item.RootID, *latest.Season, *latest.Item.Index)
		if err != nil {
			return PersonalRow{}, false, err
		}
		if ok {
			next.RootTitle, next.At, next.UpNext = latest.RootTitle, latest.At, true
			return next, true, nil
		}
	}
	for _, r := range rows[1:] { // past the end: what was left under way
		if !r.Completed {
			return r, true, nil
		}
	}
	return PersonalRow{}, false, nil
}

// nextEpisodeOf is the episode a series' page offers, by the same rule as the
// rail: nil once everything is seen. A series not started begins at season 1;
// the specials of season 0 come only if there is nothing else.
func (s *Service) nextEpisodeOf(ctx context.Context, p identity.Principal, root id.ID) (*id.ID, error) {
	q, ok, err := s.rights(ctx, p, "", resumeScan)
	if err != nil || !ok {
		return nil, err
	}
	rows, err := s.store.ResumePoints(ctx, p.AccountID, q)
	if err != nil {
		return nil, err
	}
	rows = slices.DeleteFunc(rows, func(r PersonalRow) bool { return r.Item.RootID != root })
	if len(rows) > 0 {
		r, ok, err := s.nextOf(ctx, p, rows)
		if err != nil || !ok {
			return nil, err
		}
		return &r.Item.ID, nil
	}
	for _, from := range []int{1, -1} {
		first, ok, err := s.store.NextEpisode(ctx, p.AccountID, root, from, 0)
		if err != nil {
			return nil, err
		}
		if ok {
			return &first.Item.ID, nil
		}
	}
	return nil, nil
}

// History returns what the account watched to the end, the latest first. A
// work watched twice appears twice.
func (s *Service) History(ctx context.Context, p identity.Principal, cursor string, limit int) (HistoryPage, error) {
	q, ok, err := s.rights(ctx, p, cursor, limit)
	if err != nil || !ok {
		return HistoryPage{Items: []HistoryEntry{}}, err
	}
	rows, next, err := s.store.HistoryOf(ctx, p.AccountID, q)
	if err != nil {
		return HistoryPage{}, err
	}
	sums, err := s.summariesOf(ctx, p, rows)
	if err != nil {
		return HistoryPage{}, err
	}
	page := HistoryPage{Items: make([]HistoryEntry, len(rows))}
	for i, r := range rows {
		page.Items[i] = HistoryEntry{ID: id.Encode(id.HistoryEntry, r.EntryID), Item: sums[i], WatchedAt: r.At}
		if r.Item.ParentID != nil {
			page.Items[i].ParentID, page.Items[i].ParentTitle, page.Items[i].SeasonNumber = id.Encode(id.Item, r.Item.RootID), r.RootTitle, r.Season
		}
	}
	if next != "" {
		page.NextCursor = &next
	}
	return page, nil
}

// ClearHistory erases the account's history, and with it where the account
// stands in the works it held: they leave « Reprendre » (the owner's decision,
// 2026-12-01). Works started and not finished are not in the history and keep
// their place.
func (s *Service) ClearHistory(ctx context.Context, p identity.Principal) error {
	return s.store.ClearHistory(ctx, p.AccountID)
}

// RemoveFromHistory takes one viewing out of the account's history (revue V1
// 3.2: a film a child watched on the account). Where the account stands in
// that work goes too, so it leaves « Reprendre » and its « vu » mark goes (the
// owner's decision, 2026-12-01); another account's entry is not found.
func (s *Service) RemoveFromHistory(ctx context.Context, p identity.Principal, entryID id.ID) error {
	return s.store.RemoveFromHistory(ctx, p.AccountID, entryID)
}

func (s *Service) summariesOf(ctx context.Context, p identity.Principal, rows []PersonalRow) ([]Summary, error) {
	items := make([]Item, len(rows))
	for i, r := range rows {
		items[i] = r.Item
	}
	return s.summaries(ctx, p, items)
}
