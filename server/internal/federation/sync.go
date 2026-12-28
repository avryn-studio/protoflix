package federation

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strconv"
	"strings"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/guard"
	"protoflix/server/internal/platform/id"
)

// Sync reads what the other server shares on a link and writes it into this
// server's catalogue, as linked libraries (ADR 0050, section 2).
func (s *Service) Sync(ctx context.Context, l Link) error {
	if l.State != StateActive {
		return ErrSuspended
	}
	if s.needsSeed(l) {
		if err := s.agreeSeed(ctx, l); err != nil {
			s.log.DebugContext(ctx, "federation: no seed agreed yet", slog.Any("error", err))
		}
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Minute) // a large library comes in many pages
	defer cancel()
	var cat Catalog
	// The tag of the last whole reading, kept in the base: a restart no longer reads and
	// writes again all that the link brings (audit V1 13.1). It carries this server's
	// import version, so a newer server that writes more reads everything once.
	etag := ""
	if kept, err := s.store.CatalogTag(cctx, l.ID); err == nil {
		etag, _ = strings.CutPrefix(kept, importVersion+":")
		if etag == kept {
			etag = "" // another version wrote it
		}
	}
	got, err := s.read(cctx, l, "/api/v1/federation/peer/catalog?page=0", etag, &cat)
	switch {
	case err == nil && got == "":
		// Nothing changed over there.
	case err == nil:
		s.renamed(cctx, l, cat.Name)
		err = s.importPages(cctx, l, cat, got)
		if errors.Is(err, ErrCatalogChanged) {
			// It changed while being read: once more, from the start.
			if got, err = s.read(cctx, l, "/api/v1/federation/peer/catalog?page=0", "", &cat); err == nil {
				err = s.importPages(cctx, l, cat, got)
			}
		}
		if err == nil {
			err = s.store.SetCatalogTag(context.WithoutCancel(ctx), l.ID, importVersion+":"+got)
		}
		s.forgetOrigins()
		if s.imported != nil {
			s.imported()
		}
	}
	msg := ""
	if err == nil {
		// It answered, signed: alive (a dead link is one silent both ways).
		_ = s.store.Seen(context.WithoutCancel(ctx), l.ID, s.now())
	}
	if err != nil {
		msg = err.Error()
		var fe *Error
		if errors.As(err, &fe) {
			msg = fe.Code
		}
		level := slog.LevelInfo
		if msg == l.SyncError {
			level = slog.LevelDebug // said already: a server that is off is asked often
		}
		s.log.Log(ctx, level, "federation: shares not read", slog.String("peer", Fingerprint(l.PeerKey)), slog.Any("error", err))
	}
	if serr := s.store.SetSync(context.WithoutCancel(ctx), l.ID, s.now(), msg); serr != nil && err == nil {
		err = serr
	}
	if msg != l.SyncError {
		s.forgetOrigins() // its works are greyed, or no longer
	}
	if err == nil && s.synced != nil {
		s.synced(l.ID)
	}
	return err
}

// Offline says that the link's other server did not answer when last asked.
func (l Link) Offline() bool { return l.SyncError == ErrUnreachable.Code }

// recheckEvery bounds the readings out of turn of a link.
const recheckEvery = time.Minute

// recheck reads a link's shares now, behind the request that found its server
// silent, or heard from it again: its works turn grey, or come back, without
// waiting for the next turn.
func (s *Service) recheck(linkID id.ID) {
	s.mu.Lock()
	now := s.now()
	if at, ok := s.rechecked[linkID]; ok && now.Sub(at) < recheckEvery {
		s.mu.Unlock()
		return
	}
	if s.rechecked == nil {
		s.rechecked = map[id.ID]time.Time{}
	}
	s.rechecked[linkID] = now
	s.mu.Unlock()
	go s.syncNow(linkID)
}

// renamed keeps the name the other server gives itself in its catalogue, when
// it changed since the link was made (V1 review, 1.11). The link's own label,
// given on this side, stays in front of it.
func (s *Service) renamed(ctx context.Context, l Link, name string) {
	n := clip(name, maxLabel, "")
	if n == "" || n == l.PeerName {
		return
	}
	if err := s.store.SetPeerName(ctx, l.ID, n); err != nil {
		s.log.InfoContext(ctx, "federation: new name not kept", slog.String("peer", Fingerprint(l.PeerKey)), slog.Any("error", err))
	}
}

// importVersion is how this server writes what a link brings. Raise it when the import
// keeps more (a new field): the tags kept by the older one no longer count, and every
// link is read whole once.
const importVersion = "1"

// Bounds of what a link brings: 300 000 works, seasons and episodes, in pages
// of 2 000 at most (a server sends 500).
const (
	maxPages     = 1000
	maxPageItems = 2000
	maxLinkItems = 300_000
)

// importPages writes a catalogue whose first page is read, then reads and
// writes the others, each in its own transaction.
func (s *Service) importPages(ctx context.Context, l Link, first Catalog, tag string) error {
	st := NewImportState()
	pages := max(first.Pages, 1)
	if pages > maxPages {
		return ErrPeerRefused
	}
	cat := first
	total := 0
	for k := 0; ; k++ {
		// A linked server that sends more than any library holds is refused,
		// before its pages fill this server's memory or database.
		total += len(cat.Items)
		if len(cat.Items) > maxPageItems || total > maxLinkItems || len(cat.Libraries) > 200 {
			return ErrPeerRefused
		}
		if err := s.store.ImportPage(ctx, l, cat, s.now(), st, k == pages-1); err != nil {
			return err
		}
		s.keepPreviews(ctx, l, cat)
		if k == pages-1 {
			return nil
		}
		cat = Catalog{}
		path := "/api/v1/federation/peer/catalog?page=" + strconv.Itoa(k+1) + "&tag=" + url.QueryEscape(tag)
		if _, err := s.read(ctx, l, path, "", &cat); err != nil {
			return err
		}
		if cat.Page != k+1 || cat.Pages != pages {
			return ErrCatalogChanged
		}
	}
}

// revive asks again, signed, a server that said it no longer knows the link
// (it may have come back from a backup). Its signed answer brings the link
// back; it is read then. At most once an hour a link.
func (s *Service) revive(ctx context.Context, l Link) {
	s.mu.Lock()
	if s.revived == nil {
		s.revived = map[id.ID]time.Time{}
	}
	if time.Since(s.revived[l.ID]) < time.Hour {
		s.mu.Unlock()
		return
	}
	s.revived[l.ID] = time.Now()
	s.mu.Unlock()
	if s.reviveNow(ctx, l) {
		go s.syncNow(l.ID)
	}
}

// reviveNow asks the other server once; true when the link is back.
func (s *Service) reviveNow(ctx context.Context, l Link) bool {
	cctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	var cat Catalog
	if _, err := s.read(cctx, l, "/api/v1/federation/peer/catalog?page=0", "", &cat); err != nil {
		return false
	}
	l.State = StateActive
	if err := s.store.UpdateLink(ctx, l, s.now()); err != nil {
		return false
	}
	s.log.InfoContext(ctx, "federation: the other server knows the link again", slog.String("peer", Fingerprint(l.PeerKey)))
	s.forgetOrigins()
	s.tunnelsNow()
	return true
}

// SyncLink reads a link's shares now (the account's « Refresh »).
func (s *Service) SyncLink(ctx context.Context, p identity.Principal, linkID id.ID) (Link, error) {
	l, err := s.owned(ctx, p, linkID)
	if err != nil {
		return Link{}, err
	}
	// Undone over there: asked again, in case it came back (a backup).
	if l.State == StateRevokedByPeer {
		if !s.reviveNow(ctx, l) {
			return Link{}, ErrPeerUnknown
		}
		l.State = StateActive
	}
	if err := s.Sync(ctx, l); err != nil {
		return Link{}, err
	}
	return s.store.Link(ctx, linkID)
}

// syncNow reads a link's shares in the background, once at a time.
func (s *Service) syncNow(linkID id.ID) {
	s.mu.Lock()
	if s.syncing[linkID] {
		s.mu.Unlock()
		return
	}
	s.syncing[linkID] = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		delete(s.syncing, linkID)
		s.mu.Unlock()
	}()
	ctx, cancel := context.WithTimeout(context.Background(), 31*time.Minute)
	defer cancel()
	l, err := s.store.Link(ctx, linkID)
	if err != nil {
		return
	}
	guard.Do(s.log, "federation sync", func() { _ = s.Sync(ctx, l) })
}

// endInterrupted marks failed the copies a stop of this server cut: nothing takes them up again, and
// they would show as running for ever (audit V1, 6.7). Asked again, a copy starts anew.
func (s *Service) endInterrupted(ctx context.Context) {
	links, err := s.store.Links(ctx, nil)
	if err != nil {
		return
	}
	for _, l := range links {
		cs, err := s.store.Copies(ctx, l.ID)
		if err != nil {
			continue
		}
		for _, c := range cs {
			if c.State == "running" || c.State == "queued" {
				c.State, c.Error, c.UpdatedAt = "failed", "interrupted", s.now()
				_ = s.store.UpdateCopy(ctx, c)
			}
		}
	}
}

// DeadAfter: a link whose other server neither answered nor called for this
// long is reported to its account, once, until it answers again (links v2:
// "lien mort signalé"). A home server off for a weekend stays quiet.
const DeadAfter = 3 * 24 * time.Hour

// Dead says whether the link's other server has been silent past DeadAfter.
func (l Link) Dead(now time.Time) bool {
	last := l.CreatedAt
	if l.LastSeen != nil && l.LastSeen.After(last) {
		last = *l.LastSeen
	}
	return l.State == StateActive && now.Sub(last) > DeadAfter
}

// reportDead tells each link's account, once, that its other server is silent.
func (s *Service) reportDead(ctx context.Context) {
	links, err := s.store.Links(ctx, nil)
	if err != nil {
		return
	}
	now := s.now()
	for _, l := range links {
		if !l.Dead(now) || l.DeadNotified != nil {
			continue
		}
		s.log.InfoContext(ctx, "federation: the other server has been silent for days", slog.String("peer", Fingerprint(l.PeerKey)), slog.String("link", id.Encode(id.Link, l.ID)))
		if s.o.LinkDead != nil {
			s.o.LinkDead(ctx, l)
		}
		_ = s.store.DeadNotified(ctx, l.ID, now)
	}
}

// offlineEvery: how often a server that does not answer is asked again, until it
// is counted as dead: its works must not stay grey long once it is back.
const offlineEvery = 2 * time.Minute

// Run reads every link's shares every SyncEvery, until ctx ends.
func (s *Service) Run(ctx context.Context) {
	go s.watchRights(ctx)
	s.endInterrupted(ctx)
	t := time.NewTimer(time.Minute)
	defer t.Stop()
	var lastAll time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		links, err := s.store.Links(ctx, nil)
		if err == nil {
			// Every link in its turn; between two turns, those that do not answer.
			all := lastAll.IsZero() || s.now().Sub(lastAll) >= SyncEvery-offlineEvery/2
			if all {
				lastAll = s.now()
			}
			for _, l := range links {
				if l.State == StateActive && ctx.Err() == nil && (all || l.Offline() && !l.Dead(s.now())) {
					s.syncNow(l.ID)
				}
				if all && l.State == StateRevokedByPeer && ctx.Err() == nil {
					s.revive(ctx, l)
				}
			}
			s.reportDead(ctx)
		}
		t.Reset(offlineEvery)
	}
}
