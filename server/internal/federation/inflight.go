package federation

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// What a link has under way here (ADR 0050): the answers being sent, cut at
// once when the link is suspended or undone, or a share withdrawn; and the
// streams and copies counted against the link's bound.

type inflight struct {
	mu        sync.Mutex
	next      int
	cancels   map[id.ID]map[int]under
	transfers map[id.ID]int // copies and whole files being sent
	starting  map[id.ID]int // streams reserved, not yet in the sessions
}

// under is an answer under way: how to stop it, and the rights of the
// link's owner it was answered in ("" for none).
type under struct {
	cancel context.CancelFunc
	rights string
}

func (f *inflight) add(link id.ID, cancel context.CancelFunc, rights string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.cancels == nil {
		f.cancels = map[id.ID]map[int]under{}
	}
	if f.cancels[link] == nil {
		f.cancels[link] = map[int]under{}
	}
	f.next++
	f.cancels[link][f.next] = under{cancel: cancel, rights: rights}
	return f.next
}

// watched lists the links with answers under way in some owner's rights.
func (f *inflight) watched() []id.ID {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []id.ID
	for link, us := range f.cancels {
		for _, u := range us {
			if u.rights != "" {
				out = append(out, link)
				break
			}
		}
	}
	return out
}

// cutUnlike stops the answers of a link made in other rights than now:
// what the owner may share changed under them.
func (f *inflight) cutUnlike(link id.ID, rights string) int {
	f.mu.Lock()
	var cs []context.CancelFunc
	for k, u := range f.cancels[link] {
		if u.rights != "" && u.rights != rights {
			cs = append(cs, u.cancel)
			delete(f.cancels[link], k)
		}
	}
	f.mu.Unlock()
	for _, c := range cs {
		c()
	}
	return len(cs)
}

func (f *inflight) done(link id.ID, k int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.cancels[link], k)
	if len(f.cancels[link]) == 0 {
		delete(f.cancels, link)
	}
}

// cut stops every answer under way on a link: the other server asks again,
// and is answered as the link now allows.
func (f *inflight) cut(link id.ID) {
	f.mu.Lock()
	cs := f.cancels[link]
	delete(f.cancels, link)
	f.mu.Unlock()
	for _, u := range cs {
		u.cancel()
	}
}

func (f *inflight) count(m *map[id.ID]int, link id.ID, d int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if *m == nil {
		*m = map[id.ID]int{}
	}
	(*m)[link] += d
	if (*m)[link] <= 0 {
		delete(*m, link)
	}
}

// cutWriter stops writing once its request is cut: a file being sent ends
// there, whatever is left of it.
type cutWriter struct {
	http.ResponseWriter
	ctx context.Context
}

func (w cutWriter) Write(b []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	return w.ResponseWriter.Write(b)
}

func (w cutWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// reserve takes a place among the link's streams, within its bound: streams
// served, copies being sent, and places just taken count. release gives it
// back once the stream is in the sessions, or has failed.
func (s *Service) reserve(ctx context.Context, c *peerCall) (live int, release func(), ok bool) {
	s.mu.Lock()
	var mine []id.ID
	for sid, ps := range s.sessions {
		if ps.link == c.link.ID {
			mine = append(mine, sid)
		}
	}
	s.mu.Unlock()
	sessions := 0
	for _, sid := range mine {
		if _, _, _, err := s.o.Playback.SessionState(ctx, c.owner, sid); err != nil {
			s.mu.Lock()
			delete(s.sessions, sid)
			s.mu.Unlock()
			continue
		}
		sessions++
	}
	f := &s.flight
	f.mu.Lock()
	live = sessions + f.transfers[c.link.ID] + f.starting[c.link.ID]
	if live >= c.link.MaxStreams {
		f.mu.Unlock()
		return live, nil, false
	}
	if f.starting == nil {
		f.starting = map[id.ID]int{}
	}
	f.starting[c.link.ID]++
	f.mu.Unlock()
	var once sync.Once
	return live, func() { once.Do(func() { f.count(&f.starting, c.link.ID, -1) }) }, true
}

// transfer counts a copy or a whole file being sent against the link's bound.
func (s *Service) transfer(ctx context.Context, c *peerCall) (done func(), ok bool) {
	_, release, ok := s.reserve(ctx, c)
	if !ok {
		return nil, false
	}
	f := &s.flight
	f.count(&f.transfers, c.link.ID, 1)
	release()
	return func() { f.count(&f.transfers, c.link.ID, -1) }, true
}

// lowered: a share of the old ones is gone or allows less now, or a title
// gets a share of its own below the most there is (copy): it may then allow
// less than its library did.
func lowered(old, now []Grant) bool {
	for _, o := range old {
		kept := false
		for _, n := range now {
			if n.Scope == o.Scope && n.Target == o.Target {
				kept = n.Level.AtLeast(o.Level)
				break
			}
		}
		if !kept {
			return true
		}
	}
	for _, n := range now {
		if n.Scope != ScopeItem || n.Level.AtLeast(LevelCopy) {
			continue
		}
		known := false
		for _, o := range old {
			if o.Scope == n.Scope && o.Target == n.Target {
				known = true
				break
			}
		}
		if !known {
			return true
		}
	}
	return false
}

// ownerRights is the owner of a link as it shares (in its own rights, as a
// link's account), whether it may still link, and a summary of those rights:
// role, age limit and the libraries it sees. An answer under way in other
// rights than now is cut (watchRights).
func (s *Service) ownerRights(ctx context.Context, l Link) (identity.Principal, string, bool, error) {
	owner, ok, err := s.o.Accounts.Principal(ctx, l.AccountID)
	if err != nil || !ok {
		return identity.Principal{}, "", false, err
	}
	may, err := s.MayLink(ctx, owner)
	if err != nil || !may {
		return identity.Principal{}, "", false, err
	}
	owner.Peer, owner.Network, owner.DeviceID, owner.SessionID = id.Encode(id.Link, l.ID), identity.NetworkRemote, id.ID{}, id.ID{}
	var b strings.Builder
	b.WriteString(string(owner.Role) + "|" + string(owner.Policy.AgeLimit) + "|" + strconv.FormatBool(mayCopy(owner)))
	if s.o.Visible != nil {
		libs, err := s.o.Visible(ctx, owner)
		if err != nil {
			return identity.Principal{}, "", false, err
		}
		keys := make([]string, len(libs))
		for i, lib := range libs {
			keys[i] = lib.String()
		}
		slices.Sort(keys)
		b.WriteString("|" + strings.Join(keys, ","))
	}
	return owner, b.String(), true, nil
}

// rightsEvery is how often the rights of the owners with answers under way
// are read again.
const rightsEvery = 5 * time.Second

// watchRights cuts, within a few seconds, what is being sent on a link whose
// owner's rights changed under it: a library taken from it, an age limit set,
// the right to link withdrawn, the account disabled or removed. The other
// server asks again, and is answered as the owner may share now.
func (s *Service) watchRights(ctx context.Context) {
	t := time.NewTicker(rightsEvery)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		for _, linkID := range s.flight.watched() {
			l, err := s.store.Link(ctx, linkID)
			if err != nil {
				if errors.Is(err, ErrNotFound) {
					s.flight.cut(linkID)
				}
				continue
			}
			_, rights, may, err := s.ownerRights(ctx, l)
			if err != nil {
				continue // read again at the next turn
			}
			if !may {
				rights = "-" // no rights at all: like none under way
			}
			if n := s.flight.cutUnlike(linkID, rights); n > 0 {
				s.log.InfoContext(ctx, "federation: the rights of a link's owner changed, what was being sent stops",
					slog.String("peer", Fingerprint(l.PeerKey)), slog.Int("answers", n))
			}
		}
	}
}
