package mediaanalysis

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// pendingStore is the coordinator's store: files waiting, results kept.
type pendingStore struct {
	mu    sync.Mutex
	files []Pending
	saved map[id.ID]Result
}

func (s *pendingStore) ToAnalyse(_ context.Context, _ id.ID, _, limit int) ([]Pending, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []Pending
	for _, f := range s.files {
		if _, done := s.saved[f.FileID]; !done && len(out) < limit {
			out = append(out, f)
		}
	}
	return out, nil
}

func (s *pendingStore) Save(_ context.Context, r Result) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.saved[r.File.FileID] = r
	return true, nil
}

type fakeProber struct {
	version int
	read    []string
}

func (p *fakeProber) Probe(_ context.Context, _ *storage.Root, rel string) (Analysis, error) {
	p.read = append(p.read, rel)
	if rel == "bad.mkv" {
		return Analysis{}, ErrUnreadable
	}
	return Analysis{Container: "matroska", Duration: time.Minute, ParserVersion: p.version,
		Streams: []Stream{{Index: 0, Kind: Video, Codec: "hevc", Width: 3840, Height: 2160, HDR: HDR10}}}, nil
}

// The worker's calls, as JSON both ways, straight into the coordinator's exchange.
func wire(ex *Exchange, j jobs.Job, source id.ID) func(ctx context.Context, job id.ID, op string, in, out any) error {
	return func(ctx context.Context, job id.ID, op string, in, out any) error {
		body, err := json.Marshal(in)
		if err != nil {
			return err
		}
		res, err := ex.Call(ctx, jobs.Job{ID: job, Payload: j.Payload}, source, op, body)
		if err != nil {
			return err
		}
		return json.Unmarshal(res, out)
	}
}

// A worker analyses through its own folder and the coordinator writes each
// result, with what it saw of the file (ADR 0020, step 3b).
func TestARemoteAnalysisWritesOnTheCoordinator(t *testing.T) {
	source := id.New()
	files := []Pending{{FileID: id.New(), RelPath: "a.mkv", Size: 10, MTime: 1}, {FileID: id.New(), RelPath: "bad.mkv", Size: 20, MTime: 2},
		{FileID: id.New(), RelPath: "b.mkv", Size: 30, MTime: 3}}
	store := &pendingStore{files: files, saved: map[id.ID]Result{}}
	ex := NewExchange(store)
	job := jobs.Job{ID: id.New()}
	local := t.TempDir()
	if err := os.WriteFile(filepath.Join(local, "bad.mkv"), []byte("not a film"), 0o644); err != nil {
		t.Fatal(err)
	}
	prober := &fakeProber{version: ParserVersion}
	h := RemoteHandler(prober, func(r string) (string, bool) { return local, r == "/srv/films" }, wire(ex, job, source))
	payload, _ := json.Marshal(RemoteJob{SourceID: id.Encode(id.Source, source), Root: "/srv/films", Pending: 3})
	var last float64
	res, err := h(context.Background(), jobs.Lease{JobID: job.ID, Payload: payload}, func(f float64) { last = f })
	if err != nil {
		t.Fatal(err)
	}
	var c Counters
	_ = json.Unmarshal(res, &c)
	if c.Analysed != 2 || c.Unreadable != 1 || last != 1 {
		t.Fatalf("counters %+v, progress %v", c, last)
	}
	for _, f := range files {
		r, ok := store.saved[f.FileID]
		if !ok || r.File != f {
			t.Fatalf("%s: saved %+v", f.RelPath, r)
		}
	}
	if got := store.saved[files[0].FileID].Analysis; got.Streams[0].HDR != HDR10 || got.Duration != time.Minute {
		t.Fatalf("analysis lost on the way: %+v", got)
	}
	if store.saved[files[1].FileID].Unreadable == "" {
		t.Fatal("the unreadable file is not marked")
	}
}

// A worker saves only what its job was handed, and only with this server's parser.
func TestARemoteAnalysisSavesOnlyWhatItWasGiven(t *testing.T) {
	source := id.New()
	given := Pending{FileID: id.New(), RelPath: "a.mkv", Size: 10, MTime: 1}
	store := &pendingStore{files: []Pending{given}, saved: map[id.ID]Result{}}
	ex := NewExchange(store)
	job, other := jobs.Job{ID: id.New()}, jobs.Job{ID: id.New()}
	ctx := context.Background()
	save := func(j jobs.Job, r Result) error {
		b, _ := json.Marshal(r)
		_, err := ex.Call(ctx, j, source, "save", b)
		return err
	}
	if _, err := ex.Call(ctx, job, source, "next", []byte(`{"limit":10}`)); err != nil {
		t.Fatal(err)
	}
	var je *jobs.JobError
	// Another file, or the same one for another job: refused.
	if err := save(job, Result{File: Pending{FileID: id.New()}, Unreadable: "x"}); !errors.As(err, &je) || je.Code != "not_issued" || !je.Retryable {
		t.Fatalf("a file not given: %v", err)
	}
	if err := save(other, Result{File: given, Unreadable: "x"}); !errors.As(err, &je) || je.Code != "not_issued" {
		t.Fatalf("another job's file: %v", err)
	}
	// Another parser: refused, and said why.
	if err := save(job, Result{File: given, Analysis: Analysis{ParserVersion: ParserVersion - 1}}); !errors.As(err, &je) || je.Code != "parser_version" {
		t.Fatalf("another parser: %v", err)
	}
	if len(store.saved) != 0 {
		t.Fatalf("saved %v", store.saved)
	}
	// The worker's own idea of the file is not taken: the coordinator's is.
	if _, err := ex.Call(ctx, job, source, "next", []byte(`{"limit":10}`)); err != nil {
		t.Fatal(err)
	}
	if err := save(job, Result{File: Pending{FileID: given.FileID, RelPath: "../../etc/passwd", Size: 1}, Analysis: Analysis{ParserVersion: ParserVersion}}); err != nil {
		t.Fatal(err)
	}
	if store.saved[given.FileID].File != given {
		t.Fatalf("saved as %+v", store.saved[given.FileID].File)
	}
	if _, err := ex.Call(ctx, job, source, "drop_table", []byte(`{}`)); !errors.As(err, &je) || je.Code != "bad_call" {
		t.Fatalf("unknown call: %v", err)
	}
}
