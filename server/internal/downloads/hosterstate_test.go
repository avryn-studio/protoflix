package downloads

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"protoflix/server/internal/debrid"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
)

func (m *memStore) fact(domain string) *HosterFact {
	if m.facts == nil {
		m.facts = map[string]*HosterFact{}
	}
	if m.facts[domain] == nil {
		m.facts[domain] = &HosterFact{Domain: domain}
	}
	return m.facts[domain]
}
func (m *memStore) HosterServed(_ context.Context, _, domain, _ string, n int64, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	f := m.fact(domain)
	f.ServedAt, f.UsedToday = &at, f.UsedToday+n
	return nil
}
func (m *memStore) HosterRefused(_ context.Context, _, domain string, at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.fact(domain).RefusedAt = &at
	return nil
}
func (m *memStore) HosterFacts(context.Context, string, string) ([]HosterFact, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var out []HosterFact
	for _, f := range m.facts {
		out = append(out, *f)
	}
	return out, nil
}

// unlocking lists hosts, and unlocks as told.
type unlocking struct {
	listingDebrid
	link *string
	err  *error
}

func (u unlocking) Unlock(context.Context, string, string) (string, error) { return *u.link, *u.err }
func (u unlocking) Hosters(context.Context) ([]debrid.Hoster, error) {
	return []debrid.Hoster{{Name: "Turbobit", Domains: []string{"turbobit.net", "trbt.cc"}, Quota: &debrid.Quota{BytesPerDay: 80e9}},
		{Name: "1Fichier", Domains: []string{"1fichier.com"}, Quota: &debrid.Quota{Unlimited: true}},
		{Name: "Vev", Domains: []string{"vev.example"}}}, nil
}

func hosterEnv(t *testing.T) (*env, *string, *error) {
	e := newEnv(t)
	link, err := new(string), new(error)
	e.s.setProvider(unlocking{link: link, err: err})
	if _, err := e.s.Connect(e.ctx, e.admin, "a", "b"); err != nil {
		t.Fatal(err)
	}
	return e, link, err
}

func (e *env) hoster(name string) HosterView {
	e.t.Helper()
	for _, h := range e.s.Hosters(e.ctx).Hosters {
		if h.Name == name {
			return h
		}
	}
	e.t.Fatalf("no host %s", name)
	return HosterView{}
}

// Mega-Debrid lists turbobit as served and has no server for it (the Pixel,
// 2026-12-12): the host is shown refused, the download waits and asks again,
// on the debrid route.
func TestAHostWithoutServerWaits(t *testing.T) {
	e, _, uerr := hosterEnv(t)
	if h := e.hoster("Turbobit"); h.State != HosterAnnounced || !h.Available || h.Quota == nil || *h.Quota.BytesPerDay != 80e9 {
		t.Fatalf("announced: %+v", h)
	}
	if h := e.hoster("1Fichier"); h.Quota == nil || !h.Quota.Unlimited || h.Quota.BytesPerDay != nil {
		t.Fatalf("unlimited: %+v", h)
	}
	if h := e.hoster("Vev"); h.Quota != nil {
		t.Fatalf("a quota was made up: %+v", h)
	}
	*uerr = &debrid.Error{Code: debrid.CodeRefused, Msg: "Mega-Debrid : Aucun serveur disponible pour cet hébergeur."}
	d, err := e.fetch("https://trbt.cc/x.html", 1)
	var je *jobs.JobError
	if !errors.As(err, &je) || !je.Retryable || je.After != 5*time.Minute {
		t.Fatalf("%+v", err)
	}
	if d.State != Queued || d.ErrCode != hostBusyCode || d.RetryAt == nil || d.Hoster != "trbt.cc" || d.Route != "debrid" {
		t.Fatalf("%+v", d)
	}
	if v := e.s.View(d); v.Hoster != "Turbobit" || v.RetryAt == nil {
		t.Fatalf("%+v", v)
	}
	if h := e.hoster("Turbobit"); h.State != HosterRefusedState || h.RefusedAt == nil || !h.Available {
		t.Fatalf("refused: %+v", h)
	}
	if h := e.s.Hosters(e.ctx).Hosters[0]; h.Name != "Turbobit" {
		t.Fatalf("the refused host is not first: %+v", h)
	}
	// The next link still goes to the provider: direct would fetch a web page.
	if got := e.routeOf("https://turbobit.net/y.html"); got != "debrid" {
		t.Fatalf("route %s", got)
	}
	// The last attempt ends it, saying why.
	d, _ = e.fetch("https://trbt.cc/z.html", 8)
	if d.State != Failed || d.ErrCode != hostBusyCode || d.RetryAt != nil {
		t.Fatalf("%+v", d)
	}
}

// A file gone from its host says nothing of the host.
func TestADeadLinkIsNotTheHostsFault(t *testing.T) {
	e, _, uerr := hosterEnv(t)
	*uerr = &debrid.Error{Code: debrid.CodeRefused, Msg: "Mega-Debrid : Fichier supprimé chez l'hébergeur"}
	if d, _ := e.fetch("https://trbt.cc/x.html", 1); d.State != Failed || d.ErrCode != debrid.CodeRefused {
		t.Fatalf("%+v", d)
	}
	if h := e.hoster("Turbobit"); h.State != HosterAnnounced || h.RefusedAt != nil {
		t.Fatalf("%+v", h)
	}
}

// Bytes received prove the host served, clear an earlier refusal and count
// in its day.
func TestAFileReceivedProvesTheHost(t *testing.T) {
	e, link, _ := hosterEnv(t)
	body := make([]byte, 100_000)
	copy(body, "\x1a\x45\xdf\xa3")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "video/x-matroska")
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	*link = srv.URL + "/film.mkv"
	if err := e.store.HosterRefused(e.ctx, "megadebrid", "turbobit.net", time.Now().Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if _, err := e.fetch("https://trbt.cc/film.mkv", 1); err != nil {
		t.Fatal(err)
	}
	h := e.hoster("Turbobit")
	if h.State != HosterWorking || h.UsedToday != int64(len(body)) || h.ServedAt == nil || h.RefusedAt == nil {
		t.Fatalf("%+v", h)
	}
	// A direct download counts for no host.
	if _, err := e.fetch(srv.URL+"/other.mkv", 1); err != nil {
		t.Fatal(err)
	}
	if got := e.hoster("Turbobit").UsedToday; got != int64(len(body)) {
		t.Fatalf("%d", got)
	}
}

func TestHosterStateAges(t *testing.T) {
	now := time.Now()
	ago := func(d time.Duration) *time.Time { t := now.Add(-d); return &t }
	for i, c := range []struct {
		down            bool
		served, refused *time.Time
		want            HosterState
	}{
		{false, nil, nil, HosterAnnounced},
		{true, ago(time.Minute), nil, HosterDown},
		{false, ago(time.Hour), nil, HosterWorking},
		{false, ago(time.Hour), ago(time.Minute), HosterRefusedState},
		{false, ago(time.Minute), ago(time.Hour), HosterWorking},
		{false, nil, ago(13 * time.Hour), HosterAnnounced},
		{false, ago(25 * time.Hour), nil, HosterAnnounced},
	} {
		if got := hosterState(c.down, c.served, c.refused, now); got != c.want {
			t.Errorf("%d: %s, want %s", i, got, c.want)
		}
	}
	var total time.Duration
	for a := 1; a < 8; a++ {
		if w := hostBusyWait(a); w > hosterRefusedFor {
			t.Errorf("attempt %d waits %s: the host would stop being shown refused meanwhile", a, w)
		} else {
			total += w
		}
	}
	if total < 23*time.Hour || total > 25*time.Hour {
		t.Errorf("waits last %s, not a day", total)
	}
}

// Its owner may ask again at once; the queue's own job is brought forward.
func TestAWaitingDownloadCanBeHastened(t *testing.T) {
	e, _, uerr := hosterEnv(t)
	*uerr = &debrid.Error{Code: debrid.CodeUnavailable, Reason: debrid.ReasonHostBusy, Msg: "x"}
	d, _ := e.fetch("https://trbt.cc/x.html", 1)
	got, err := e.s.Resume(e.ctx, e.adult, d.ID)
	if err != nil || got.State != Queued || got.RetryAt != nil || got.ErrCode != "" {
		t.Fatalf("%+v %v", got, err)
	}
	pl, _ := json.Marshal(fetchPayload{DownloadID: id.Encode(id.Download, d.ID)})
	_, _ = e.s.handleFetch(e.ctx, jobs.Lease{Payload: pl, Attempt: 2, MaxAttempts: 8}, func(float64) {})
	if r := e.store.rows[d.ID]; r.RetryAt == nil {
		t.Fatalf("%+v", r)
	}
}
