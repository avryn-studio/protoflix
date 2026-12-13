package downloads

import (
	"context"
	"log/slog"
	"net/url"
	"time"

	"protoflix/server/internal/debrid/remote"
)

// What really happens with the provider's hosts (ADR 0017, 2026-12-12): its
// list says « up » for hosts it then has no server for, so their state here
// comes from this server's own downloads.

const (
	// hosterRefusedFor: a refusal nothing has confirmed since no longer says
	// how the host is now. Downloads that wait ask again within it.
	hosterRefusedFor = 12 * time.Hour
	// hosterServedFor: bytes that came longer ago say nothing of today.
	hosterServedFor = 24 * time.Hour
	// hosterMeterEvery bounds the writes, and what a crash leaves uncounted.
	hosterMeterEvery = 30 * time.Second
	// hostBusyCode is a download waiting for its host to be served again, then
	// its failure when it never was.
	hostBusyCode = "debrid_host_busy"
)

// fetchTries: a download's own attempts; one asked for by hand adds to them.
const fetchTries = 8

// hostBusyWaits is when a download whose host has no server asks again, after
// each attempt: soon for a short outage, over a whole day for a daily quota.
var hostBusyWaits = []time.Duration{5 * time.Minute, 20 * time.Minute, time.Hour, 2 * time.Hour, 4 * time.Hour, 8 * time.Hour, 8 * time.Hour}

func hostBusyWait(attempt int) time.Duration {
	return hostBusyWaits[min(max(attempt, 1), len(hostBusyWaits))-1]
}

// HosterFact is what this server saw of one of the provider's domains.
type HosterFact struct {
	Domain              string
	ServedAt, RefusedAt *time.Time
	// UsedToday are the bytes received from it on the day asked about.
	UsedToday int64
}

// today is the day a quota's use is counted under: the server's own.
func (s *Service) today() string { return s.now().In(time.Local).Format(time.DateOnly) }

// hosterDomain is the listed domain a link is on, else its machine: what its
// facts are kept under. Never more of the link.
func (s *Service) hosterDomain(ctx context.Context, link string) string {
	u, err := url.Parse(link)
	if err != nil {
		return ""
	}
	h := remote.CleanDomain(u.Hostname())
	domains, _, _ := s.hostersNow(ctx)
	if d, ok := listedDomain(domains, h); ok {
		return d
	}
	return h
}

// hosterRefused notes that the provider had no server for a host.
func (s *Service) hosterRefused(ctx context.Context, domain string) {
	if domain == "" {
		return
	}
	if err := s.o.Store.HosterRefused(context.WithoutCancel(ctx), "megadebrid", domain, s.now()); err != nil {
		s.log.WarnContext(ctx, "downloads: the host's refusal is not kept", slog.Any("error", err))
	}
}

// hosterMeter counts what a download receives from a host: proof that it is
// served, and its use of the day. A nil meter counts nothing.
type hosterMeter struct {
	s           *Service
	domain      string
	seen, saved int64
	at          time.Time
}

// meterOf is the meter of a debrided link, from the bytes already there.
func (s *Service) meterOf(d *Download, have int64) *hosterMeter {
	if d.Hoster == "" || d.Route != "debrid" {
		return nil
	}
	return &hosterMeter{s: s, domain: d.Hoster, seen: have, saved: have}
}

// saw is told how many bytes are there now.
func (m *hosterMeter) saw(ctx context.Context, total int64) {
	if m == nil {
		return
	}
	m.seen = total
	if m.at.IsZero() || time.Since(m.at) >= hosterMeterEvery {
		m.save(ctx)
	}
}

// save writes what is not yet counted.
func (m *hosterMeter) save(ctx context.Context) {
	if m == nil || m.seen <= m.saved {
		return
	}
	if err := m.s.o.Store.HosterServed(context.WithoutCancel(ctx), "megadebrid", m.domain, m.s.today(), m.seen-m.saved, m.s.now()); err != nil {
		m.s.log.WarnContext(ctx, "downloads: the host's use is not counted", slog.Any("error", err))
		return
	}
	m.saved, m.at = m.seen, time.Now()
}

// HosterState says what is known of a host, and how.
type HosterState string

const (
	// HosterAnnounced: only the provider's list says it is served.
	HosterAnnounced HosterState = "announced"
	// HosterWorking: this server received a file from it lately.
	HosterWorking HosterState = "working"
	// HosterRefusedState: the provider had no server for it the last time.
	HosterRefusedState HosterState = "refused"
	// HosterDown: the provider's list says it is not served.
	HosterDown HosterState = "down"
)

// hosterState weighs the list and what was seen.
func hosterState(down bool, served, refused *time.Time, now time.Time) HosterState {
	switch {
	case down:
		return HosterDown
	case refused != nil && (served == nil || refused.After(*served)) && now.Sub(*refused) < hosterRefusedFor:
		return HosterRefusedState
	case served != nil && now.Sub(*served) < hosterServedFor:
		return HosterWorking
	}
	return HosterAnnounced
}

func later(a, b *time.Time) *time.Time {
	if a == nil || (b != nil && b.After(*a)) {
		return b
	}
	return a
}
