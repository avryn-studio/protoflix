package mediaanalysis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
)

// Analysis on a remote worker (ADR 0020, V2 step 3b). The worker runs the same
// AnalyseSource, over a Store made of calls to the coordinator (RemoteStore):
// it asks which files wait ("next"), probes them through its own mount, and
// sends each result ("save"). The coordinator answers through an Exchange,
// which writes into the real store, and only for files it handed to that job.

// JobType is the analysis of one source's pending files.
const JobType = "media.analyze"

// RemoteJob is what a worker is given for an analysis.
type RemoteJob struct {
	SourceID string `json:"source_id"`
	// Root is the source's folder on the coordinator; the worker maps it to its own.
	Root string `json:"root"`
	// Pending is how many files wait, for progress.
	Pending int `json:"pending"`
}

// Call asks the coordinator op for the job, as workerapi.Client.Call does.
type Call func(ctx context.Context, op string, in, out any) error

// RemoteStore is a worker's Store: every read and write goes to the coordinator.
type RemoteStore struct{ Call Call }

type nextRequest struct {
	Limit int `json:"limit"`
}

// ToAnalyse implements Store; the coordinator chooses the source and the version.
func (s RemoteStore) ToAnalyse(ctx context.Context, _ id.ID, _, limit int) ([]Pending, error) {
	var out []Pending
	err := s.Call(ctx, "next", nextRequest{Limit: limit}, &out)
	return out, err
}

// Save implements Store.
func (s RemoteStore) Save(ctx context.Context, r Result) (bool, error) {
	var out struct {
		Saved bool `json:"saved"`
	}
	err := s.Call(ctx, "save", r, &out)
	return out.Saved, err
}

// Exchange answers the workers' calls on the coordinator. It remembers the
// files it handed to each job: a worker can save only those, with what the
// coordinator saw of them, never another file of this or another source.
type Exchange struct {
	store Store

	mu     sync.Mutex
	issued map[id.ID]map[id.ID]Pending // job → files handed out
}

// NewExchange answers over store.
func NewExchange(store Store) *Exchange {
	return &Exchange{store: store, issued: map[id.ID]map[id.ID]Pending{}}
}

// maxBatch bounds a "next" answer.
const maxBatch = 200

// ErrNotIssued is a result for a file the job was not given.
var ErrNotIssued = errors.New("mediaanalysis: this file was not handed to this job")

// Call answers op for the job j, on source.
func (e *Exchange) Call(ctx context.Context, j jobs.Job, source id.ID, op string, body json.RawMessage) (json.RawMessage, error) {
	switch op {
	case "next":
		var req nextRequest
		if err := json.Unmarshal(body, &req); err != nil {
			return nil, jobs.Permanent("bad_call", err)
		}
		files, err := e.store.ToAnalyse(ctx, source, ParserVersion, min(max(req.Limit, 1), maxBatch))
		if err != nil {
			return nil, err
		}
		e.mu.Lock()
		got := e.issued[j.ID]
		if got == nil {
			got = map[id.ID]Pending{}
			e.issued[j.ID] = got
		}
		for _, f := range files {
			got[f.FileID] = f
		}
		e.mu.Unlock()
		if files == nil {
			files = []Pending{}
		}
		return json.Marshal(files)
	case "save":
		var r Result
		if err := json.Unmarshal(body, &r); err != nil {
			return nil, jobs.Permanent("bad_call", err)
		}
		e.mu.Lock()
		f, ok := e.issued[j.ID][r.File.FileID]
		if ok {
			delete(e.issued[j.ID], r.File.FileID)
		}
		e.mu.Unlock()
		if !ok {
			// Retried, not failed: a coordinator restarted meanwhile forgot what
			// it handed out, and the next attempt asks again.
			return nil, jobs.Retryable("not_issued", ErrNotIssued)
		}
		// A worker of another version would store analyses this server reads
		// again and again: refused, with a word to update it.
		if r.Unreadable == "" && r.Analysis.ParserVersion != ParserVersion {
			return nil, jobs.Permanent("parser_version", fmt.Errorf("the worker analyses with parser %d, this server with %d: update the worker",
				r.Analysis.ParserVersion, ParserVersion))
		}
		if len(r.Unreadable) > 500 {
			r.Unreadable = r.Unreadable[:500]
		}
		r.File = f // what the coordinator saw, not what the worker says
		saved, err := e.store.Save(ctx, r)
		if err != nil {
			return nil, err
		}
		return json.Marshal(map[string]bool{"saved": saved})
	}
	return nil, jobs.Permanent("bad_call", fmt.Errorf("unknown call %q", op))
}

// Forget drops what a job was handed, once it ended.
func (e *Exchange) Forget(job id.ID) {
	e.mu.Lock()
	delete(e.issued, job)
	e.mu.Unlock()
}

// RemoteHandler runs an analysis on a worker. mapRoot turns the coordinator's
// folder into this machine's; call asks the coordinator about the job.
func RemoteHandler(prober Prober, mapRoot func(root string) (string, bool),
	call func(ctx context.Context, job id.ID, op string, in, out any) error) jobs.Handler {
	return func(ctx context.Context, l jobs.Lease, p jobs.Progress) (json.RawMessage, error) {
		var rj RemoteJob
		if err := json.Unmarshal(l.Payload, &rj); err != nil {
			return nil, jobs.Permanent("bad_payload", err)
		}
		src, err := id.Decode(id.Source, rj.SourceID)
		if err != nil {
			return nil, jobs.Permanent("bad_payload", err)
		}
		local, ok := mapRoot(rj.Root)
		if !ok {
			return nil, jobs.Retryable("source_not_here", fmt.Errorf("no local folder for %s", rj.Root))
		}
		store := RemoteStore{Call: func(ctx context.Context, op string, in, out any) error { return call(ctx, l.JobID, op, in, out) }}
		c, err := NewAnalyzer(store, prober, Options{}).AnalyseSource(ctx, src, local, func(done int) {
			if rj.Pending > 0 && p != nil {
				p(min(float64(done)/float64(rj.Pending), 1))
			}
		})
		if errors.Is(err, ErrEngineMissing) {
			return nil, jobs.Permanent("engine_missing", err)
		}
		if err != nil {
			return nil, err
		}
		return json.Marshal(c)
	}
}
