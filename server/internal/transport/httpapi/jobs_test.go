package httpapi

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/identity/sqlstore"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/buildinfo"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/migrations"
)

type jobsEnv struct {
	*idEnv
	q       *jobs.Queue
	bus     *events.Bus
	svc     *identity.Service
	closing chan struct{} // closed: the server stops
}

func newJobsEnv(t *testing.T) *jobsEnv {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "j.db")
	m, err := sqlitedb.NewMigrator(path, migrations.FS, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := m.Up(ctx); err != nil {
		t.Fatal(err)
	}
	m.Close()
	db, err := sqlitedb.Open(ctx, path, sqlitedb.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	svc, err := identity.NewService(sqlstore.New(db).WithBox(testBox(t)), identity.Options{
		Hasher: identity.NewHasher(identity.Argon2Params{MemoryKiB: 64, Iterations: 1, Parallelism: 1}, 2)})
	if err != nil {
		t.Fatal(err)
	}
	bus := events.NewBus(256)
	q, err := jobs.NewQueue(db, jobs.QueueOptions{Bus: bus})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(q.Close)
	closing := make(chan struct{})
	h := NewHandler(Options{
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)), Build: buildinfo.Info{Version: "test"},
		Identity: svc, Jobs: q, Events: bus, Closing: closing,
		LocalNetworks: []netip.Prefix{netip.MustParsePrefix("192.168.0.0/16"), netip.MustParsePrefix("127.0.0.0/8")},
	})
	return &jobsEnv{idEnv: &idEnv{t: t, h: h}, q: q, bus: bus, svc: svc, closing: closing}
}

// tokens returns bearer headers for an admin and an adult, and their IDs.
func (e *jobsEnv) tokens() (admin, adult map[string]string, adminID, adultID id.ID) {
	e.t.Helper()
	ctx := context.Background()
	meta := identity.RequestMeta{ClientIP: netip.MustParseAddr("192.168.1.2"), Network: identity.NetworkLocal}
	dev := identity.DeviceInfo{Name: "t", Client: "test"}
	ag, err := e.svc.Setup(ctx, identity.NewAccount{Email: "a@example.test", Password: "correct horse battery", DisplayName: "A"}, dev, "", meta)
	if err != nil {
		e.t.Fatal(err)
	}
	ap, _ := e.svc.Authenticate(ctx, ag.Token, meta)
	inv, _ := e.svc.CreateInvitation(ctx, ap, identity.InvitationRequest{Role: identity.RoleAdult})
	bg, err := e.svc.AcceptInvitation(ctx, inv.Code, identity.NewAccount{Email: "b@example.test", Password: "another long password", DisplayName: "B"}, dev, "", meta)
	if err != nil {
		e.t.Fatal(err)
	}
	return map[string]string{"Authorization": "Bearer " + ag.Token}, map[string]string{"Authorization": "Bearer " + bg.Token},
		ag.Account.ID, bg.Account.ID
}

func TestJobsVisibilityAndRights(t *testing.T) {
	e := newJobsEnv(t)
	admin, adult, _, adultID := e.tokens()
	ctx := context.Background()
	sys, _, _ := e.q.Enqueue(ctx, jobs.EnqueueRequest{Type: "scan", Label: "Scan /mnt/films"})
	own, _, _ := e.q.Enqueue(ctx, jobs.EnqueueRequest{Type: "download", Label: "Mon fichier", Owner: &adultID})
	sysID, ownID := id.Encode(id.Job, sys.ID), id.Encode(id.Job, own.ID)

	var page struct {
		Items []jobs.View `json:"items"`
	}
	w := e.do(req{method: "GET", path: "/api/v1/jobs", header: admin})
	expect(t, w, http.StatusOK, "")
	_ = json.Unmarshal(w.Body.Bytes(), &page)
	if len(page.Items) != 2 {
		t.Fatalf("admin sees %d jobs", len(page.Items))
	}
	w = e.do(req{method: "GET", path: "/api/v1/jobs", header: adult})
	_ = json.Unmarshal(w.Body.Bytes(), &page)
	if len(page.Items) != 1 || page.Items[0].ID != ownID {
		t.Fatalf("adult sees %+v", page.Items)
	}
	if strings.Contains(w.Body.String(), "payload") {
		t.Fatal("job views must not expose payloads")
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/jobs/" + sysID, header: adult}), http.StatusNotFound, "not_found")
	expect(t, e.do(req{method: "POST", path: "/api/v1/jobs/" + sysID + "/cancel", header: adult}), http.StatusNotFound, "not_found")
	expect(t, e.do(req{method: "POST", path: "/api/v1/jobs/" + ownID + "/retry", header: adult}), http.StatusForbidden, "forbidden")
	expect(t, e.do(req{method: "GET", path: "/api/v1/jobs/" + ownID + "/attempts", header: adult}), http.StatusForbidden, "forbidden")

	w = e.do(req{method: "POST", path: "/api/v1/jobs/" + ownID + "/cancel", header: adult})
	expect(t, w, http.StatusAccepted, "")
	if !strings.Contains(w.Body.String(), `"state":"cancelled"`) {
		t.Fatalf("cancel: %s", w.Body)
	}
	expect(t, e.do(req{method: "POST", path: "/api/v1/jobs/" + ownID + "/cancel", header: adult}), http.StatusConflict, "conflict")
	w = e.do(req{method: "POST", path: "/api/v1/jobs/" + ownID + "/retry", header: admin})
	expect(t, w, http.StatusAccepted, "")
	expect(t, e.do(req{method: "GET", path: "/api/v1/jobs?state=nope", header: admin}), http.StatusBadRequest, "bad_request")
	expect(t, e.do(req{method: "GET", path: "/api/v1/jobs?cursor=zzz", header: admin}), http.StatusBadRequest, "bad_request")
}

// readEvents connects to the SSE stream and returns received event names
// with their data, until n events arrive or the timeout.
func readEvents(t *testing.T, url string, hdr map[string]string, n int) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	r, _ := http.NewRequestWithContext(ctx, "GET", url, nil)
	for k, v := range hdr {
		r.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if ct := resp.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("content type %q", ct)
	}
	var out []string
	sc := bufio.NewScanner(resp.Body)
	var name string
	for sc.Scan() && len(out) < n {
		line := sc.Text()
		switch {
		case strings.HasPrefix(line, "event: "):
			name = strings.TrimPrefix(line, "event: ")
		case strings.HasPrefix(line, "data: ") && name != "":
			out = append(out, name+" "+strings.TrimPrefix(line, "data: "))
			name = ""
		}
	}
	return out
}

func TestLibraryAudienceFollowsTheRights(t *testing.T) {
	lib, other := id.New(), id.New()
	aud := events.Audience{Library: &lib}
	for name, c := range map[string]struct {
		p    identity.Principal
		want bool
	}{
		"administrator": {identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}, true},
		"all libraries": {identity.Principal{AccountID: id.New(), Role: identity.RoleAdult, Policy: identity.Policy{AllLibraries: true}}, true},
		"this one":      {identity.Principal{AccountID: id.New(), Role: identity.RoleAdult, Policy: identity.Policy{LibraryIDs: []id.ID{other, lib}}}, true},
		"another one":   {identity.Principal{AccountID: id.New(), Role: identity.RoleChild, Policy: identity.Policy{LibraryIDs: []id.ID{other}}}, false},
		"none":          {identity.Principal{AccountID: id.New(), Role: identity.RoleAdult}, false},
	} {
		if got := allowed(c.p, aud); got != c.want {
			t.Errorf("%s: %v", name, got)
		}
	}
	if allowed(identity.Principal{AccountID: id.New(), Role: identity.RoleAdmin}, events.Audience{}) {
		t.Error("an event with no audience was delivered")
	}
}

func TestEventStreamFiltersByAudience(t *testing.T) {
	e := newJobsEnv(t)
	admin, adult, _, adultID := e.tokens()
	srv := httptest.NewServer(e.h)
	defer srv.Close()
	ctx := context.Background()

	// Publish after the streams are connected.
	go func() {
		for e.bus.Subscribers() < 2 {
			time.Sleep(5 * time.Millisecond)
		}
		_, _, _ = e.q.Enqueue(ctx, jobs.EnqueueRequest{Type: "scan", Label: "secret admin job"})
		_, _, _ = e.q.Enqueue(ctx, jobs.EnqueueRequest{Type: "download", Label: "bob's own", Owner: &adultID})
	}()
	adminCh := make(chan []string, 1)
	go func() { adminCh <- readEvents(t, srv.URL+"/api/v1/events?topics=jobs", admin, 2) }()
	got := readEvents(t, srv.URL+"/api/v1/events?topics=jobs", adult, 1)
	if len(got) != 1 || !strings.Contains(got[0], "bob's own") || strings.Contains(strings.Join(got, ""), "secret admin job") {
		t.Fatalf("adult received %v", got)
	}
	if a := <-adminCh; len(a) != 2 || !strings.HasPrefix(a[0], "jobs.updated ") {
		t.Fatalf("admin received %v", a)
	}

	// A reconnecting client replays what it missed.
	replay := readEvents(t, srv.URL+"/api/v1/events?topics=jobs", map[string]string{"Authorization": admin["Authorization"], "Last-Event-ID": "1"}, 1)
	if len(replay) != 1 || !strings.Contains(replay[0], "bob's own") {
		t.Fatalf("replay after id 1 = %v", replay)
	}
	// A page says how long ago it read: told to read again if one of its topics changed since, and not otherwise.
	for topic, want := range map[string]bool{"jobs": true, "quality": false} {
		ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
		r, _ := http.NewRequestWithContext(ctx, "GET", srv.URL+"/api/v1/events?missed_ms=600000&topics="+topic, nil)
		r.Header.Set("Authorization", admin["Authorization"])
		res, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		_ = res.Body.Close()
		cancel()
		if got := strings.Contains(string(body), "event: resync"); got != want {
			t.Fatalf("topics=%s: resync %v, want %v", topic, got, want)
		}
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/events"}), http.StatusUnauthorized, "unauthenticated")
}
