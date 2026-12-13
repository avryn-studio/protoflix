package downloads

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/indexsearch"
	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/platform/id"
)

// KindSearchResult asks for what a search found: Source is the result's Ref. The
// address of a .torrent file often carries the administrator's key: it stays here.
const KindSearchResult = "search_result"

const (
	foundLife = time.Hour
	maxFound  = 4000
)

type foundTorrent struct {
	url   string
	owner id.ID
	at    time.Time
}

var (
	errNoSearch  = &Error{"search_unavailable", 409, "no search module is enabled"}
	errSearch    = &Error{"search_failed", 502, "the search module did not answer"}
	errFoundGone = &Error{"search_result_gone", 410, "this result is no longer known: search again"}
)

// Search asks the indexers the administrator added. Whoever may add a download may
// search; the terms go to those indexers and are kept nowhere here. files: the
// caller can also add results that are .torrent files.
func (s *Service) Search(ctx context.Context, p identity.Principal, ask indexsearch.Ask, files bool) (indexsearch.Answer, error) {
	if !s.isEnabled() {
		return indexsearch.Answer{}, errDisabled
	}
	if !p.IsAdmin() && !p.Policy.DownloadsAllowed {
		return indexsearch.Answer{}, errForbidden
	}
	ask.Query = strings.TrimSpace(ask.Query)
	if ask.Query == "" || len(ask.Query) > indexsearch.MaxQuery {
		return indexsearch.Answer{}, invalid("query: 1 to 200 characters")
	}
	if ask.Page < 0 || ask.Page > indexsearch.MaxPage {
		return indexsearch.Answer{}, invalid("page: 0 to 49")
	}
	searcher := s.search()
	if searcher == nil {
		return indexsearch.Answer{}, errNoSearch
	}
	a, err := searcher.Query(ctx, ask)
	if err != nil {
		if ctx.Err() != nil {
			return indexsearch.Answer{}, ctx.Err()
		}
		return indexsearch.Answer{}, errSearch
	}
	out := a.Results[:0]
	for _, r := range a.Results {
		r.Ref = ""
		if r.Magnet == "" {
			if !files {
				continue
			}
			r.Ref = s.keepFound(p.AccountID, r.Torrent)
		}
		r.Torrent = ""
		out = append(out, r)
	}
	a.Results = out
	return a, nil
}

func (s *Service) search() indexsearch.Provider {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.searcher
}

func (s *Service) keepFound(owner id.ID, address string) string {
	var b [16]byte
	_, _ = rand.Read(b[:])
	ref := hex.EncodeToString(b[:])
	now := s.now()
	s.foundMu.Lock()
	defer s.foundMu.Unlock()
	if s.found == nil {
		s.found = map[string]foundTorrent{}
	}
	var oldest string
	for k, f := range s.found {
		if now.Sub(f.at) > foundLife {
			delete(s.found, k)
		} else if oldest == "" || f.at.Before(s.found[oldest].at) {
			oldest = k
		}
	}
	if len(s.found) >= maxFound {
		delete(s.found, oldest)
	}
	s.found[ref] = foundTorrent{url: address, owner: owner, at: now}
	return ref
}

// fetchFound turns a result into a magnet or a file.
func (s *Service) fetchFound(ctx context.Context, owner id.ID, r Request) (Request, error) {
	s.foundMu.Lock()
	f, ok := s.found[r.Source]
	s.foundMu.Unlock()
	if !ok || f.owner != owner || s.now().Sub(f.at) > foundLife {
		return r, errFoundGone
	}
	fetcher, ok := s.search().(indexsearch.Fetcher)
	if !ok {
		return r, errNoSearch
	}
	got, err := fetcher.FetchTorrent(ctx, f.url)
	if err != nil {
		if ctx.Err() != nil {
			return r, ctx.Err()
		}
		var e *protocol.Error
		if errors.As(err, &e) {
			return r, &Error{"torrent_file_unavailable", 502, protocol.Text(e.Message)}
		}
		return r, errSearch
	}
	r.Kind, r.Source, r.File = KindTorrentFile, "", got.File
	if got.Magnet != "" {
		r.Kind, r.Source = "magnet", got.Magnet
		return r, nil
	}
	t, err := readTorrent(got.File)
	if err != nil {
		return r, err
	}
	t.addBackups(got.Trackers)
	r.File = t.clean()
	return r, nil
}
