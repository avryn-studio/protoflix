package app

import (
	"context"
	"log/slog"
	"strconv"

	"protoflix/server/internal/arrivalwatch"
	"protoflix/server/internal/catalog"
	"protoflix/server/internal/events"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/notify"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/requests"
	reqsqlstore "protoflix/server/internal/requests/sqlstore"
	"protoflix/server/internal/sqlitedb"
)

// titleSource is where the « Demandes » module looks for titles, nil while none is set up.
func (m *metadataParts) titleSource() metadata.Provider { return m.provider("provider:tmdb") }

// newRequests completes the « Demandes » module (ADR 0071) with the catalogue, the accounts and the
// notifications. It returns what watches for arrivals, to run.
func newRequests(db *sqlitedb.DB, m *metadataParts, cat *catalog.Service, bus *events.Bus, notes *notify.Service, log *slog.Logger) *arrivalwatch.Watcher {
	w := arrivalwatch.New(bus)
	m.requests.Complete(requests.Options{Store: reqsqlstore.New(db), Accounts: fedAccounts{sqlstore.New(db)}, Titles: cat, Source: m.titleSource, Bus: bus,
		Tell: func(ctx context.Context, n requests.News) error { return notes.Add(ctx, requestNews(n)) },
		Look: w.Poke, Logger: log.With(slog.String("component", "requests"))})
	w.Add(m.requests.LookForArrivals)
	return w
}

// requestNews is what happens to a request, as a notification.
func requestNews(n requests.News) notify.Notification {
	r := n.Request
	params := map[string]string{"title": r.Title}
	if r.Year > 0 {
		params["year"] = strconv.Itoa(r.Year)
	}
	if r.Ref.Season >= 0 {
		params["season"] = strconv.Itoa(r.Ref.Season)
	}
	out := notify.Notification{Account: &n.Account, Params: params, Key: n.Key}
	switch n.Kind {
	case requests.NewRequest:
		// Outside: what is asked for, never by whom.
		outside := map[string]string{}
		for k, v := range params {
			outside[k] = v
		}
		params["from"] = n.From
		out.Account, out.Kind, out.Outside = nil, notify.RequestNew, outside
	case requests.TitleArrived:
		params["item"] = id.Encode(id.Item, n.Item)
		out.Kind = notify.TitleArrived
	default:
		out.Kind = notify.RequestAccepted
		if r.State == requests.Refused {
			out.Kind = notify.RequestRefused
		}
	}
	return out
}
