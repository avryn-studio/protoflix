package httpapi

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/apierror"
	"protoflix/server/internal/platform/id"
)

// jobsAPI exposes the queue to administrators, and to an account for the
// jobs it started (downloads, uploads).
type jobsAPI struct {
	*authAPI
	q *jobs.Queue
}

func (a *jobsAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/jobs", a.authed(a.handleList))
	mux.HandleFunc("GET /api/v1/jobs/{jobId}", a.authed(a.handleGet))
	mux.HandleFunc("GET /api/v1/jobs/{jobId}/attempts", a.authed(a.handleAttempts))
	mux.HandleFunc("POST /api/v1/jobs/{jobId}/retry", a.authed(a.handleRetry))
	mux.HandleFunc("POST /api/v1/jobs/{jobId}/cancel", a.authed(a.handleCancel))
	mux.HandleFunc("DELETE /api/v1/jobs/{jobId}", a.authed(a.handleDismiss))
	mux.HandleFunc("DELETE /api/v1/jobs", a.authed(a.handleDismissFailed))
	mux.HandleFunc("GET /api/v1/admin/jobs/settings", a.authed(adminOnly(a.handleJobSettings)))
	mux.HandleFunc("PUT /api/v1/admin/jobs/settings", a.authed(adminOnly(a.handleSetJobSettings)))
}

// jobSettings is how long failures are kept (V2, administration).
type jobSettings struct {
	KeepFailedDays int `json:"keep_failed_days"`
}

func (a *jobsAPI) handleJobSettings(w http.ResponseWriter, r *http.Request, _ identity.Principal) {
	days, err := a.q.KeepFailedDays(r.Context())
	if err != nil {
		a.writeJobError(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]int{"keep_failed_days": days, "default_keep_failed_days": jobs.DefaultKeepFailedDays})
}

func (a *jobsAPI) handleSetJobSettings(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	var body jobSettings
	if !decodeJSON(w, r, &body) {
		return
	}
	n, err := a.q.SetKeepFailedDays(r.Context(), body.KeepFailedDays, p.AccountID)
	if errors.Is(err, jobs.ErrBadKeepFailed) {
		pb := apierror.New(http.StatusUnprocessableEntity, "validation_failed", "keep_failed_days: between 1 and 365")
		pb.Errors = map[string]string{"keep_failed_days": "between 1 and 365"}
		pb.ErrorCodes = map[string]string{"keep_failed_days": "keep_failed_days_out_of_range"}
		writeProblem(w, r, pb)
		return
	}
	if err != nil {
		a.writeJobError(w, r, err)
		return
	}
	if a.log != nil {
		a.log.InfoContext(r.Context(), "failed jobs: retention changed", slog.String("by", id.Encode(id.Account, p.AccountID)),
			slog.Int("days", body.KeepFailedDays), slog.Int("removed", n))
	}
	writeJSON(w, http.StatusOK, map[string]int{"keep_failed_days": body.KeepFailedDays, "default_keep_failed_days": jobs.DefaultKeepFailedDays, "removed": n})
}

func (a *jobsAPI) writeJobError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, jobs.ErrNotFound):
		writeProblem(w, r, notFoundProblem())
	case errors.Is(err, jobs.ErrConflict):
		writeProblem(w, r, apierror.New(http.StatusConflict, "conflict", "The job's current state does not allow this action"))
	case errors.Is(err, jobs.ErrBadCursor):
		writeProblem(w, r, badRequest("malformed cursor"))
	default:
		a.writeError(w, r, err)
	}
}

// visible reports whether p may see job j: an account the jobs it owns, admins every job but those on
// another account's private space (ADR 0018, audit V1 2.2). Others get a 404 (no existence oracle).
func (a *jobsAPI) visible(ctx context.Context, p identity.Principal, j jobs.Job) (bool, error) {
	if j.Owner != nil && *j.Owner == p.AccountID {
		return true, nil
	}
	if !p.IsAdmin() {
		return false, nil
	}
	owner, err := a.q.PrivateOwner(ctx, j)
	if err != nil {
		return false, err
	}
	return owner == nil || *owner == p.AccountID, nil
}

func (a *jobsAPI) load(w http.ResponseWriter, r *http.Request, p identity.Principal) (jobs.Job, bool) {
	jobID, ok := pathID(w, r, "jobId", id.Job)
	if !ok {
		return jobs.Job{}, false
	}
	j, err := a.q.Get(r.Context(), jobID)
	if err == nil {
		var ok bool
		if ok, err = a.visible(r.Context(), p, j); err == nil && !ok {
			err = jobs.ErrNotFound
		}
	}
	if err != nil {
		a.writeJobError(w, r, err)
		return jobs.Job{}, false
	}
	return j, true
}

func (a *jobsAPI) handleList(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	q := r.URL.Query()
	f := jobs.ListFilter{State: jobs.State(q.Get("state")), Type: q.Get("type"), Cursor: q.Get("cursor")}
	if f.State != "" && !validJobState(f.State) {
		writeProblem(w, r, badRequest("state: unknown value"))
		return
	}
	if l := q.Get("limit"); l != "" {
		n, err := strconv.Atoi(l)
		if err != nil || n < 1 || n > 200 {
			writeProblem(w, r, badRequest("limit: expected 1..200"))
			return
		}
		f.Limit = n
	}
	if !p.IsAdmin() {
		f.Owner = &p.AccountID // an account lists only its own jobs, enforced here
	}
	list, next, err := a.q.List(r.Context(), f)
	if err != nil {
		a.writeJobError(w, r, err)
		return
	}
	items := make([]jobs.View, 0, len(list))
	for _, j := range list {
		ok, err := a.visible(r.Context(), p, j)
		if err != nil {
			a.writeJobError(w, r, err)
			return
		}
		if ok {
			items = append(items, a.q.View(j))
		}
	}
	var cursor *string
	if next != "" {
		cursor = &next
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items, "next_cursor": cursor})
}

func validJobState(s jobs.State) bool {
	switch s {
	case jobs.StateQueued, jobs.StateRunning, jobs.StateSucceeded, jobs.StateRetryWait,
		jobs.StateFailed, jobs.StateCancelled, jobs.StateDeadLetter:
		return true
	}
	return false
}

func (a *jobsAPI) handleGet(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if j, ok := a.load(w, r, p); ok {
		writeJSON(w, http.StatusOK, a.q.View(j))
	}
}

type attemptJSON struct {
	Attempt    int            `json:"attempt"`
	Worker     string         `json:"worker"`
	StartedAt  time.Time      `json:"started_at"`
	FinishedAt *time.Time     `json:"finished_at"`
	Outcome    string         `json:"outcome"`
	Error      *jobs.JobError `json:"error"`
}

func (a *jobsAPI) handleAttempts(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !p.IsAdmin() { // worker names and raw errors are operator data
		writeProblem(w, r, apierror.New(http.StatusForbidden, apierror.CodeForbidden, "not allowed"))
		return
	}
	j, ok := a.load(w, r, p)
	if !ok {
		return
	}
	at, err := a.q.Attempts(r.Context(), j.ID)
	if err != nil {
		a.writeJobError(w, r, err)
		return
	}
	out := make([]attemptJSON, len(at))
	for i, x := range at {
		out[i] = attemptJSON{Attempt: x.Attempt, Worker: x.Worker, StartedAt: x.StartedAt, FinishedAt: x.FinishedAt, Outcome: x.Outcome, Error: x.Error}
	}
	writeJSON(w, http.StatusOK, out)
}

func (a *jobsAPI) handleRetry(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !p.IsAdmin() {
		writeProblem(w, r, apierror.New(http.StatusForbidden, apierror.CodeForbidden, "not allowed"))
		return
	}
	j, ok := a.load(w, r, p)
	if !ok {
		return
	}
	j, err := a.q.Retry(r.Context(), j.ID)
	if err != nil {
		a.writeJobError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, jobs.ToView(j))
}

// handleDismiss removes a failure the admin will not retry (V1 review, 5.4).
func (a *jobsAPI) handleDismiss(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !p.IsAdmin() {
		writeProblem(w, r, apierror.New(http.StatusForbidden, apierror.CodeForbidden, "not allowed"))
		return
	}
	j, ok := a.load(w, r, p)
	if !ok {
		return
	}
	if err := a.q.Dismiss(r.Context(), j.ID); err != nil {
		a.writeJobError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// confirmDismissFailed is what X-Confirm-Delete repeats to remove every failure.
const confirmDismissFailed = "failed"

// handleDismissFailed removes every failure, of one type if asked: the old
// ones nobody will retry, all at once.
func (a *jobsAPI) handleDismissFailed(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	if !p.IsAdmin() {
		writeProblem(w, r, apierror.New(http.StatusForbidden, apierror.CodeForbidden, "not allowed"))
		return
	}
	q := r.URL.Query()
	if q.Get("state") != "failed" {
		writeProblem(w, r, badRequest(`state: only "failed" jobs can be removed`))
		return
	}
	if r.Header.Get(headerConfirmDelete) != confirmDismissFailed {
		writeProblem(w, r, badRequest(`X-Confirm-Delete: expected "failed"`))
		return
	}
	typ := q.Get("type")
	if len(typ) > 64 {
		writeProblem(w, r, badRequest("type: too long"))
		return
	}
	n, err := a.q.DismissFailed(r.Context(), typ)
	if err != nil {
		a.writeJobError(w, r, err)
		return
	}
	if a.log != nil {
		a.log.InfoContext(r.Context(), "failed jobs removed", slog.String("by", id.Encode(id.Account, p.AccountID)), slog.String("type", typ), slog.Int("jobs", n))
	}
	writeJSON(w, http.StatusOK, map[string]int{"deleted": n})
}

func (a *jobsAPI) handleCancel(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	j, ok := a.load(w, r, p) // owner or admin
	if !ok {
		return
	}
	j, err := a.q.Cancel(r.Context(), j.ID)
	if err != nil {
		a.writeJobError(w, r, err)
		return
	}
	writeJSON(w, http.StatusAccepted, jobs.ToView(j))
}

// ---------- server-sent events ----------

// sseMaxDuration bounds a stream's life: the client reconnects (with
// Last-Event-ID, losing nothing) and is re-authenticated, so a revoked
// session cannot keep a stream open indefinitely.
const (
	sseMaxDuration = 15 * time.Minute
)

// ssePing is how often a stream shows it is alive and checks its rights.
var ssePing = 25 * time.Second

type eventsAPI struct {
	*authAPI
	bus     *events.Bus
	closing <-chan struct{}
	streams streamCount
}

// Streams open at once: a few per account (tabs, the TV, the phone), and a ceiling for the server.
// Each holds a goroutine and receives a copy of every event; without a bound, one account could open
// thousands (audit V1, 2.8).
const (
	maxStreamsPerAccount = 16
	maxStreams           = 1024
)

type streamCount struct {
	mu        sync.Mutex
	total     int
	byAccount map[id.ID]int
}

// take reserves a stream for the account; release gives it back.
func (c *streamCount) take(account id.ID) (release func(), ok bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.byAccount == nil {
		c.byAccount = map[id.ID]int{}
	}
	if c.total >= maxStreams || c.byAccount[account] >= maxStreamsPerAccount {
		return nil, false
	}
	c.total++
	c.byAccount[account]++
	return func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		c.total--
		if c.byAccount[account]--; c.byAccount[account] <= 0 {
			delete(c.byAccount, account)
		}
	}, true
}

func (a *eventsAPI) register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/events", a.authed(a.handleEvents))
}

func allowed(p identity.Principal, aud events.Audience) bool {
	return aud.Everyone || (aud.Admins && p.IsAdmin()) || (aud.Account != nil && *aud.Account == p.AccountID) ||
		(aud.Library != nil && library.Visible(p, *aud.Library)) || (aud.Device != nil && *aud.Device == p.DeviceID)
}

func (a *eventsAPI) handleEvents(w http.ResponseWriter, r *http.Request, p identity.Principal) {
	topics := map[string]bool{}
	for _, t := range strings.Split(r.URL.Query().Get("topics"), ",") {
		if t = strings.TrimSpace(t); t != "" {
			topics[t] = true
		}
	}
	var after uint64
	last := r.Header.Get("Last-Event-ID")
	if last == "" {
		last = r.URL.Query().Get("last_event_id") // first connection of an EventSource
	}
	if last != "" {
		v, err := strconv.ParseUint(last, 10, 64)
		if err != nil {
			writeProblem(w, r, badRequest("Last-Event-ID: expected an integer"))
			return
		}
		after = v
	}
	// A page reads its data, then opens its stream: it says how long ago it read, to be told to read again
	// if something changed in between.
	var missed time.Duration
	if q := r.URL.Query().Get("missed_ms"); q != "" && after == 0 {
		v, err := strconv.ParseUint(q, 10, 32)
		if err != nil {
			writeProblem(w, r, badRequest("missed_ms: expected an integer"))
			return
		}
		missed = min(time.Duration(v)*time.Millisecond, 10*time.Minute)
	}

	release, ok := a.streams.take(p.AccountID)
	if !ok {
		w.Header().Set("Retry-After", "30")
		writeProblem(w, r, apierror.New(http.StatusTooManyRequests, "rate_limited", "Too many event streams open"))
		return
	}
	defer release()

	token, isBearer := bearerToken(r)
	if !isBearer {
		token = a.readCookie(r, cookieSession)
	}
	rc := http.NewResponseController(w)
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Accel-Buffering", "no") // nginx: do not buffer the stream
	w.WriteHeader(http.StatusOK)

	sub, replay, resync := a.bus.Subscribe(after)
	defer sub.Close()
	if missed > 0 && a.bus.Missed(missed, func(ev events.Event) bool {
		return (len(topics) == 0 || topics[ev.Topic]) && allowed(p, ev.Audience)
	}) {
		resync = true
	}

	send := func(ev events.Event) bool {
		if len(topics) > 0 && !topics[ev.Topic] {
			return true
		}
		if !allowed(p, ev.Audience) {
			return true
		}
		data, err := marshalJSON(ev.Data)
		if err != nil {
			return true
		}
		if _, err := fmt.Fprintf(w, "id: %d\nevent: %s.%s\ndata: %s\n\n", ev.Seq, ev.Topic, ev.Type, data); err != nil {
			return false
		}
		return rc.Flush() == nil
	}

	_, _ = fmt.Fprint(w, "retry: 3000\n\n")
	if resync {
		// Some events are gone: the client must reload its views.
		_, _ = fmt.Fprint(w, "event: resync\ndata: {}\n\n")
	}
	for _, ev := range replay {
		if !send(ev) {
			return
		}
	}
	// Where the stream stands, without an event: a client cut before its first
	// one would otherwise come back without a Last-Event-ID and miss what was
	// sent meanwhile (a command for a TV, ADR 0044).
	_, _ = fmt.Fprintf(w, "id: %d\n\n", sub.Seq)
	if rc.Flush() != nil {
		return
	}

	ping := time.NewTicker(ssePing)
	defer ping.Stop()
	deadline := time.NewTimer(sseMaxDuration)
	defer deadline.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-deadline.C:
			return
		case <-a.closing:
			return // the server stops: it must not wait for a page left open
		case <-ping.C:
			// Rights can change during a long stream: read them again, and
			// stop if the session or the account is gone.
			current, err := a.svc.Authenticate(r.Context(), token, a.meta(r))
			if err != nil {
				return
			}
			p = current
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil || rc.Flush() != nil {
				return
			}
		case ev, ok := <-sub.C():
			if !ok {
				return // too slow: dropped; the client reconnects and catches up
			}
			if !send(ev) {
				return
			}
		}
	}
}
