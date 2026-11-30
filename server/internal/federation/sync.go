package federation

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strconv"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// Sync reads what the other server shares on a link and writes it into this
// server's catalogue, as linked libraries (ADR 0050, section 2).
func (s *Service) Sync(ctx context.Context, l Link) error {
	if l.State != StateActive {
		return ErrSuspended
	}
	cctx, cancel := context.WithTimeout(ctx, 30*time.Minute) // a large library comes in many pages
	defer cancel()
	var cat Catalog
	s.mu.Lock()
	etag := s.etags[l.ID]
	s.mu.Unlock()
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
			s.mu.Lock()
			s.etags[l.ID] = got
			s.mu.Unlock()
		}
		s.forgetOrigins()
		if s.imported != nil {
			s.imported()
		}
	}
	msg := ""
	if err != nil {
		msg = err.Error()
		var fe *Error
		if errors.As(err, &fe) {
			msg = fe.Code
		}
		s.log.InfoContext(ctx, "federation: shares not read", slog.String("peer", Fingerprint(l.PeerKey)), slog.Any("error", err))
	}
	if serr := s.store.SetSync(context.WithoutCancel(ctx), l.ID, s.now(), msg); serr != nil && err == nil {
		err = serr
	}
	return err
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
	_ = s.Sync(ctx, l)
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

// Run reads every link's shares every SyncEvery, until ctx ends.
func (s *Service) Run(ctx context.Context) {
	go s.watchRights(ctx)
	s.endInterrupted(ctx)
	t := time.NewTimer(time.Minute)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		links, err := s.store.Links(ctx, nil)
		if err == nil {
			for _, l := range links {
				if l.State == StateActive && ctx.Err() == nil {
					s.syncNow(l.ID)
				}
				if l.State == StateRevokedByPeer && ctx.Err() == nil {
					s.revive(ctx, l)
				}
			}
		}
		t.Reset(SyncEvery)
	}
}
