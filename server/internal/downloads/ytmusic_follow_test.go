package downloads

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/downloads/ytmusicwire"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

type memFollows struct {
	mu   sync.Mutex
	rows map[string]FollowRow
	seen map[string]time.Time // account|page|video
}

func (m *memFollows) Follows(_ context.Context, account *id.ID) ([]FollowRow, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []FollowRow
	for _, r := range m.rows {
		if account == nil || r.Account == *account {
			out = append(out, r)
		}
	}
	return out, nil
}
func (m *memFollows) PutFollow(_ context.Context, r FollowRow) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[r.Account.String()+r.PageID] = r
	return nil
}
func (m *memFollows) DeleteFollow(_ context.Context, a id.ID, page string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rows, a.String()+page)
	return nil
}
func (m *memFollows) SeenVideos(_ context.Context, a id.ID, page string) (map[string]bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]bool{}
	for k := range m.seen {
		var acc, pg, v string
		fmt.Sscanf(k, "%s %s %s", &acc, &pg, &v)
		if acc == a.String() && pg == page {
			out[v] = true
		}
	}
	return out, nil
}
func (m *memFollows) MarkSeen(_ context.Context, a id.ID, page, video string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.seen[a.String()+" "+page+" "+video] = at
	return nil
}
func (m *memFollows) AskedSince(_ context.Context, a id.ID, since time.Time) (int, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for k, at := range m.seen {
		var acc string
		fmt.Sscanf(k, "%s", &acc)
		if acc == a.String() && !at.Before(since) {
			n++
		}
	}
	return n, nil
}

func songs(prefix string, n int) []ytmusicwire.Item {
	out := make([]ytmusicwire.Item, n)
	for i := range out {
		out[i] = ytmusicwire.Item{Kind: ytmusicwire.KindTrack, ID: fmt.Sprintf("%s%08d", prefix, i), Title: fmt.Sprint(i)}
	}
	return out
}

// A followed playlist: its songs asked for within the day's limit, the rest
// the day after, never one twice; its new songs at the next sync; a Mix and
// an account that may not download refused.
func TestFollowSync(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	adult := identity.Principal{AccountID: id.New(), Role: identity.RoleAdult, Policy: identity.Policy{DownloadsAllowed: true}}
	child := identity.Principal{AccountID: id.New(), Role: identity.RoleChild, Policy: identity.Policy{DownloadsAllowed: true}}
	st := &memFollows{rows: map[string]FollowRow{}, seen: map[string]time.Time{}}
	s := &Service{now: func() time.Time { return now }}
	s.SetFollows(st, func(_ context.Context, a id.ID) (identity.Principal, bool, error) {
		return adult, a == adult.AccountID, nil
	})
	list := songs("aaa", 60)
	var mu sync.Mutex
	var asked []string
	s.followUp = func() bool { return true }
	s.followPage = func(_ context.Context, _ identity.Principal, page string) (ytmusicwire.Page, error) {
		mu.Lock()
		defer mu.Unlock()
		return ytmusicwire.Page{Item: ytmusicwire.Item{Title: "Ma liste"}, Tracks: list}, nil
	}
	s.followAsk = func(_ context.Context, _ identity.Principal, v string) error {
		mu.Lock()
		defer mu.Unlock()
		asked = append(asked, v)
		return nil
	}
	if _, err := s.FollowPlaylist(ctx, adult, "VLRDAMVMaaaaaaaaaaa"); err == nil {
		t.Error("a Mix followed")
	}
	if _, err := s.FollowPlaylist(ctx, child, "VLPLx"); err == nil {
		t.Error("a child follows")
	}
	r := FollowRow{Account: adult.AccountID, Follow: Follow{PageID: "VLPLx", Title: "Ma liste", Since: now}}
	if err := st.PutFollow(ctx, r); err != nil {
		t.Fatal(err)
	}
	if n, err := s.SyncFollows(ctx); err != nil || n != followDaily {
		t.Fatalf("first sync: %d %v", n, err)
	}
	fs, _ := s.Follows(ctx, adult)
	if len(fs) != 1 || fs[0].Added != followDaily || fs[0].Waiting != 10 {
		t.Fatalf("after the first day: %+v", fs)
	}
	if n, _ := s.SyncFollows(ctx); n != 0 {
		t.Fatalf("synced again before followEvery: %d", n)
	}
	now = now.Add(25 * time.Hour)
	mu.Lock()
	list = append(list, songs("bbb", 2)...)
	mu.Unlock()
	if n, _ := s.SyncFollows(ctx); n != 12 {
		t.Fatalf("the day after: %d, want the 10 left and 2 new", n)
	}
	seen := map[string]bool{}
	for _, v := range asked {
		if seen[v] {
			t.Fatalf("asked twice: %s", v)
		}
		seen[v] = true
	}
	if len(asked) != 62 {
		t.Fatalf("asked %d", len(asked))
	}
	if err := s.Unfollow(ctx, adult, "VLPLx"); err != nil {
		t.Fatal(err)
	}
	if fs, _ := s.Follows(ctx, adult); len(fs) != 0 {
		t.Fatalf("unfollowed: %+v", fs)
	}
}
