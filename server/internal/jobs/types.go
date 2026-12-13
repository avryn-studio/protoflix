// Package jobs is the durable job queue (ADR 0006) and its workers.
//
// The coordinator owns the queue (Queue, on SQLite). Workers reach it only
// through the Source interface, so the same Runner and handlers work in
// the coordinator's process today and in a remote worker later (ADR 0020).
//
// Guarantee: at least once. A handler may run again after a crash, a lost
// lease or a retry, so handlers must be idempotent. A job leaves the queue
// only through a terminal state: succeeded, failed (permanent error),
// cancelled or dead_letter (retries exhausted). Nothing is lost silently.
//
// This package is infrastructure: it holds no business rules. Domain
// packages register handlers for their job types.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"protoflix/server/internal/platform/id"
)

// State of a job.
type State string

// States (the same as the admin UI and api/openapi.yaml).
const (
	StateQueued     State = "queued"
	StateRunning    State = "running"
	StateSucceeded  State = "succeeded"
	StateRetryWait  State = "retry_wait"
	StateFailed     State = "failed"
	StateCancelled  State = "cancelled"
	StateDeadLetter State = "dead_letter"
)

// Terminal reports whether the job will not run again by itself.
func (s State) Terminal() bool {
	return s == StateSucceeded || s == StateFailed || s == StateCancelled || s == StateDeadLetter
}

// Job is the full record (admin view).
type Job struct {
	ID              id.ID
	Type            string
	Label           string
	LabelKey        string
	LabelParams     map[string]string
	Payload         json.RawMessage
	PayloadVersion  int
	Priority        int
	State           State
	RunAt           time.Time
	Attempts        int
	MaxAttempts     int
	LeaseOwner      string
	LeaseExpiresAt  *time.Time
	CancelRequested bool
	IdempotencyKey  string
	Progress        *float64
	LastError       *JobError
	Result          json.RawMessage
	Owner           *id.ID
	Subject         *Subject
	CreatedAt       time.Time
	UpdatedAt       time.Time
	StartedAt       *time.Time
	FinishedAt      *time.Time
}

// Duration returns the time from first start to finish, when known.
func (j Job) Duration() *time.Duration {
	if j.StartedAt == nil || j.FinishedAt == nil {
		return nil
	}
	d := j.FinishedAt.Sub(*j.StartedAt)
	return &d
}

// Attempt is one execution of a job.
type Attempt struct {
	Attempt    int
	Worker     string
	StartedAt  time.Time
	FinishedAt *time.Time
	Outcome    string
	Error      *JobError
}

// JobError is the structured error stored on a job. Code is a stable
// snake_case identifier; Message is safe to show to an administrator (no
// secrets; paths only in admin-scoped jobs).
type JobError struct {
	Code      string `json:"code"`
	Message   string `json:"message"`
	Retryable bool   `json:"retryable"`
	// After, on a retryable error, is when to try again instead of the
	// queue's backoff: what is waited for has its own pace. Local jobs only.
	After time.Duration `json:"-"`
}

func (e *JobError) Error() string { return e.Code + ": " + e.Message }

// Permanent marks an error as not worth retrying (bad payload, missing
// object…). The job ends in state failed.
func Permanent(code string, err error) error {
	return &JobError{Code: code, Message: err.Error(), Retryable: false}
}

// Retryable marks an error as transient with a stable code.
func Retryable(code string, err error) error {
	return &JobError{Code: code, Message: err.Error(), Retryable: true}
}

// toJobError classifies any handler error. Unclassified errors are
// retryable: a transient failure must not end a job for good.
func toJobError(err error) *JobError {
	var je *JobError
	if errors.As(err, &je) {
		return je
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return &JobError{Code: "timeout", Message: "the handler exceeded its time limit", Retryable: true}
	case errors.Is(err, context.Canceled):
		return &JobError{Code: "cancelled", Message: "the job was cancelled", Retryable: false}
	}
	msg := err.Error()
	if len(msg) > 500 {
		msg = msg[:500] + "…"
	}
	return &JobError{Code: "handler_error", Message: msg, Retryable: true}
}

// EnqueueRequest describes a new job.
type EnqueueRequest struct {
	Type  string
	Label string // shown in the admin list
	// LabelKey and LabelParams let a client say Label in its own language.
	// Default key: the type, enough for a job that always reads the same.
	LabelKey       string
	LabelParams    map[string]string
	Payload        any // marshalled to JSON
	PayloadVersion int // default 1
	Priority       int // 0..100, higher first; default 50
	RunAt          time.Time
	MaxAttempts    int // default 5
	// IdempotencyKey deduplicates live jobs: while a job of the same type
	// and key is queued, running or waiting for a retry, Enqueue returns it
	// instead of creating another (e.g. one scan per library source).
	IdempotencyKey string
	// Hasten: when that live job waits for a retry, it runs now instead.
	Hasten  bool
	Owner   *id.ID // account that started it, for user-visible jobs
	Subject *Subject
}

// Subject is what a job works on, shown to clients: public ids only,
// never a path or a secret.
type Subject struct {
	Kind      string `json:"kind"` // e.g. "source"
	ID        string `json:"id"`
	LibraryID string `json:"library_id,omitempty"`
}

// Lease is a claimed job, handed to a worker.
type Lease struct {
	JobID          id.ID
	Type           string
	Payload        json.RawMessage
	PayloadVersion int
	Attempt        int
	MaxAttempts    int
	ExpiresAt      time.Time
}

// WorkerInfo identifies a worker to the queue.
type WorkerInfo struct {
	ID   string // unique per process, e.g. "local-<pid>-<random>"
	Kind string // "local" or "remote"
}

// Source is what a worker needs from the queue (ADR 0020). The coordinator
// implements it on SQLite; a remote worker will implement it over HTTP.
type Source interface {
	// Claim leases up to max ready jobs of the given types.
	Claim(ctx context.Context, w WorkerInfo, types []string, max int) ([]Lease, error)
	// Heartbeat extends the lease and records progress. It reports whether
	// cancellation was requested. ErrLeaseLost means another worker or the
	// reaper took the job back: stop working on it.
	Heartbeat(ctx context.Context, w WorkerInfo, jobID id.ID, progress *float64) (cancel bool, err error)
	// Complete ends the job successfully with an optional result.
	Complete(ctx context.Context, w WorkerInfo, jobID id.ID, result json.RawMessage) error
	// Fail records a failed attempt: retry later, dead_letter or failed.
	Fail(ctx context.Context, w WorkerInfo, jobID id.ID, jerr JobError) error
	// Release gives a job back without counting the attempt (shutdown).
	Release(ctx context.Context, w WorkerInfo, jobID id.ID) error
}

// Errors.
var (
	ErrNotFound  = errors.New("job not found")
	ErrLeaseLost = errors.New("job lease lost: the job was reclaimed")
	ErrConflict  = errors.New("job state does not allow this action")
)

// validate checks an enqueue request and applies defaults.
func (r *EnqueueRequest) validate() error {
	if r.Type == "" || len(r.Type) > 64 {
		return fmt.Errorf("jobs: invalid type %q", r.Type)
	}
	if r.PayloadVersion == 0 {
		r.PayloadVersion = 1
	}
	if r.Priority == 0 {
		r.Priority = 50
	}
	if r.Priority < 0 || r.Priority > 100 {
		return fmt.Errorf("jobs: priority %d out of 0..100", r.Priority)
	}
	if r.MaxAttempts == 0 {
		r.MaxAttempts = 5
	}
	if r.MaxAttempts < 1 || r.MaxAttempts > 100 {
		return fmt.Errorf("jobs: max attempts %d out of 1..100", r.MaxAttempts)
	}
	if len(r.Label) > 200 {
		r.Label = r.Label[:200]
	}
	if r.LabelKey == "" {
		r.LabelKey = r.Type
	}
	if len(r.IdempotencyKey) > 200 {
		return fmt.Errorf("jobs: idempotency key too long")
	}
	return nil
}
