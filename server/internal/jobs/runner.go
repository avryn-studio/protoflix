package jobs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"runtime/debug"
	"sort"
	"sync"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/logging"
	"protoflix/server/internal/platform/yield"
)

// Handler runs one job type. It receives the lease (payload, attempt) and
// returns an optional JSON result. It must be idempotent, honour ctx
// (cancelled on shutdown, admin cancellation, lost lease or timeout) and
// report progress through Progress when it is long.
type Handler func(ctx context.Context, l Lease, p Progress) (json.RawMessage, error)

// Progress reports completion between 0 and 1. It is cheap: the value is
// sent with the next heartbeat.
type Progress func(fraction float64)

// HandlerSpec registers a handler.
type HandlerSpec struct {
	Type        string
	Handler     Handler
	Concurrency int           // jobs of this type run in parallel by this worker; default 1
	Timeout     time.Duration // per attempt; default 30 min
	// LocalOnly handlers need the coordinator's process (direct database
	// access, e.g. maintenance). Remote workers never claim them.
	LocalOnly bool
	// Held says that the job is made to wait (someone is watching, ADR 0068):
	// that time does not count in Timeout. Nil: never.
	Held func() bool
}

// RunnerOptions configures a Runner.
type RunnerOptions struct {
	Worker WorkerInfo
	// Wake, when set, triggers an immediate claim (local queue signal).
	Wake <-chan struct{}
	// PollInterval is the fallback claim interval. Default 2s.
	PollInterval time.Duration
	// HeartbeatEvery should be well below the lease duration. Default 20s.
	HeartbeatEvery time.Duration
	// StopGrace is how long running handlers may take to stop on shutdown
	// before their jobs are released anyway. Default 10s.
	StopGrace     time.Duration
	Logger        *slog.Logger
	MeterProvider metric.MeterProvider
}

// Runner claims jobs from a Source and runs their handlers. Every goroutine
// it starts is owned by Run and stopped before Run returns.
type Runner struct {
	src      Source
	specs    map[string]HandlerSpec
	opts     RunnerOptions
	log      *slog.Logger
	duration metric.Float64Histogram

	mu      sync.Mutex
	running map[string]int // type → jobs in flight
}

// NewWorkerID returns a process-unique worker identifier.
func NewWorkerID(kind string) string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	host, _ := os.Hostname()
	if len(host) > 32 {
		host = host[:32]
	}
	return fmt.Sprintf("%s-%s-%d-%s", kind, host, os.Getpid(), hex.EncodeToString(b))
}

// NewRunner returns a runner for the given handlers.
func NewRunner(src Source, specs []HandlerSpec, o RunnerOptions) (*Runner, error) {
	if o.Worker.ID == "" {
		o.Worker = WorkerInfo{ID: NewWorkerID("local"), Kind: "local"}
	}
	if o.PollInterval <= 0 {
		o.PollInterval = 2 * time.Second
	}
	if o.HeartbeatEvery <= 0 {
		o.HeartbeatEvery = 20 * time.Second
	}
	if o.StopGrace <= 0 {
		o.StopGrace = 10 * time.Second
	}
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.MeterProvider == nil {
		o.MeterProvider = otel.GetMeterProvider()
	}
	r := &Runner{src: src, specs: map[string]HandlerSpec{}, opts: o, log: o.Logger, running: map[string]int{}}
	for _, s := range specs {
		if s.Type == "" || s.Handler == nil {
			return nil, fmt.Errorf("jobs: handler spec needs a type and a handler")
		}
		if _, dup := r.specs[s.Type]; dup {
			return nil, fmt.Errorf("jobs: two handlers for %q", s.Type)
		}
		if o.Worker.Kind == "remote" && s.LocalOnly {
			continue
		}
		if s.Concurrency <= 0 {
			s.Concurrency = 1
		}
		if s.Timeout <= 0 {
			s.Timeout = 30 * time.Minute
		}
		r.specs[s.Type] = s
	}
	var err error
	r.duration, err = o.MeterProvider.Meter("protoflix/jobs").Float64Histogram("protoflix.jobs.attempt.duration",
		metric.WithUnit("s"), metric.WithDescription("Handler run time per attempt, by type and outcome."),
		metric.WithExplicitBucketBoundaries(0.01, 0.1, 0.5, 1, 5, 15, 60, 300, 900, 3600))
	return r, err
}

// Run claims and executes jobs until ctx is cancelled, then stops the
// running handlers (releasing their jobs) and returns.
func (r *Runner) Run(ctx context.Context) error {
	if len(r.specs) == 0 {
		<-ctx.Done()
		return nil
	}
	r.log.InfoContext(ctx, "job runner started", slog.String("worker", r.opts.Worker.ID), slog.Any("types", r.types()))
	jobCtx, cancelJobs := context.WithCancel(context.WithoutCancel(ctx))
	defer cancelJobs()
	var wg sync.WaitGroup
	done := make(chan struct{}, 1) // a job finished: there may be a free slot

	ticker := time.NewTicker(r.opts.PollInterval)
	defer ticker.Stop()
	for {
		r.claimAndStart(ctx, jobCtx, &wg, done)
		select {
		case <-ctx.Done():
			r.log.InfoContext(ctx, "job runner stopping", slog.String("worker", r.opts.Worker.ID))
			stopped := make(chan struct{})
			go func() { wg.Wait(); close(stopped) }()
			select {
			case <-stopped:
			case <-time.After(r.opts.StopGrace):
				cancelJobs() // handlers that ignore ctx get their context cancelled
				<-stopped
			}
			return nil
		case <-r.opts.Wake:
		case <-ticker.C:
		case <-done:
		}
	}
}

// Busy reports a job in flight: a remote worker updates itself between jobs.
func (r *Runner) Busy() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, n := range r.running {
		if n > 0 {
			return true
		}
	}
	return false
}

func (r *Runner) types() []string {
	out := make([]string, 0, len(r.specs))
	for t := range r.specs {
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}

func (r *Runner) claimAndStart(ctx, jobCtx context.Context, wg *sync.WaitGroup, done chan<- struct{}) {
	if ctx.Err() != nil {
		return
	}
	for _, t := range r.types() {
		r.mu.Lock()
		free := r.specs[t].Concurrency - r.running[t]
		r.mu.Unlock()
		if free <= 0 {
			continue
		}
		leases, err := r.src.Claim(ctx, r.opts.Worker, []string{t}, free)
		if err != nil {
			if ctx.Err() == nil {
				r.log.WarnContext(ctx, "job claim failed", slog.String("type", t), slog.Any("error", err))
			}
			return
		}
		for _, l := range leases {
			r.mu.Lock()
			r.running[t]++
			r.mu.Unlock()
			wg.Add(1)
			go func(l Lease) {
				defer wg.Done()
				defer func() {
					r.mu.Lock()
					r.running[l.Type]--
					r.mu.Unlock()
					select {
					case done <- struct{}{}:
					default:
					}
				}()
				r.execute(ctx, jobCtx, l)
			}(l)
		}
	}
}

// execute runs one lease: handler, heartbeats, then Complete, Fail or
// Release. ctx is the runner's context (shutdown); jobCtx outlives it so
// the outcome can still be reported after a graceful stop.
func (r *Runner) execute(ctx, jobCtx context.Context, l Lease) {
	spec := r.specs[l.Type]
	log := r.log.With(slog.String("job_id", id.Encode(id.Job, l.JobID)), slog.String("type", l.Type), slog.Int("attempt", l.Attempt))

	// The handler's own lines carry the job too, through its context.
	hctx, cancel := yield.Timeout(logging.With(jobCtx,
		slog.String("job_id", id.Encode(id.Job, l.JobID)), slog.String("job_type", l.Type)), spec.Timeout, spec.Held)
	defer cancel()
	var cause struct {
		sync.Mutex
		reason string // "shutdown", "cancelled", "lease_lost"
	}
	stop := func(reason string) {
		cause.Lock()
		if cause.reason == "" {
			cause.reason = reason
		}
		cause.Unlock()
		cancel()
	}

	var progressMu sync.Mutex
	var progress *float64
	report := func(f float64) {
		progressMu.Lock()
		progress = &f
		progressMu.Unlock()
	}

	hbDone := make(chan struct{})
	go func() {
		defer close(hbDone)
		t := time.NewTicker(r.opts.HeartbeatEvery)
		defer t.Stop()
		for {
			select {
			case <-hctx.Done():
				return
			case <-ctx.Done():
				stop("shutdown")
				return
			case <-t.C:
				progressMu.Lock()
				p := progress
				progressMu.Unlock()
				cancelReq, err := r.src.Heartbeat(jobCtx, r.opts.Worker, l.JobID, p)
				switch {
				case errors.Is(err, ErrLeaseLost):
					log.WarnContext(ctx, "job lease lost, stopping the handler")
					stop("lease_lost")
					return
				case err != nil:
					log.WarnContext(ctx, "job heartbeat failed", slog.Any("error", err))
				case cancelReq:
					stop("cancelled")
					return
				}
			}
		}
	}()

	start := time.Now()
	result, err := r.safeHandle(hctx, spec.Handler, l, report)
	late := hctx.Err() == context.DeadlineExceeded
	cancel()
	<-hbDone

	cause.Lock()
	reason := cause.reason
	cause.Unlock()
	outcome := "succeeded"
	reportCtx, cancelReport := context.WithTimeout(jobCtx, 10*time.Second)
	defer cancelReport()
	switch {
	case reason == "lease_lost":
		outcome = "lease_lost" // the queue already took the job back
	case reason == "shutdown":
		outcome = "released"
		if rerr := r.src.Release(reportCtx, r.opts.Worker, l.JobID); rerr != nil && !errors.Is(rerr, ErrLeaseLost) {
			log.WarnContext(ctx, "job release failed; the lease will expire", slog.Any("error", rerr))
		}
	case reason == "cancelled":
		outcome = "cancelled"
		r.report(reportCtx, log, r.src.Fail(reportCtx, r.opts.Worker, l.JobID, JobError{Code: "cancelled", Message: "cancelled by an administrator"}))
	case err != nil:
		outcome = "failed"
		if late && errors.Is(err, context.Canceled) {
			err = context.DeadlineExceeded // a context made from ours says "canceled"
		}
		je := toJobError(err)
		// The error itself, not only its message: its details (an FFmpeg
		// command and stderr) and its causes reach the line.
		log.WarnContext(ctx, "job attempt failed", slog.String("code", je.Code), slog.Bool("retryable", je.Retryable), slog.Any("error", err))
		r.report(reportCtx, log, r.src.Fail(reportCtx, r.opts.Worker, l.JobID, *je))
	default:
		r.report(reportCtx, log, r.src.Complete(reportCtx, r.opts.Worker, l.JobID, result))
	}
	r.duration.Record(jobCtx, time.Since(start).Seconds(),
		metric.WithAttributes(attribute.String("type", l.Type), attribute.String("outcome", outcome)))
}

func (r *Runner) report(ctx context.Context, log *slog.Logger, err error) {
	if err != nil && !errors.Is(err, ErrLeaseLost) {
		log.WarnContext(ctx, "job outcome not recorded; the lease will expire and the job will be retried", slog.Any("error", err))
	}
}

// safeHandle turns a handler panic into a retryable error: one bad job
// must not take the worker down.
func (r *Runner) safeHandle(ctx context.Context, h Handler, l Lease, p Progress) (res json.RawMessage, err error) {
	defer func() {
		if v := recover(); v != nil {
			r.log.ErrorContext(ctx, "job handler panic", slog.String("type", l.Type), slog.Any("panic", v), slog.String("stack", string(debug.Stack())))
			err = &JobError{Code: "handler_panic", Message: "the handler crashed", Retryable: true}
		}
	}()
	return h(ctx, l, p)
}
