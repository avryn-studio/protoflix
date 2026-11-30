// Package indexsearch is the port of search through indexers the administrator adds
// himself (ADR 0024). ProtoFlix supplies and suggests none: it indexes nothing. Both
// sides of the module protocol are here.
package indexsearch

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"protoflix/server/internal/modules/protocol"
)

// MethodQuery is the call a search module answers.
const MethodQuery = "search.query"

// Limits on what is asked and what comes back.
const (
	MaxQuery   = 200
	MaxResults = 100
	maxMagnet  = 8 << 10
	callLimit  = 45 * time.Second
)

// Result is one thing found. Only what can be handed to a client or a debrid
// service comes back: a magnet.
type Result struct {
	Title   string `json:"title"`
	Size    int64  `json:"size"`
	Seeders int    `json:"seeders"`
	Magnet  string `json:"magnet"`
	Source  string `json:"source"`
}

// Answer is the whole of a search. Failed names the indexers that did not answer,
// so that a partial answer is not taken for a complete one.
type Answer struct {
	Results []Result `json:"results"`
	Failed  []string `json:"failed,omitempty"`
}

// Provider searches.
type Provider interface {
	Query(ctx context.Context, query string) (Answer, error)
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
func (r Remote) Query(ctx context.Context, query string) (Answer, error) {
	limited, cancel := context.WithTimeout(ctx, callLimit)
	defer cancel()
	var a Answer
	if err := r.Call(limited, MethodQuery, queryRequest{query}, &a); err != nil {
		if ctx.Err() != nil {
			return Answer{}, ctx.Err()
		}
		return Answer{}, ErrUnavailable
	}
	out := Answer{Results: []Result{}}
	seen := map[string]bool{}
	for _, x := range a.Results {
		if len(out.Results) == MaxResults {
			break
		}
		if !ValidMagnet(x.Magnet) || seen[x.Magnet] {
			continue
		}
		seen[x.Magnet] = true
		x.Title, x.Source = protocol.Text(x.Title), protocol.Text(x.Source)
		x.Size, x.Seeders = max(x.Size, 0), max(x.Seeders, 0)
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

type queryRequest struct {
	Query string `json:"query"`
}

// Handle answers the server's calls in a module, with the given provider.
func Handle(ctx context.Context, p Provider, method string, params json.RawMessage) (any, error) {
	if method != MethodQuery {
		return nil, protocol.Errorf(protocol.CodeUnknown, "no method %s", method)
	}
	var q queryRequest
	if err := json.Unmarshal(params, &q); err != nil {
		return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
	}
	a, err := p.Query(ctx, q.Query)
	if err != nil {
		return nil, protocol.Errorf(protocol.CodeUnavailable, "%s", err.Error())
	}
	return a, nil
}
