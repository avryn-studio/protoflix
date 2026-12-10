package downloads

import (
	"context"
	"net/url"
	"strings"
	"time"

	"protoflix/server/internal/modules"
)

// The policy of a download, apart from its mechanism (docs/design/
// etude-tout-en-graphe.md): which route a link takes when the person does not
// choose, and the name it starts with. The rest (rights, quotas, disk, resume,
// what the file really is, where it goes) is the server's and stays here.
// A module made without code may take this role ("downloads"): the server asks
// it first, keeps every check on its answer, and decides itself when the module
// does not answer.

// MethodRoute is the call a downloads policy module answers.
const MethodRoute = "downloads.route"

// RouteQuestion is what the policy is asked.
type RouteQuestion struct {
	Kind          string `json:"kind"` // url, magnet
	Source        string `json:"source"`
	Debrid        bool   `json:"debrid"`         // a debrid account is linked and on
	RouteTorrents bool   `json:"route_torrents"` // the administrator sends torrents to it
	RouteHosters  bool   `json:"route_hosters"`  // and links of file hosts
	Client        bool   `json:"client"`         // a download client takes magnets
	// Hoster: the debrid provider lists the link's machine among the file
	// hosts it unlocks (turbobit's trbt.cc, say), which no fixed list keeps up
	// with, and serves that host now. Only while the provider has never given
	// its list does the server's fixed list stand in.
	Hoster bool `json:"hoster"`
}

// RouteAnswer is the policy's choice.
type RouteAnswer struct {
	Route string `json:"route"` // direct, debrid, client
	Name  string `json:"name,omitempty"`
}

// policyLimit bounds the question: a person is waiting.
const policyLimit = 10 * time.Second

// DefaultRoute is the server's own choice: hosters and torrents to the debrid
// account when the administrator says so, other magnets to a client, the rest
// direct; the name from the link.
func DefaultRoute(q RouteQuestion) RouteAnswer {
	a := RouteAnswer{Route: "direct"}
	if q.Debrid && ((q.Kind == "magnet" && q.RouteTorrents) || (q.Kind == "url" && q.RouteHosters && q.Hoster)) {
		a.Route = "debrid"
	} else if q.Kind == "magnet" && q.Client {
		a.Route = "client"
	}
	if u, err := url.Parse(q.Source); err == nil {
		if q.Kind == "magnet" {
			a.Name = strings.TrimSpace(u.Query().Get("dn"))
		} else {
			a.Name = nameFromURL(u)
		}
	}
	return a
}

// policyCaller reaches a policy module.
type policyCaller func(ctx context.Context, method string, params, result any) error

// route asks the policy module when there is one, else decides; an answer
// outside the routes that exist is not one.
func (s *Service) route(ctx context.Context, q RouteQuestion) RouteAnswer {
	s.mu.RLock()
	call := s.policy
	s.mu.RUnlock()
	own := DefaultRoute(q)
	if call == nil {
		return own
	}
	limited, cancel := context.WithTimeout(ctx, policyLimit)
	defer cancel()
	var a RouteAnswer
	if err := call(limited, MethodRoute, q, &a); err != nil {
		s.log.WarnContext(ctx, "downloads: the policy module did not answer; the server decides", "error", err)
		return own
	}
	switch a.Route {
	case "direct", "debrid", "client":
	default:
		s.log.WarnContext(ctx, "downloads: the policy module gave no known route; the server decides", "route", a.Route)
		return own
	}
	if strings.ContainsAny(a.Name, "/\\\x00") {
		a.Name = own.Name
	}
	return a
}

// PolicyProgram is what the store runs for a policy module.
type PolicyProgram interface {
	modules.Module
	modules.Purger
	Close()
	Call(ctx context.Context, method string, params, result any) error
}

// PolicyModule sits around a policy module in the catalogue of modules.
type PolicyModule struct {
	PolicyProgram
	S *Service
}

// Notices of the program, when it has some.
func (m *PolicyModule) Notices() []modules.Notice {
	if n, ok := m.PolicyProgram.(modules.Noticer); ok {
		return n.Notices()
	}
	return nil
}

// Configure starts or stops the program, and asks it the routes while it is on.
func (m *PolicyModule) Configure(ctx context.Context, enabled bool, settings map[string]any) {
	m.PolicyProgram.Configure(ctx, enabled, settings)
	m.S.mu.Lock()
	defer m.S.mu.Unlock()
	if enabled {
		m.S.policy, m.S.policyOwner = m.PolicyProgram.Call, m
	} else if m.S.policyOwner == m {
		m.S.policy, m.S.policyOwner = nil, nil
	}
}

// Close ends the program.
func (m *PolicyModule) Close() {
	m.PolicyProgram.Close()
	m.detach()
}

// Purge removes the program's data.
func (m *PolicyModule) Purge(ctx context.Context) error {
	if err := m.PolicyProgram.Purge(ctx); err != nil {
		return err
	}
	m.detach()
	return nil
}

func (m *PolicyModule) detach() {
	m.S.mu.Lock()
	defer m.S.mu.Unlock()
	if m.S.policyOwner == m {
		m.S.policy, m.S.policyOwner = nil, nil
	}
}
