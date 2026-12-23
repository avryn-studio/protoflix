package jobs

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"strings"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"protoflix/server/internal/events"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/sqlitedb"
	"protoflix/server/internal/sqlitedb/dbgen"
)

// QueueOptions configures a Queue. Zero values select defaults.
type QueueOptions struct {
	Now           func() time.Time
	Bus           *events.Bus // optional: job changes are published as "jobs" events
	Logger        *slog.Logger
	MeterProvider metric.MeterProvider
	// LeaseDuration is how long a claimed job stays owned without a
	// heartbeat. Default 60s; workers heartbeat at a third of it.
	LeaseDuration time.Duration
	// BackoffBase and BackoffMax shape retries: base·2^(attempt-1), with
	// jitter, capped. Defaults 10s and 1h.
	BackoffBase, BackoffMax time.Duration
}

// Queue is the coordinator's durable queue. It implements Source for
// workers running in the same process.
type Queue struct {
	db   *sqlitedb.DB
	q    *dbgen.Queries
	now  func() time.Time
	bus  *events.Bus
	log  *slog.Logger
	opts QueueOptions

	wake chan struct{}

	mu        sync.Mutex
	recurring map[string]recurringJob
	// privateOf names the account whose private space a job works on (ADR 0018); nil: none.
	privateOf func(ctx context.Context, j Job) (*id.ID, error)
	// heldNow says which types wait for what is being watched (ADR 0068); nil: none.
	heldNow func(jobType string) bool

	finished metric.Int64Counter
	statsReg metric.Registration
}

type recurringJob struct {
	every time.Duration
	label string
}

var _ Source = (*Queue)(nil)

// NewQueue returns the queue on db.
func NewQueue(db *sqlitedb.DB, o QueueOptions) (*Queue, error) {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.MeterProvider == nil {
		o.MeterProvider = otel.GetMeterProvider()
	}
	if o.LeaseDuration <= 0 {
		o.LeaseDuration = time.Minute
	}
	if o.BackoffBase <= 0 {
		o.BackoffBase = 10 * time.Second
	}
	if o.BackoffMax <= 0 {
		o.BackoffMax = time.Hour
	}
	q := &Queue{db: db, q: dbgen.New(), now: o.Now, bus: o.Bus, log: o.Logger, opts: o,
		wake: make(chan struct{}, 1), recurring: map[string]recurringJob{}}
	if err := q.initMetrics(o.MeterProvider); err != nil {
		return nil, err
	}
	return q, nil
}

// LeaseDuration returns the lease length (workers derive their heartbeat).
func (q *Queue) LeaseDuration() time.Duration { return q.opts.LeaseDuration }

// Wake is signalled when jobs become ready, so local workers claim at once
// instead of waiting for their next poll. A signal may be coalesced.
func (q *Queue) Wake() <-chan struct{} { return q.wake }

func (q *Queue) signal() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func (q *Queue) clock() time.Time { return q.now().UTC().Truncate(time.Millisecond) }

func ms(t time.Time) int64          { return t.UnixMilli() }
func nms(t time.Time) sql.NullInt64 { return sql.NullInt64{Int64: t.UnixMilli(), Valid: true} }
func nstr(s string) sql.NullString  { return sql.NullString{String: s, Valid: s != ""} }
func nf(p *float64) sql.NullFloat64 {
	if p == nil {
		return sql.NullFloat64{}
	}
	return sql.NullFloat64{Float64: *p, Valid: true}
}

func errJSON(e *JobError) sql.NullString {
	if e == nil {
		return sql.NullString{}
	}
	b, _ := json.Marshal(e)
	return sql.NullString{String: string(b), Valid: true}
}

// ---------- producers ----------

// Enqueue adds a job. With an idempotency key, a live job of the same type
// and key is returned instead (created is false).
func (q *Queue) Enqueue(ctx context.Context, req EnqueueRequest) (job Job, created bool, err error) {
	if err := req.validate(); err != nil {
		return Job{}, false, err
	}
	payload, err := json.Marshal(req.Payload)
	if err != nil {
		return Job{}, false, fmt.Errorf("jobs: payload: %w", err)
	}
	if req.Payload == nil {
		payload = []byte("{}")
	}
	now := q.clock()
	runAt := now
	if !req.RunAt.IsZero() && req.RunAt.After(now) {
		runAt = req.RunAt.UTC().Truncate(time.Millisecond)
	}
	var owner []byte
	if req.Owner != nil {
		owner = req.Owner.Bytes()
	}
	var subject sql.NullString
	if req.Subject != nil {
		b, err := json.Marshal(req.Subject)
		if err != nil {
			return Job{}, false, err
		}
		subject = sql.NullString{String: string(b), Valid: true}
	}
	hastened := false
	err = q.db.WithTx(ctx, func(tx *sql.Tx) error {
		if req.IdempotencyKey != "" {
			existing, err := q.q.GetLiveJobByKey(ctx, tx, dbgen.GetLiveJobByKeyParams{Type: req.Type, IdempotencyKey: nstr(req.IdempotencyKey)})
			if err == nil {
				if job, err = toJob(existing); err != nil || !req.Hasten || job.State != StateRetryWait || !job.RunAt.After(now) {
					return err
				}
				if _, err := tx.ExecContext(ctx, `UPDATE jobs SET run_at = ?, max_attempts = max_attempts + 1, updated_at = ? WHERE id = ? AND state = 'retry_wait'`,
					ms(now), ms(now), job.ID.Bytes()); err != nil {
					return err
				}
				job.RunAt, hastened = now, true
				job.MaxAttempts++ // asked for by someone: not one of its own tries
				return nil
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return err
			}
		}
		jobID := id.New()
		params, err := labelParams(req.LabelParams)
		if err != nil {
			return err
		}
		if err := q.q.InsertJob(ctx, tx, dbgen.InsertJobParams{
			ID: jobID.Bytes(), Type: req.Type, Label: req.Label, LabelKey: req.LabelKey, LabelParams: params, Payload: string(payload),
			PayloadVersion: int64(req.PayloadVersion), Priority: int64(req.Priority), RunAt: ms(runAt),
			MaxAttempts: int64(req.MaxAttempts), IdempotencyKey: nstr(req.IdempotencyKey), OwnerAccountID: owner,
			Subject: subject, CreatedAt: ms(now), UpdatedAt: ms(now),
		}); err != nil {
			return err
		}
		created = true
		row, err := q.q.GetJob(ctx, tx, jobID.Bytes())
		if err != nil {
			return err
		}
		job, err = toJob(row)
		return err
	})
	if err != nil {
		return Job{}, false, err
	}
	if created {
		q.publish(job)
		if !runAt.After(now) {
			q.signal()
		}
	} else if hastened {
		q.publish(job)
		q.signal()
	}
	return job, created, nil
}

// EnsureRecurring keeps one live job of type typ: it is enqueued now if
// none is live, and re-enqueued every interval after each terminal end
// (success or not), so periodic maintenance never stops silently.
func (q *Queue) EnsureRecurring(ctx context.Context, typ, label string, every time.Duration) error {
	q.mu.Lock()
	q.recurring[typ] = recurringJob{every: every, label: label}
	q.mu.Unlock()
	_, _, err := q.Enqueue(ctx, EnqueueRequest{Type: typ, Label: label, IdempotencyKey: recurringKey, MaxAttempts: 3, Priority: 10})
	return err
}

func labelParams(m map[string]string) (string, error) {
	if len(m) == 0 {
		return "{}", nil
	}
	b, err := json.Marshal(m)
	return string(b), err
}

// recurringKey marks the occurrences of a recurring job. Only they
// schedule the next one: a one-off job of the same type (run now) leaves
// the recurring schedule alone.
const recurringKey = "recurring"

func (q *Queue) scheduleNext(ctx context.Context, tx *sql.Tx, typ string, now time.Time) error {
	q.mu.Lock()
	r, ok := q.recurring[typ]
	q.mu.Unlock()
	if !ok {
		return nil
	}
	return q.q.InsertJob(ctx, tx, dbgen.InsertJobParams{
		ID: id.New().Bytes(), Type: typ, Label: r.label, LabelKey: typ, LabelParams: "{}", Payload: "{}", PayloadVersion: 1, Priority: 10,
		RunAt: ms(now.Add(r.every)), MaxAttempts: 3, IdempotencyKey: nstr(recurringKey),
		CreatedAt: ms(now), UpdatedAt: ms(now),
	})
}

// ---------- Source ----------

// Claim leases up to max ready jobs of the given types, best priority
// first. It runs in one write transaction: two workers never get the same
// job (there is one writer).
func (q *Queue) Claim(ctx context.Context, w WorkerInfo, types []string, max int) ([]Lease, error) {
	if len(types) == 0 || max <= 0 {
		return nil, nil
	}
	now := q.clock()
	expires := now.Add(q.opts.LeaseDuration)
	var leases []Lease
	var claimed []Job
	err := q.db.WithTx(ctx, func(tx *sql.Tx) error {
		ids, err := q.q.SelectReadyJobs(ctx, tx, dbgen.SelectReadyJobsParams{Now: ms(now), Types: types, Max: int64(max)})
		if err != nil {
			return err
		}
		for _, raw := range ids {
			n, err := q.q.LeaseJob(ctx, tx, dbgen.LeaseJobParams{Worker: nstr(w.ID), LeaseExpiresAt: nms(expires), Now: nms(now), ID: raw})
			if err != nil {
				return err
			}
			if n != 1 {
				continue
			}
			row, err := q.q.GetJob(ctx, tx, raw)
			if err != nil {
				return err
			}
			if err := q.q.InsertAttempt(ctx, tx, dbgen.InsertAttemptParams{JobID: raw, Attempt: row.Attempts, Worker: w.ID, StartedAt: ms(now)}); err != nil {
				return err
			}
			job, err := toJob(row)
			if err != nil {
				return err
			}
			claimed = append(claimed, job)
			leases = append(leases, Lease{JobID: job.ID, Type: job.Type, Payload: job.Payload, PayloadVersion: job.PayloadVersion,
				Attempt: job.Attempts, MaxAttempts: job.MaxAttempts, ExpiresAt: expires})
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	for _, j := range claimed {
		q.publish(j)
	}
	return leases, nil
}

// Heartbeat extends a lease and records progress.
func (q *Queue) Heartbeat(ctx context.Context, w WorkerInfo, jobID id.ID, progress *float64) (bool, error) {
	if progress != nil {
		p := min(max(*progress, 0), 1)
		progress = &p
	}
	now := q.clock()
	var cancel int64
	err := q.db.WithTx(ctx, func(tx *sql.Tx) error {
		var err error
		cancel, err = q.q.HeartbeatJob(ctx, tx, dbgen.HeartbeatJobParams{LeaseExpiresAt: nms(now.Add(q.opts.LeaseDuration)),
			Now: nms(now), Progress: nf(progress), ID: jobID.Bytes(), Worker: nstr(w.ID)})
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrLeaseLost
	}
	if err != nil {
		return false, err
	}
	if progress != nil {
		if job, err := q.Get(ctx, jobID); err == nil {
			q.publish(job)
		}
	}
	return cancel == 1, nil
}

// Complete ends a job successfully.
func (q *Queue) Complete(ctx context.Context, w WorkerInfo, jobID id.ID, result json.RawMessage) error {
	var res sql.NullString
	if len(result) > 0 {
		if !json.Valid(result) {
			return fmt.Errorf("jobs: result is not valid JSON")
		}
		res = sql.NullString{String: string(result), Valid: true}
	}
	one := 1.0
	return q.finish(ctx, w, jobID, func(tx *sql.Tx, job Job, now time.Time) (State, string, error) {
		n, err := q.q.FinishJob(ctx, tx, dbgen.FinishJobParams{State: string(StateSucceeded), Result: res, Progress: nf(&one),
			Now: nms(now), ID: jobID.Bytes(), Worker: nstr(w.ID)})
		if err == nil && n != 1 {
			err = ErrLeaseLost
		}
		return StateSucceeded, "succeeded", err
	}, nil)
}

// Fail records a failed attempt: a permanent error ends the job (failed);
// a retryable one schedules a retry with backoff, or ends it in
// dead_letter when attempts are exhausted.
func (q *Queue) Fail(ctx context.Context, w WorkerInfo, jobID id.ID, jerr JobError) error {
	return q.finish(ctx, w, jobID, func(tx *sql.Tx, job Job, now time.Time) (State, string, error) {
		state, outcome := StateRetryWait, "retry"
		switch {
		case job.CancelRequested && jerr.Code == "cancelled":
			state, outcome = StateCancelled, "cancelled"
		case !jerr.Retryable:
			state, outcome = StateFailed, "failed"
		case job.Attempts >= job.MaxAttempts:
			state, outcome = StateDeadLetter, "failed"
		}
		var n int64
		var err error
		if state == StateRetryWait {
			wait := jerr.After
			if wait <= 0 {
				wait = q.backoff(job.Attempts)
			}
			n, err = q.q.RetryJobLater(ctx, tx, dbgen.RetryJobLaterParams{RunAt: ms(now.Add(wait)),
				LastError: errJSON(&jerr), Now: ms(now), ID: jobID.Bytes(), Worker: nstr(w.ID)})
		} else {
			n, err = q.q.FinishJob(ctx, tx, dbgen.FinishJobParams{State: string(state), LastError: errJSON(&jerr),
				Progress: nf(job.Progress), Now: nms(now), ID: jobID.Bytes(), Worker: nstr(w.ID)})
		}
		if err == nil && n != 1 {
			err = ErrLeaseLost
		}
		return state, outcome, err
	}, &jerr)
}

// finish is the common path of Complete and Fail.
func (q *Queue) finish(ctx context.Context, w WorkerInfo, jobID id.ID,
	apply func(tx *sql.Tx, job Job, now time.Time) (State, string, error), jerr *JobError) error {
	now := q.clock()
	var final Job
	var state State
	err := q.db.WithTx(ctx, func(tx *sql.Tx) error {
		row, err := q.q.GetJob(ctx, tx, jobID.Bytes())
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		job, err := toJob(row)
		if err != nil {
			return err
		}
		if job.State != StateRunning || job.LeaseOwner != w.ID {
			return ErrLeaseLost
		}
		var outcome string
		state, outcome, err = apply(tx, job, now)
		if err != nil {
			return err
		}
		if err := q.q.FinishAttempt(ctx, tx, dbgen.FinishAttemptParams{FinishedAt: nms(now), Outcome: nstr(outcome),
			Error: errJSON(jerr), JobID: jobID.Bytes(), Attempt: int64(job.Attempts)}); err != nil {
			return err
		}
		if state.Terminal() && job.IdempotencyKey == recurringKey {
			if err := q.scheduleNext(ctx, tx, job.Type, now); err != nil {
				return err
			}
		}
		row, err = q.q.GetJob(ctx, tx, jobID.Bytes())
		if err != nil {
			return err
		}
		final, err = toJob(row)
		return err
	})
	if err != nil {
		return err
	}
	q.recordFinish(ctx, final.Type, state)
	q.publish(final)
	return nil
}

// Release gives a running job back to the queue without counting the
// attempt (graceful shutdown of a worker).
func (q *Queue) Release(ctx context.Context, w WorkerInfo, jobID id.ID) error {
	now := q.clock()
	var job Job
	err := q.db.WithTx(ctx, func(tx *sql.Tx) error {
		row, err := q.q.GetJob(ctx, tx, jobID.Bytes())
		if err != nil {
			return err
		}
		n, err := q.q.ReleaseJob(ctx, tx, dbgen.ReleaseJobParams{Now: ms(now), ID: jobID.Bytes(), Worker: nstr(w.ID)})
		if err != nil {
			return err
		}
		if n != 1 {
			return ErrLeaseLost
		}
		if err := q.q.DeleteAttempt(ctx, tx, dbgen.DeleteAttemptParams{JobID: jobID.Bytes(), Attempt: row.Attempts}); err != nil {
			return err
		}
		row, err = q.q.GetJob(ctx, tx, jobID.Bytes())
		if err != nil {
			return err
		}
		job, err = toJob(row)
		return err
	})
	if err != nil {
		return err
	}
	q.publish(job)
	q.signal()
	return nil
}

// ---------- coordinator maintenance ----------

// TakeBackLocal ends the leases of the local worker of an earlier process: at
// startup, before this one claims anything, nobody can still be working on
// them. The attempt counts, as any lost lease: a job that kills the server
// ends in dead_letter.
func (q *Queue) TakeBackLocal(ctx context.Context) error {
	if _, err := q.db.Writer().ExecContext(ctx, `UPDATE jobs SET lease_expires_at = 0
		WHERE state = 'running' AND lease_owner LIKE 'local-%'`); err != nil {
		return err
	}
	_, err := q.Reap(ctx)
	return err
}

// Reap takes back jobs whose lease expired (worker crashed, hung or lost):
// they are retried later, or end in dead_letter when attempts are used up.
// It returns how many jobs it took back.
func (q *Queue) Reap(ctx context.Context) (int, error) {
	now := q.clock()
	var reaped []Job
	err := q.db.WithTx(ctx, func(tx *sql.Tx) error {
		rows, err := q.q.ExpiredLeases(ctx, tx, nms(now))
		if err != nil {
			return err
		}
		lost := &JobError{Code: "lease_expired", Message: "the worker stopped reporting (crash, hang or lost connection)", Retryable: true}
		for _, r := range rows {
			job, err := toJob(r)
			if err != nil {
				return err
			}
			state, runAt := StateRetryWait, now.Add(q.backoff(job.Attempts))
			var finished sql.NullInt64
			if job.Attempts >= job.MaxAttempts {
				state, finished = StateDeadLetter, nms(now)
			}
			n, err := q.q.ExpireLease(ctx, tx, dbgen.ExpireLeaseParams{State: string(state), RunAt: ms(runAt),
				LastError: errJSON(lost), FinishedAt: finished, Now: ms(now), ID: r.ID})
			if err != nil {
				return err
			}
			if n != 1 {
				continue
			}
			if err := q.q.FinishAttempt(ctx, tx, dbgen.FinishAttemptParams{FinishedAt: nms(now), Outcome: nstr("lease_expired"),
				Error: errJSON(lost), JobID: r.ID, Attempt: r.Attempts}); err != nil {
				return err
			}
			if state.Terminal() && job.IdempotencyKey == recurringKey {
				if err := q.scheduleNext(ctx, tx, job.Type, now); err != nil {
					return err
				}
			}
			job.State = state
			reaped = append(reaped, job)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	for _, j := range reaped {
		q.log.WarnContext(ctx, "job lease expired", slog.String("job_id", id.Encode(id.Job, j.ID)),
			slog.String("type", j.Type), slog.String("worker", j.LeaseOwner), slog.String("state", string(j.State)))
		if j.State.Terminal() {
			q.recordFinish(ctx, j.Type, j.State)
		}
		if refreshed, err := q.Get(ctx, j.ID); err == nil {
			q.publish(refreshed)
		}
	}
	return len(reaped), nil
}

// Purge deletes finished jobs older than the retention windows, in small
// batches so as not to hold the single writer.
func (q *Queue) Purge(ctx context.Context, doneBefore, failedBefore time.Time) (int, error) {
	total := 0
	for {
		var n int64
		err := q.db.WithTx(ctx, func(tx *sql.Tx) error {
			var err error
			n, err = q.q.PurgeFinishedJobs(ctx, tx, dbgen.PurgeFinishedJobsParams{DoneBefore: nms(doneBefore), FailedBefore: nms(failedBefore), Max: 500})
			return err
		})
		if err != nil {
			return total, err
		}
		total += int(n)
		if n < 500 {
			return total, nil
		}
	}
}

func (q *Queue) backoff(attempt int) time.Duration {
	d := q.opts.BackoffBase << min(max(attempt-1, 0), 20)
	if d > q.opts.BackoffMax || d <= 0 {
		d = q.opts.BackoffMax
	}
	// Equal jitter: spread retries so failures do not stampede together.
	return d/2 + time.Duration(rand.Int64N(int64(d/2)+1))
}

// ---------- admin ----------

// Get returns a job.
func (q *Queue) Get(ctx context.Context, jobID id.ID) (Job, error) {
	row, err := q.q.GetJob(ctx, q.db.Reader(), jobID.Bytes())
	if errors.Is(err, sql.ErrNoRows) {
		return Job{}, ErrNotFound
	}
	if err != nil {
		return Job{}, err
	}
	return toJob(row)
}

// Attempts returns the history of a job.
func (q *Queue) Attempts(ctx context.Context, jobID id.ID) ([]Attempt, error) {
	rows, err := q.q.ListJobAttempts(ctx, q.db.Reader(), jobID.Bytes())
	if err != nil {
		return nil, err
	}
	out := make([]Attempt, len(rows))
	for i, r := range rows {
		a := Attempt{Attempt: int(r.Attempt), Worker: r.Worker, StartedAt: time.UnixMilli(r.StartedAt).UTC(), Outcome: r.Outcome.String}
		if r.FinishedAt.Valid {
			t := time.UnixMilli(r.FinishedAt.Int64).UTC()
			a.FinishedAt = &t
		}
		if r.Error.Valid {
			var e JobError
			if json.Unmarshal([]byte(r.Error.String), &e) == nil {
				a.Error = &e
			}
		}
		out[i] = a
	}
	return out, nil
}

// Cancel cancels a waiting job at once, or asks a running one to stop
// (its worker sees it at the next heartbeat).
func (q *Queue) Cancel(ctx context.Context, jobID id.ID) (Job, error) {
	now := q.clock()
	err := q.db.WithTx(ctx, func(tx *sql.Tx) error {
		n, err := q.q.CancelPendingJob(ctx, tx, dbgen.CancelPendingJobParams{Now: nms(now), ID: jobID.Bytes()})
		if err != nil {
			return err
		}
		if n == 1 {
			// This time is skipped, not those after: a recurring job cancelled while it waited would
			// otherwise not come back before a restart (audit 2026-12).
			row, err := q.q.GetJob(ctx, tx, jobID.Bytes())
			if err != nil || !row.IdempotencyKey.Valid || row.IdempotencyKey.String != recurringKey {
				return err
			}
			return q.scheduleNext(ctx, tx, row.Type, now)
		}
		n, err = q.q.RequestJobCancel(ctx, tx, dbgen.RequestJobCancelParams{Now: ms(now), ID: jobID.Bytes()})
		if err != nil || n == 1 {
			return err
		}
		if _, err := q.q.GetJob(ctx, tx, jobID.Bytes()); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return ErrConflict
	})
	if err != nil {
		return Job{}, err
	}
	job, err := q.Get(ctx, jobID)
	if err == nil {
		if job.State == StateCancelled {
			q.recordFinish(ctx, job.Type, StateCancelled)
		}
		q.publish(job)
	}
	return job, err
}

// Retry puts a failed, dead-lettered or cancelled job back in the queue
// with a fresh attempt budget; the attempts made stay in its history.
func (q *Queue) Retry(ctx context.Context, jobID id.ID) (Job, error) {
	now := q.clock()
	err := q.db.WithTx(ctx, func(tx *sql.Tx) error {
		n, err := q.q.RetryJobNow(ctx, tx, dbgen.RetryJobNowParams{Now: ms(now), ID: jobID.Bytes()})
		if err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return ErrConflict // another live job holds the same idempotency key
			}
			return err
		}
		if n == 1 {
			return nil
		}
		if _, err := q.q.GetJob(ctx, tx, jobID.Bytes()); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return ErrConflict
	})
	if err != nil {
		return Job{}, err
	}
	q.signal()
	job, err := q.Get(ctx, jobID)
	if err == nil {
		q.publish(job)
	}
	return job, err
}

// Dismiss removes a failed job and its attempts, for an admin who read it and
// will not retry it (V1 review, 5.4). Only a failure: the other jobs finish
// or go on their own. ErrConflict for a job in another state.
func (q *Queue) Dismiss(ctx context.Context, jobID id.ID) error {
	j, err := q.Get(ctx, jobID)
	if err != nil {
		return err
	}
	err = q.db.WithTx(ctx, func(tx *sql.Tx) error {
		n, err := q.q.DismissFailedJob(ctx, tx, jobID.Bytes())
		if err != nil || n == 1 {
			return err
		}
		if _, err := q.q.GetJob(ctx, tx, jobID.Bytes()); errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		return ErrConflict
	})
	if err == nil {
		q.publishTo(j, "removed", map[string]string{"id": id.Encode(id.Job, j.ID)})
	}
	return err
}

// DismissFailed removes every failed job, of one type if given ("" for all),
// in small batches like Purge. Failures nobody dismisses go after
// the month Purge keeps them.
func (q *Queue) DismissFailed(ctx context.Context, typ string) (int, error) {
	var t any
	if typ != "" {
		t = typ
	}
	total := 0
	for {
		var n int64
		err := q.db.WithTx(ctx, func(tx *sql.Tx) error {
			var err error
			n, err = q.q.DismissFailedJobs(ctx, tx, dbgen.DismissFailedJobsParams{Type: t, Max: 500})
			return err
		})
		if err != nil {
			return total, err
		}
		total += int(n)
		if n < 500 {
			if total > 0 && q.bus != nil {
				// Every open page drops them; a failure on a private space was the owner's to see, and
				// the owner's page drops it too (V2, administration).
				q.bus.Publish("jobs", "removed", map[string]string{"state": string(StateFailed), "type": typ}, events.Audience{Everyone: true})
			}
			return total, nil
		}
	}
}

// ListFilter selects jobs for the admin list.
type ListFilter struct {
	State  State
	Type   string
	Owner  *id.ID
	Cursor string
	Limit  int
}

// List returns jobs, newest first, and the cursor of the next page ("" at
// the end).
func (q *Queue) List(ctx context.Context, f ListFilter) ([]Job, string, error) {
	if f.Limit <= 0 || f.Limit > 200 {
		f.Limit = 50
	}
	p := dbgen.ListJobsParams{Max: int64(f.Limit) + 1}
	if f.State != "" {
		p.State = string(f.State)
	}
	if f.Type != "" {
		p.Type = f.Type
	}
	if f.Owner != nil {
		p.Owner = f.Owner.Bytes()
	}
	if f.Cursor != "" {
		created, last, err := decodeCursor(f.Cursor)
		if err != nil {
			return nil, "", err
		}
		p.BeforeCreated, p.BeforeID = created, last
	}
	rows, err := q.q.ListJobs(ctx, q.db.Reader(), p)
	if err != nil {
		return nil, "", err
	}
	next := ""
	if len(rows) > f.Limit {
		rows = rows[:f.Limit]
		lastRow := rows[len(rows)-1]
		next = encodeCursor(lastRow.CreatedAt, lastRow.ID)
	}
	out := make([]Job, 0, len(rows))
	for _, r := range rows {
		j, err := toJob(r)
		if err != nil {
			return nil, "", err
		}
		out = append(out, j)
	}
	return out, next, nil
}

// ErrBadCursor is returned for a malformed pagination cursor.
var ErrBadCursor = errors.New("jobs: malformed cursor")

func encodeCursor(created int64, jobID []byte) string {
	b := make([]byte, 8, 24)
	binary.BigEndian.PutUint64(b, uint64(created))
	return base64.RawURLEncoding.EncodeToString(append(b, jobID...))
}

func decodeCursor(s string) (int64, []byte, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil || len(b) != 24 {
		return 0, nil, ErrBadCursor
	}
	return int64(binary.BigEndian.Uint64(b[:8])), b[8:], nil
}

// ---------- conversion, events, metrics ----------

func toJob(r dbgen.Job) (Job, error) {
	jid, err := id.FromBytes(r.ID)
	if err != nil {
		return Job{}, err
	}
	at := func(v int64) time.Time { return time.UnixMilli(v).UTC() }
	var params map[string]string
	if err := json.Unmarshal([]byte(r.LabelParams), &params); err != nil {
		return Job{}, err
	}
	j := Job{ID: jid, Type: r.Type, Label: r.Label, LabelKey: r.LabelKey, LabelParams: params, Payload: json.RawMessage(r.Payload), PayloadVersion: int(r.PayloadVersion),
		Priority: int(r.Priority), State: State(r.State), RunAt: at(r.RunAt), Attempts: int(r.Attempts),
		MaxAttempts: int(r.MaxAttempts), LeaseOwner: r.LeaseOwner.String, CancelRequested: r.CancelRequested == 1,
		IdempotencyKey: r.IdempotencyKey.String, CreatedAt: at(r.CreatedAt), UpdatedAt: at(r.UpdatedAt)}
	if r.LeaseExpiresAt.Valid {
		t := at(r.LeaseExpiresAt.Int64)
		j.LeaseExpiresAt = &t
	}
	if r.Progress.Valid {
		p := r.Progress.Float64
		j.Progress = &p
	}
	if r.LastError.Valid {
		var e JobError
		if json.Unmarshal([]byte(r.LastError.String), &e) == nil {
			j.LastError = &e
		}
	}
	if r.Result.Valid {
		j.Result = json.RawMessage(r.Result.String)
	}
	if r.Subject.Valid {
		var s Subject
		if json.Unmarshal([]byte(r.Subject.String), &s) == nil {
			j.Subject = &s
		}
	}
	if len(r.OwnerAccountID) == 16 {
		o, _ := id.FromBytes(r.OwnerAccountID)
		j.Owner = &o
	}
	if r.StartedAt.Valid {
		t := at(r.StartedAt.Int64)
		j.StartedAt = &t
	}
	if r.FinishedAt.Valid {
		t := at(r.FinishedAt.Int64)
		j.FinishedAt = &t
	}
	return j, nil
}

// View is the public JSON form of a job (api/openapi.yaml, schema Job).
// It never includes the payload or the result, which may hold paths.
type View struct {
	ID       string `json:"id"`
	Type     string `json:"type"`
	Label    string `json:"label"`
	LabelKey string `json:"label_key,omitempty"`
	// LabelParams hold what Label already shows, no more.
	LabelParams map[string]string `json:"label_params,omitempty"`
	State       State             `json:"state"`
	Attempts    int               `json:"attempts"`
	MaxAttempts int               `json:"max_attempts"`
	Progress    *float64          `json:"progress"`
	CreatedAt   time.Time         `json:"created_at"`
	RunAt       time.Time         `json:"run_at"`
	StartedAt   *time.Time        `json:"started_at"`
	FinishedAt  *time.Time        `json:"finished_at"`
	DurationMs  *int64            `json:"duration_ms"`
	Error       *JobError         `json:"error"`
	Cancelling  bool              `json:"cancelling"`
	// Held: it runs, and waits while someone is watching (ADR 0068).
	Held    bool     `json:"held,omitempty"`
	Subject *Subject `json:"subject"`
}

// ToView converts a job for the API and events.
func ToView(j Job) View {
	v := View{ID: id.Encode(id.Job, j.ID), Type: j.Type, Label: j.Label, LabelKey: j.LabelKey, LabelParams: j.LabelParams, State: j.State, Attempts: j.Attempts,
		MaxAttempts: j.MaxAttempts, Progress: j.Progress, CreatedAt: j.CreatedAt, RunAt: j.RunAt,
		StartedAt: j.StartedAt, FinishedAt: j.FinishedAt, Error: j.LastError, Cancelling: j.CancelRequested && j.State == StateRunning,
		Subject: j.Subject}
	if d := j.Duration(); d != nil {
		msd := d.Milliseconds()
		v.DurationMs = &msd
	}
	return v
}

// SetPrivacy says how to tell the jobs that work on an account's private space: a scan of its folder,
// a download into it. Those are shown to that account alone, administrators included (ADR 0018,
// audit V1 2.2). Set once, before the queue runs.
func (q *Queue) SetPrivacy(f func(ctx context.Context, j Job) (*id.ID, error)) {
	q.mu.Lock()
	q.privateOf = f
	q.mu.Unlock()
}

// SetHeld says how to tell the jobs that wait for what is being watched (ADR
// 0068). Set once, before the queue runs.
func (q *Queue) SetHeld(f func(jobType string) bool) {
	q.mu.Lock()
	q.heldNow = f
	q.mu.Unlock()
}

// View is ToView, with what only this server knows of a job that runs.
func (q *Queue) View(j Job) View {
	v := ToView(j)
	q.mu.Lock()
	f := q.heldNow
	q.mu.Unlock()
	v.Held = f != nil && j.State == StateRunning && f(j.Type)
	return v
}

// PrivateOwner is the account whose private space j works on; nil when j is not private.
func (q *Queue) PrivateOwner(ctx context.Context, j Job) (*id.ID, error) {
	q.mu.Lock()
	f := q.privateOf
	q.mu.Unlock()
	if f == nil {
		return nil, nil
	}
	return f(ctx, j)
}

func (q *Queue) publish(j Job) { q.publishTo(j, "updated", ToView(j)) }

// publishTo says something of j to whoever may see it: jobs.updated with its view, jobs.removed with its id
// once dismissed, so that every page open on the queue drops it (V2, administration).
func (q *Queue) publishTo(j Job, typ string, data any) {
	if q.bus == nil {
		return
	}
	aud := events.Audience{Admins: true, Account: j.Owner}
	owner, err := q.PrivateOwner(context.Background(), j)
	switch {
	case err != nil:
		return // unsure whose it is: said to nobody rather than to everyone
	case owner != nil:
		aud = events.Audience{Account: owner}
	}
	q.bus.Publish("jobs", typ, data, aud)
}

func (q *Queue) initMetrics(mp metric.MeterProvider) error {
	m := mp.Meter("protoflix/jobs")
	var err error
	if q.finished, err = m.Int64Counter("protoflix.jobs.finished",
		metric.WithDescription("Jobs reaching a terminal state, by type and state.")); err != nil {
		return err
	}
	live, err := m.Int64ObservableGauge("protoflix.jobs.live",
		metric.WithDescription("Jobs queued, running or waiting for a retry, by type and state."))
	if err != nil {
		return err
	}
	age, err := m.Float64ObservableGauge("protoflix.jobs.oldest_ready_age",
		metric.WithUnit("s"), metric.WithDescription("Age of the oldest job ready to run, by type (queue latency)."))
	if err != nil {
		return err
	}
	q.statsReg, err = m.RegisterCallback(func(ctx context.Context, o metric.Observer) error {
		rows, err := q.q.CountLiveJobs(ctx, q.db.Reader())
		if err != nil {
			return nil // never fail a scrape for this
		}
		now := q.clock()
		for _, r := range rows {
			attrs := metric.WithAttributes(attribute.String("type", r.Type), attribute.String("state", r.State))
			o.ObserveInt64(live, r.N, attrs)
			if r.State != string(StateRunning) && r.OldestRunAt <= ms(now) {
				o.ObserveFloat64(age, now.Sub(time.UnixMilli(r.OldestRunAt)).Seconds(),
					metric.WithAttributes(attribute.String("type", r.Type)))
			}
		}
		return nil
	}, live, age)
	return err
}

func (q *Queue) recordFinish(ctx context.Context, typ string, s State) {
	q.finished.Add(ctx, 1, metric.WithAttributes(attribute.String("type", typ), attribute.String("state", string(s))))
}

// Close unregisters the metric callbacks.
func (q *Queue) Close() {
	if q.statsReg != nil {
		_ = q.statsReg.Unregister()
	}
}
