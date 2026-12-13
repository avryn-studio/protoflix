// Package indexsearch is the port of search through indexers the administrator adds
// himself (ADR 0024). ProtoFlix supplies and suggests none: it indexes nothing. Both
// sides of the module protocol are here.
package indexsearch

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"strings"
	"time"

	"protoflix/server/internal/modules/protocol"
)

// MethodQuery is the call a search module answers.
const MethodQuery = "search.query"

// Limits on what is asked and what comes back.
const (
	MaxQuery   = 200
	MaxResults = 400 // one page, all the indexers together
	MaxPage    = 49
	maxMagnet  = 8 << 10
	maxAddress = 4 << 10
	callLimit  = 45 * time.Second
)

// MethodFetch asks a module, from 1.1.0, for the .torrent file of a result.
const MethodFetch = "search.fetch"

// Result is one thing found. Only what can be handed to a client or a debrid
// service comes back: a magnet, or the address of a .torrent file.
type Result struct {
	Title   string `json:"title"`
	Size    int64  `json:"size"`
	Seeders int    `json:"seeders"`
	Magnet  string `json:"magnet"`
	Source  string `json:"source"`
	// From 1.2.0 of the module; zero or empty: the indexer does not say.
	Leechers  *int   `json:"leechers,omitempty"` // nil: not said
	Grabs     int    `json:"grabs,omitempty"`
	Published string `json:"published,omitempty"` // RFC 3339
	Kind      string `json:"kind,omitempty"`      // movie, series, music or other
	// Health says how likely it is to arrive, from its sources; set by the server.
	Health string `json:"health,omitempty"`
	// Torrent is that address, between the module and the server only: it often
	// carries the administrator's key. Whoever searched gets Ref instead.
	Torrent string `json:"torrent,omitempty"`
	Ref     string `json:"ref,omitempty"`
}

// Answer is the whole of a search. Failed names the indexers that did not answer,
// so that a partial answer is not taken for a complete one.
type Answer struct {
	Results []Result `json:"results"`
	Failed  []string `json:"failed,omitempty"`
	// More: at least one indexer has a next page.
	More bool `json:"more,omitempty"`
}

// Ask is a search. Page starts at 0; a module before 1.2.0 only knows that one.
type Ask struct {
	Query string `json:"query"`
	Page  int    `json:"page,omitempty"`
}

// UnknownSeeders is what a module reports for an indexer that does not count them.
const UnknownSeeders = -1

// health: a torrent nobody shares never arrives, one that few share may stop on the way.
func health(seeders int) string {
	switch {
	case seeders < 0:
		return "unknown"
	case seeders == 0:
		return "dead"
	case seeders < 5:
		return "weak"
	case seeders < 20:
		return "fair"
	}
	return "good"
}

// Provider searches.
type Provider interface {
	Query(ctx context.Context, ask Ask) (Answer, error)
}

// File is the .torrent file of a result, or its magnet when the indexer gives that.
type File struct {
	File   []byte `json:"file,omitempty"`
	Magnet string `json:"magnet,omitempty"`
	// Trackers are the backup addresses the administrator set; only those of the
	// file's own site are for it, since they carry an account's key.
	Trackers []string `json:"trackers,omitempty"`
}

// Fetcher is a provider that brings the file of a result.
type Fetcher interface {
	FetchTorrent(ctx context.Context, address string) (File, error)
}

// ErrUnavailable: the module does not answer.
var ErrUnavailable = errors.New("le module de recherche ne répond pas")

// Caller reaches the running program.
type Caller func(ctx context.Context, method string, params, result any) error

// Remote is the server's side. What comes back is checked: the program chooses what
// an administrator reads and what a click hands to a client.
type Remote struct{ Call Caller }

var _ Provider = Remote{}

// Query implements Provider.
func (r Remote) Query(ctx context.Context, ask Ask) (Answer, error) {
	limited, cancel := context.WithTimeout(ctx, callLimit)
	defer cancel()
	var a Answer
	if err := r.Call(limited, MethodQuery, ask, &a); err != nil {
		if ctx.Err() != nil {
			return Answer{}, ctx.Err()
		}
		return Answer{}, ErrUnavailable
	}
	out := Answer{Results: []Result{}, More: a.More}
	seen := map[string]bool{}
	for _, x := range a.Results {
		if len(out.Results) == MaxResults {
			break
		}
		if !ValidMagnet(x.Magnet) {
			x.Magnet = ""
		}
		key := x.Magnet
		if key == "" {
			if key = x.Torrent; !ValidTorrent(key) {
				continue
			}
		}
		if seen[key] {
			continue
		}
		seen[key] = true
		x.Title, x.Source = protocol.Text(x.Title), protocol.Text(x.Source)
		x.Health = health(x.Seeders)
		x.Size, x.Seeders, x.Grabs = max(x.Size, 0), max(x.Seeders, 0), max(x.Grabs, 0)
		if x.Leechers != nil && *x.Leechers < 0 {
			x.Leechers = nil
		}
		if _, err := time.Parse(time.RFC3339, x.Published); err != nil {
			x.Published = ""
		}
		if !slices.Contains([]string{"movie", "series", "music", "other"}, x.Kind) {
			x.Kind = ""
		}
		out.Results = append(out.Results, x)
	}
	for _, f := range a.Failed {
		if len(out.Failed) < 32 {
			out.Failed = append(out.Failed, protocol.Text(f))
		}
	}
	return out, nil
}

// ValidMagnet is what the rest of the server accepts as a magnet.
func ValidMagnet(m string) bool {
	return len(m) <= maxMagnet && strings.HasPrefix(m, "magnet:?") && strings.Contains(m, "xt=urn:btih:")
}

// ValidTorrent is the address of a .torrent file, as far as its words go.
func ValidTorrent(address string) bool {
	return len(address) <= maxAddress && (strings.HasPrefix(address, "https://") || strings.HasPrefix(address, "http://"))
}

// FetchTorrent implements Fetcher.
func (r Remote) FetchTorrent(ctx context.Context, address string) (File, error) {
	limited, cancel := context.WithTimeout(ctx, callLimit)
	defer cancel()
	var f File
	if err := r.Call(limited, MethodFetch, fetchRequest{address}, &f); err != nil {
		return File{}, err
	}
	if f.Magnet != "" && !ValidMagnet(f.Magnet) {
		return File{}, ErrUnavailable
	}
	return f, nil
}

type fetchRequest struct {
	URL string `json:"url"`
}

// Handle answers the server's calls in a module, with the given provider.
func Handle(ctx context.Context, p Provider, method string, params json.RawMessage) (any, error) {
	if f, ok := p.(Fetcher); ok && method == MethodFetch {
		var q fetchRequest
		if err := json.Unmarshal(params, &q); err != nil {
			return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
		}
		got, err := f.FetchTorrent(ctx, q.URL)
		if err != nil {
			return nil, protocol.Errorf(protocol.CodeUnavailable, "%s", err.Error())
		}
		return got, nil
	}
	if method != MethodQuery {
		return nil, protocol.Errorf(protocol.CodeUnknown, "no method %s", method)
	}
	var q Ask
	if err := json.Unmarshal(params, &q); err != nil {
		return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
	}
	a, err := p.Query(ctx, q)
	if err != nil {
		return nil, protocol.Errorf(protocol.CodeUnavailable, "%s", err.Error())
	}
	return a, nil
}

// Site is the word that names a site whatever its domain: "exemple9" for
// tracker.exemple9.org and exemple9.tw. Empty for an address without one.
func Site(host string) string {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	if _, err := netip.ParseAddr(host); err == nil {
		return ""
	}
	labels := strings.Split(host, ".")
	i := len(labels) - 2
	if i > 0 && slices.Contains([]string{"co", "com", "net", "org", "gov", "ac"}, labels[i]) {
		i--
	}
	if i < 0 {
		return ""
	}
	return labels[i]
}
