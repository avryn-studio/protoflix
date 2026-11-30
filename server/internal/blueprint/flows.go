package blueprint

import "sort"

// Where what is sensitive goes (docs/design/etude-tout-en-graphe.md). The check
// follows two things along the links, through variables, kept values and
// functions, up to the requests:
//   - each secret setting: the hosts it may be sent to, shown at install;
//   - what tells about a person's viewing (the work shown, the position, the
//     parameters and answers of a screen, what is kept per person): the hosts
//     that receive it, shown at install too.
// The following is deliberately wide: a value counts as carrying everything its
// card reads, and a function's outputs everything its inputs and body carry.

// Viewing is the mark of a person's viewing.
const viewing = "viewing"

// PublicHost stands for any public address (http.public) in SecretHosts and Viewing.
const PublicHost = "public"

// Account is the mark of the account a role is given (a debrid service's
// password and token): the hosts that receive it are shown at install.
const Account = "account"

type outRef struct {
	n *CNode
	i int
}

// flows fills SecretHosts and Viewing in the analysis.
func (c *checker) flows() {
	units := []*Unit{c.prog.Main}
	for _, f := range c.g.Functions {
		if u := c.prog.Functions[f.Name]; u != nil {
			units = append(units, u)
		}
	}
	marks := map[outRef]map[string]bool{}
	vars := map[string]map[string]bool{}   // what each variable may hold
	stored := map[string]bool{}            // what the kept values may hold
	returns := map[*Unit]map[string]bool{} // what a function gives back
	entries := map[*Unit]map[string]bool{} // what a function is given
	add := func(dst map[string]bool, src map[string]bool) bool {
		changed := false
		for k := range src {
			if !dst[k] {
				dst[k] = true
				changed = true
			}
		}
		return changed
	}
	ins := func(n *CNode) map[string]bool {
		out := map[string]bool{}
		for _, in := range n.Ins {
			if in.From != nil {
				add(out, marks[outRef{in.From, in.FromOut}])
			}
		}
		return out
	}
	set := func(n *CNode, i int, m map[string]bool) bool {
		r := outRef{n, i}
		if marks[r] == nil {
			marks[r] = map[string]bool{}
		}
		return add(marks[r], m)
	}
	for round := 0; round < 32; round++ {
		changed := false
		for _, u := range units {
			for _, n := range u.Nodes {
				m := ins(n)
				switch n.Card.Kind {
				case "settings.get":
					if c.env.Settings[n.Cfg.Str("key")] == "secret" {
						m["secret:"+n.Cfg.Str("key")] = true
					}
				case "event.surface_render", "event.surface_action", "event.search", "event.transfer_add", "event.transfer_status",
					"event.debrid_connect", "event.debrid_unlock", "event.debrid_submit", "event.debrid_torrent",
					"event.subtitles_search", "event.subtitles_fetch", "event.downloads_route", "event.tv_recording":
					for i, p := range n.Outs {
						switch {
						// The account a role is given: its password, its token.
						case p.Type == Secret:
							changed = set(n, i, map[string]bool{Account: true}) || changed
						// A subtitle asked for tells which work someone watches.
						case n.Card.Kind == "event.subtitles_search" || n.Card.Kind == "event.subtitles_fetch" || n.Card.Kind == "event.tv_recording":
							changed = set(n, i, map[string]bool{viewing: true}) || changed
						// What someone watches, searches or downloads.
						case p.Name == "item" || p.Name == "position_ms" || p.Name == "params" || p.Name == "values" || p.Name == "query" ||
							p.Name == "magnet" || p.Name == "link" || p.Name == "ref" || p.Name == "source":
							changed = set(n, i, map[string]bool{viewing: true}) || changed
						}
					}
					continue
				case "store.set":
					changed = add(stored, m) || changed
				case "store.get":
					add(m, stored)
					if n.Cfg.Str("scope") == ScopeSubject {
						m[viewing] = true
					}
				case "var.set":
					if n.Var != nil {
						if vars[n.Var.Name] == nil {
							vars[n.Var.Name] = map[string]bool{}
						}
						changed = add(vars[n.Var.Name], m) || changed
					}
				case "var.get":
					if n.Var != nil {
						add(m, vars[n.Var.Name])
						if n.Var.Scope == ScopeSubject {
							m[viewing] = true
						}
					}
				case "function.entry":
					add(m, entries[u])
				case "function.return":
					if returns[u] == nil {
						returns[u] = map[string]bool{}
					}
					changed = add(returns[u], m) || changed
				case "function.call":
					if n.Callee != nil {
						if entries[n.Callee] == nil {
							entries[n.Callee] = map[string]bool{}
						}
						changed = add(entries[n.Callee], m) || changed
						add(m, returns[n.Callee])
					}
				}
				for i := range n.Outs {
					changed = set(n, i, m) || changed
				}
			}
		}
		if !changed {
			break
		}
	}
	secretHosts := map[string]map[string]bool{}
	seen := map[string]bool{}
	accounts := map[string]bool{}
	for _, u := range units {
		for _, n := range u.Nodes {
			var host string
			switch n.Card.Kind {
			// A recording's address is the graph's: as wide as any public one.
			case "http.public", "return.tv_recording":
				host = PublicHost
			case "http.request":
				r, ok := n.Extra.(*HTTPRequest)
				if !ok {
					continue
				}
				host = r.Host
				if host == "" {
					host = "setting:" + r.Setting
				}
			default:
				continue
			}
			for k := range ins(n) {
				if k == viewing {
					seen[host] = true
				} else if k == Account {
					accounts[host] = true
				} else if key, ok := cutPrefix(k, "secret:"); ok {
					if secretHosts[key] == nil {
						secretHosts[key] = map[string]bool{}
					}
					secretHosts[key][host] = true
				}
			}
		}
	}
	a := &c.prog.Analysis
	a.SecretHosts = map[string][]string{}
	for k, hs := range secretHosts {
		a.SecretHosts[k] = keys(hs)
	}
	a.Viewing = keys(seen)
	sort.Strings(a.Viewing)
	a.Account = keys(accounts)
}

func cutPrefix(s, p string) (string, bool) {
	if len(s) >= len(p) && s[:len(p)] == p {
		return s[len(p):], true
	}
	return "", false
}
