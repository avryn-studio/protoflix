package httpapi

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
)

// An admin removes a failure, or all of them (V1 review, 5.4).
func TestDismissFailedJobRoutes(t *testing.T) {
	e := newJobsEnv(t)
	admin, adult, _, adultID := e.tokens()
	ctx := context.Background()
	w := jobs.WorkerInfo{ID: "w", Kind: "local"}
	fail := func(typ string, owner *id.ID) string {
		t.Helper()
		j, _, err := e.q.Enqueue(ctx, jobs.EnqueueRequest{Type: typ, Owner: owner})
		if err != nil {
			t.Fatal(err)
		}
		ls, err := e.q.Claim(ctx, w, []string{typ}, 1)
		if err != nil || len(ls) != 1 {
			t.Fatalf("claim: %v %v", ls, err)
		}
		if err := e.q.Fail(ctx, w, ls[0].JobID, jobs.JobError{Code: "refused", Message: "no"}); err != nil {
			t.Fatal(err)
		}
		return id.Encode(id.Job, j.ID)
	}
	own := fail("downloads.fetch", &adultID)
	expect(t, e.do(req{method: "DELETE", path: "/api/v1/jobs/" + own, header: adult}), http.StatusForbidden, "forbidden")
	expect(t, e.do(req{method: "DELETE", path: "/api/v1/jobs/" + own, header: admin}), http.StatusNoContent, "")
	expect(t, e.do(req{method: "GET", path: "/api/v1/jobs/" + own, header: admin}), http.StatusNotFound, "not_found")
	expect(t, e.do(req{method: "DELETE", path: "/api/v1/jobs/" + own, header: admin}), http.StatusNotFound, "not_found")
	queued, _, _ := e.q.Enqueue(ctx, jobs.EnqueueRequest{Type: "waiting"})
	expect(t, e.do(req{method: "DELETE", path: "/api/v1/jobs/" + id.Encode(id.Job, queued.ID), header: admin}), http.StatusConflict, "conflict")

	fail("downloads.fetch", nil)
	fail("downloads.fetch", nil)
	fail("scan", nil)
	confirm := func(h map[string]string) map[string]string {
		out := map[string]string{headerConfirmDelete: "failed"}
		for k, v := range h {
			out[k] = v
		}
		return out
	}
	expect(t, e.do(req{method: "DELETE", path: "/api/v1/jobs?state=failed", header: confirm(adult)}), http.StatusForbidden, "forbidden")
	expect(t, e.do(req{method: "DELETE", path: "/api/v1/jobs?state=failed", header: admin}), http.StatusBadRequest, "bad_request")
	expect(t, e.do(req{method: "DELETE", path: "/api/v1/jobs?state=queued", header: confirm(admin)}), http.StatusBadRequest, "bad_request")
	r := e.do(req{method: "DELETE", path: "/api/v1/jobs?state=failed&type=downloads.fetch", header: confirm(admin)})
	expect(t, r, http.StatusOK, "")
	if !strings.Contains(r.Body.String(), `"deleted":2`) {
		t.Fatalf("by type: %s", r.Body)
	}
	r = e.do(req{method: "DELETE", path: "/api/v1/jobs?state=failed", header: confirm(admin)})
	if !strings.Contains(r.Body.String(), `"deleted":1`) {
		t.Fatalf("all: %s", r.Body)
	}
	expect(t, e.do(req{method: "GET", path: "/api/v1/jobs/" + id.Encode(id.Job, queued.ID), header: admin}), http.StatusOK, "")
}

// A page left open holds an event stream for minutes: the server that stops ends it at once, or the
// stop waits for its whole delay and cuts what was still going on (audit 2026-12).
func TestAStoppingServerEndsTheEventStreams(t *testing.T) {
	e := newJobsEnv(t)
	admin, _, _, _ := e.tokens()
	srv := httptest.NewServer(e.h)
	defer srv.Close()
	r, _ := http.NewRequestWithContext(t.Context(), "GET", srv.URL+"/api/v1/events", nil)
	r.Header.Set("Authorization", admin["Authorization"])
	resp, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	ended := make(chan struct{})
	go func() { _, _ = io.Copy(io.Discard, resp.Body); close(ended) }()
	close(e.closing)
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the stream is still open")
	}
}
