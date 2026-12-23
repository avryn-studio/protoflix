// Package workerapi is the internal API between this server, the coordinator, and
// its remote workers (ADR 0020, V2 step 3a).
//
// A remote worker is another machine that runs some jobs for the server, a
// conversion on a machine with a better card for instance. It never opens the
// database: it asks the coordinator for jobs, says how far it got, sends back
// what it made, and the coordinator writes the outcome itself. The same jobs.Runner
// drives it as in the server, over a jobs.Source made of HTTP calls (Client).
//
// The API listens on its own address (PROTOFLIX_INTERNAL_ADDR), off by default and
// never behind the public proxy, in TLS only, with a certificate made of the
// server's installation key: the worker's token carries that key's hash and the
// worker takes no other (as the links' own HTTPS does, links v2). Each worker has
// its own token, enrolled by an administrator and revocable.
package workerapi

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
)

// APIVersion is the internal API's; a worker of another one is refused, with a clear word.
const APIVersion = 1

// Kind is a job type a remote worker may take, and what the coordinator does
// with what comes back. Only the types given here are handed out.
type Kind struct {
	// Prepare says whether a worker that sees these source folders can run this
	// job, and what it is given: the payload, or more (a folder's path, a
	// count). nil: any worker, the payload as it is. A job it cannot run is
	// given back at once, without counting an attempt.
	Prepare func(ctx context.Context, payload json.RawMessage, roots []string) (json.RawMessage, bool)
	// Call answers what the worker asks while it works (op: "next", "save"…),
	// for a job it holds; nil: nothing to ask.
	Call func(ctx context.Context, j jobs.Job, c Call) (json.RawMessage, error)
	// Apply writes the outcome, in the coordinator: the worker's result, and the
	// file it sent ("" when none). It returns the job's result.
	Apply func(ctx context.Context, j jobs.Job, result json.RawMessage, output string) (json.RawMessage, error)
	// Failed is told when the job ended for good without success.
	Failed func(ctx context.Context, j jobs.Job, e jobs.JobError)
	// MaxOutput bounds the file a worker may send for one job; 0: none.
	MaxOutput int64
	// Room says whether the coordinator has room for n more bytes; nil: yes.
	Room func(n int64) bool
}

// Queue is what the API needs of the job queue (jobs.Queue).
type Queue interface {
	jobs.Source
	Get(ctx context.Context, jobID id.ID) (jobs.Job, error)
}

// Options wire a Server.
type Options struct {
	Queue Queue
	Store Store
	Kinds map[string]Kind
	// Key is the server's installation key: its certificate is made of it.
	Key ed25519.PrivateKey
	// Dir receives the files workers send, until their job completes.
	Dir    string
	Logger *slog.Logger
	Now    func() time.Time
	// Version of this server, told to workers: they follow it (updates).
	Version string
	// Play: conversions during playback on workers (step 3d); nil: none.
	Play *PlayHub
}

// Server serves the internal API.
type Server struct {
	o Options

	mu    sync.Mutex
	roots map[string][]string // worker instance → the source folders it sees
}

// NewServer returns the API; Serve opens it.
func NewServer(o Options) *Server {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Server{o: o, roots: map[string][]string{}}
}

// Pin is the hash a worker checks the coordinator's certificate against.
func Pin(key ed25519.PublicKey) []byte {
	h := sha256.Sum256(key)
	return h[:]
}

// certificate is the coordinator's, made of its installation key.
func certificate(key ed25519.PrivateKey) (tls.Certificate, error) {
	tmpl := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Unix(0, 0), NotAfter: time.Date(9999, 1, 1, 0, 0, 0, 0, time.UTC)}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, key.Public(), key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}

// Serve listens at addr, in TLS, until ctx ends.
func (s *Server) Serve(ctx context.Context, addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	return s.ServeListener(ctx, ln)
}

// ServeListener serves on ln, in TLS, until ctx ends.
func (s *Server) ServeListener(ctx context.Context, ln net.Listener) error {
	cert, err := certificate(s.o.Key)
	if err != nil {
		ln.Close()
		return err
	}
	// What a worker left half sent before a restart: its job will run again.
	if err := os.RemoveAll(s.o.Dir); err != nil {
		s.o.Logger.WarnContext(ctx, "worker uploads not cleared", slog.Any("error", err))
	}
	if err := os.MkdirAll(s.o.Dir, 0o700); err != nil {
		ln.Close()
		return err
	}
	srv := &http.Server{
		Handler:           s.Handler(),
		TLSConfig:         &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS13},
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       2 * time.Minute,
		ErrorLog:          slog.NewLogLogger(s.o.Logger.Handler(), slog.LevelDebug),
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	s.o.Logger.InfoContext(ctx, "internal API for remote workers listening", slog.String("addr", ln.Addr().String()))
	if err := srv.ServeTLS(ln, "", ""); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

// Handler is the API without its listener (tests).
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /internal/v1/hello", s.authed(s.hello))
	mux.HandleFunc("POST /internal/v1/jobs/claim", s.authed(s.claim))
	mux.HandleFunc("POST /internal/v1/jobs/{id}/heartbeat", s.authed(s.heartbeat))
	mux.HandleFunc("PUT /internal/v1/jobs/{id}/output", s.authed(s.output))
	mux.HandleFunc("POST /internal/v1/jobs/{id}/complete", s.authed(s.complete))
	mux.HandleFunc("POST /internal/v1/jobs/{id}/fail", s.authed(s.fail))
	mux.HandleFunc("POST /internal/v1/jobs/{id}/release", s.authed(s.release))
	mux.HandleFunc("POST /internal/v1/jobs/{id}/call/{op}", s.authed(s.call))
	if s.o.Play != nil {
		s.o.Play.routes(mux, s.authed)
	}
	return mux
}

// instanceRe: what a worker process calls itself, kept short and plain.
var instanceRe = regexp.MustCompile(`^[A-Za-z0-9._-]{1,80}$`)

// caller is the authenticated worker process.
type caller struct {
	worker Worker
	info   jobs.WorkerInfo // the lease owner: bound to the token's worker
}

func (s *Server) authed(h func(http.ResponseWriter, *http.Request, caller)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		wk, err := byToken(r.Context(), s.o.Store, token)
		if errors.Is(err, ErrNotFound) {
			writeErr(w, http.StatusUnauthorized, "unauthorized")
			return
		}
		if err != nil {
			s.o.Logger.ErrorContext(r.Context(), "worker lookup failed", slog.Any("error", err))
			writeErr(w, http.StatusInternalServerError, "internal")
			return
		}
		inst := r.Header.Get("X-Protoflix-Worker")
		if !instanceRe.MatchString(inst) {
			writeErr(w, http.StatusBadRequest, "bad_instance")
			return
		}
		// The worker's id is part of the lease owner: one worker can never
		// report on a job another one holds.
		h(w, r, caller{worker: wk, info: jobs.WorkerInfo{ID: "remote-" + wk.ID.String() + "-" + inst, Kind: "remote"}})
	}
}

// Hello is what a worker says first, and again from time to time.
type Hello struct {
	API     int      `json:"api"`
	Version string   `json:"version"`
	Types   []string `json:"types"`
	// Roots are the coordinator's source folders this worker sees (by its own
	// mount points, which it maps itself).
	Roots []string `json:"roots"`
}

// HelloReply says which of its types the coordinator hands out.
type HelloReply struct {
	API   int      `json:"api"`
	Types []string `json:"types"`
	// Version of the coordinator: a worker that updates itself follows it.
	Version string `json:"version,omitempty"`
}

func (s *Server) hello(w http.ResponseWriter, r *http.Request, c caller) {
	var h Hello
	if !readJSON(w, r, &h) {
		return
	}
	if h.API != APIVersion {
		writeJSON(w, http.StatusConflict, map[string]any{"error": "api_version", "api": APIVersion})
		return
	}
	if len(h.Types) > 64 || len(h.Roots) > 256 || len(h.Version) > 64 {
		writeErr(w, http.StatusBadRequest, "too_long")
		return
	}
	var types []string
	for _, t := range h.Types {
		if _, ok := s.o.Kinds[t]; ok && !slices.Contains(types, t) {
			types = append(types, t)
		}
	}
	s.mu.Lock()
	s.roots[c.info.ID] = h.Roots
	s.mu.Unlock()
	if err := s.o.Store.Seen(r.Context(), c.worker.ID, h.Version, types, s.o.Now()); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal")
		return
	}
	writeJSON(w, http.StatusOK, HelloReply{API: APIVersion, Types: types, Version: s.o.Version})
}

// Lease is a job handed to a worker, as the API carries it.
type Lease struct {
	JobID          string          `json:"job_id"`
	Type           string          `json:"type"`
	Payload        json.RawMessage `json:"payload"`
	PayloadVersion int             `json:"payload_version"`
	Attempt        int             `json:"attempt"`
	MaxAttempts    int             `json:"max_attempts"`
	ExpiresAt      time.Time       `json:"expires_at"`
}

type claimRequest struct {
	Types []string `json:"types"`
	Max   int      `json:"max"`
}

func (s *Server) claim(w http.ResponseWriter, r *http.Request, c caller) {
	var req claimRequest
	if !readJSON(w, r, &req) {
		return
	}
	s.mu.Lock()
	roots, said := s.roots[c.info.ID]
	s.mu.Unlock()
	if !said {
		writeErr(w, http.StatusPreconditionRequired, "hello_first")
		return
	}
	var types []string
	for _, t := range req.Types {
		if _, ok := s.o.Kinds[t]; ok {
			types = append(types, t)
		}
	}
	got, err := s.o.Queue.Claim(r.Context(), c.info, types, min(max(req.Max, 0), 16))
	if err != nil {
		s.o.Logger.ErrorContext(r.Context(), "claim for a worker failed", slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
		return
	}
	out := []Lease{}
	for _, l := range got {
		payload, ok := l.Payload, true
		if k := s.o.Kinds[l.Type]; k.Prepare != nil {
			payload, ok = k.Prepare(r.Context(), l.Payload, roots)
		}
		if !ok {
			// Its files are not where this worker looks: back at once, for another.
			if err := s.o.Queue.Release(context.WithoutCancel(r.Context()), c.info, l.JobID); err != nil {
				s.o.Logger.WarnContext(r.Context(), "job not given back; its lease will run out", slog.Any("error", err))
			}
			continue
		}
		out = append(out, Lease{JobID: id.Encode(id.Job, l.JobID), Type: l.Type, Payload: payload, PayloadVersion: l.PayloadVersion,
			Attempt: l.Attempt, MaxAttempts: l.MaxAttempts, ExpiresAt: l.ExpiresAt})
	}
	s.o.Logger.DebugContext(r.Context(), "jobs claimed by a worker", slog.String("worker", c.worker.Name), slog.Int("count", len(out)))
	writeJSON(w, http.StatusOK, out)
}

// held returns the job when this worker holds it.
func (s *Server) held(w http.ResponseWriter, r *http.Request, c caller) (jobs.Job, bool) {
	jobID, err := id.Decode(id.Job, r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return jobs.Job{}, false
	}
	j, err := s.o.Queue.Get(r.Context(), jobID)
	switch {
	case errors.Is(err, jobs.ErrNotFound):
		writeErr(w, http.StatusNotFound, "not_found")
		return jobs.Job{}, false
	case err != nil:
		writeErr(w, http.StatusInternalServerError, "internal")
		return jobs.Job{}, false
	case j.State != jobs.StateRunning || j.LeaseOwner != c.info.ID:
		writeErr(w, http.StatusConflict, "lease_lost")
		return jobs.Job{}, false
	}
	if _, ok := s.o.Kinds[j.Type]; !ok {
		writeErr(w, http.StatusConflict, "lease_lost")
		return jobs.Job{}, false
	}
	return j, true
}

type heartbeatRequest struct {
	Progress *float64 `json:"progress"`
}

func (s *Server) heartbeat(w http.ResponseWriter, r *http.Request, c caller) {
	var req heartbeatRequest
	if !readJSON(w, r, &req) {
		return
	}
	j, ok := s.held(w, r, c)
	if !ok {
		return
	}
	cancel, err := s.o.Queue.Heartbeat(r.Context(), c.info, j.ID, req.Progress)
	if !s.queueErr(w, r, err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"cancel": cancel})
}

func (s *Server) uploadPath(j jobs.Job) string {
	return filepath.Join(s.o.Dir, j.ID.String()+".part")
}

func (s *Server) output(w http.ResponseWriter, r *http.Request, c caller) {
	j, ok := s.held(w, r, c)
	if !ok {
		return
	}
	k := s.o.Kinds[j.Type]
	switch {
	case k.MaxOutput <= 0:
		writeErr(w, http.StatusBadRequest, "no_output")
		return
	case r.ContentLength < 0:
		writeErr(w, http.StatusLengthRequired, "length_required")
		return
	case r.ContentLength > k.MaxOutput:
		writeErr(w, http.StatusRequestEntityTooLarge, "too_large")
		return
	case k.Room != nil && !k.Room(r.ContentLength):
		writeErr(w, http.StatusInsufficientStorage, "no_space")
		return
	}
	// Each upload in a file of its own: a worker that lost the job and still sends must not write into
	// what the one that has it now sends.
	f, err := os.CreateTemp(s.o.Dir, j.ID.String()+".*.tmp")
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal")
		return
	}
	n, err := io.Copy(f, io.LimitReader(r.Body, r.ContentLength))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	path := f.Name()
	defer os.Remove(path) // gone once renamed
	if err != nil || n != r.ContentLength {
		writeErr(w, http.StatusBadRequest, "short_body")
		return
	}
	if j, ok = s.held(w, r, c); !ok {
		return
	}
	if err := os.Rename(path, s.uploadPath(j)); err != nil {
		writeErr(w, http.StatusInternalServerError, "internal")
		return
	}
	writeJSON(w, http.StatusOK, map[string]int64{"size_bytes": n})
}

type completeRequest struct {
	Result json.RawMessage `json:"result"`
}

func (s *Server) complete(w http.ResponseWriter, r *http.Request, c caller) {
	var req completeRequest
	if !readJSON(w, r, &req) {
		return
	}
	j, ok := s.held(w, r, c)
	if !ok {
		return
	}
	output := s.uploadPath(j)
	if _, err := os.Stat(output); err != nil {
		output = ""
	}
	defer func() {
		if output != "" {
			_ = os.Remove(output) // Apply moved it, or it is no use any more
		}
	}()
	ctx := context.WithoutCancel(r.Context())
	res, err := s.o.Kinds[j.Type].Apply(ctx, j, req.Result, output)
	if err != nil {
		s.o.Logger.WarnContext(ctx, "a worker's outcome not written", slog.String("type", j.Type), slog.Any("error", err))
		err = s.o.Queue.Fail(ctx, c.info, j.ID, *toJobError(err))
		s.ended(ctx, j.ID)
		if s.queueErr(w, r, err) {
			writeErr(w, http.StatusUnprocessableEntity, "not_applied")
		}
		return
	}
	if !s.queueErr(w, r, s.o.Queue.Complete(ctx, c.info, j.ID, res)) {
		return
	}
	s.o.Logger.InfoContext(ctx, "job done by a remote worker", slog.String("worker", c.worker.Name), slog.String("type", j.Type))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) fail(w http.ResponseWriter, r *http.Request, c caller) {
	var je jobs.JobError
	if !readJSON(w, r, &je) {
		return
	}
	if len(je.Code) > 64 {
		je.Code = je.Code[:64]
	}
	if len(je.Message) > 500 {
		je.Message = je.Message[:500]
	}
	j, ok := s.held(w, r, c)
	if !ok {
		return
	}
	_ = os.Remove(s.uploadPath(j))
	ctx := context.WithoutCancel(r.Context())
	if !s.queueErr(w, r, s.o.Queue.Fail(ctx, c.info, j.ID, je)) {
		return
	}
	s.ended(ctx, j.ID)
	w.WriteHeader(http.StatusNoContent)
}

// ended tells the job's kind when it failed for good.
func (s *Server) ended(ctx context.Context, jobID id.ID) {
	j, err := s.o.Queue.Get(ctx, jobID)
	if err != nil || (j.State != jobs.StateFailed && j.State != jobs.StateDeadLetter) {
		return
	}
	if k := s.o.Kinds[j.Type]; k.Failed != nil && j.LastError != nil {
		k.Failed(ctx, j, *j.LastError)
	}
}

func (s *Server) release(w http.ResponseWriter, r *http.Request, c caller) {
	j, ok := s.held(w, r, c)
	if !ok {
		return
	}
	_ = os.Remove(s.uploadPath(j))
	if !s.queueErr(w, r, s.o.Queue.Release(context.WithoutCancel(r.Context()), c.info, j.ID)) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Call is what a worker asks about its job.
type Call struct {
	Op   string
	Body json.RawMessage
	// Upload is the file the worker sent just before (PUT …/output), "" when
	// none. It is removed after the call: Call moves what it keeps.
	Upload string
}

// opRe: the name of a call, plain.
var opRe = regexp.MustCompile(`^[a-z_]{1,32}$`)

func (s *Server) call(w http.ResponseWriter, r *http.Request, c caller) {
	op := r.PathValue("op")
	if !opRe.MatchString(op) {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, maxJSON))
	if err != nil || !json.Valid(body) {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return
	}
	j, ok := s.held(w, r, c)
	if !ok {
		return
	}
	k := s.o.Kinds[j.Type]
	if k.Call == nil {
		writeErr(w, http.StatusNotFound, "not_found")
		return
	}
	upload := s.uploadPath(j)
	if _, err := os.Stat(upload); err != nil {
		upload = ""
	} else {
		defer os.Remove(upload)
	}
	out, err := k.Call(r.Context(), j, Call{Op: op, Body: body, Upload: upload})
	if err != nil {
		var je *jobs.JobError
		if errors.As(err, &je) {
			writeJSON(w, http.StatusUnprocessableEntity, map[string]any{"error": "refused", "job_error": je})
			return
		}
		s.o.Logger.WarnContext(r.Context(), "a worker's call failed", slog.String("type", j.Type), slog.String("op", op), slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if len(out) == 0 {
		out = json.RawMessage("null")
	}
	_, _ = w.Write(out)
}

// queueErr answers an error of the queue; true when there was none.
func (s *Server) queueErr(w http.ResponseWriter, r *http.Request, err error) bool {
	switch {
	case err == nil:
		return true
	case errors.Is(err, jobs.ErrLeaseLost), errors.Is(err, jobs.ErrNotFound):
		writeErr(w, http.StatusConflict, "lease_lost")
	default:
		s.o.Logger.ErrorContext(r.Context(), "job queue failed for a worker", slog.Any("error", err))
		writeErr(w, http.StatusInternalServerError, "internal")
	}
	return false
}

func toJobError(err error) *jobs.JobError {
	var je *jobs.JobError
	if errors.As(err, &je) {
		return je
	}
	msg := err.Error()
	if len(msg) > 500 {
		msg = msg[:500]
	}
	return &jobs.JobError{Code: "apply_failed", Message: msg, Retryable: true}
}

// maxJSON bounds a request's body; outputs go through PUT, not here.
const maxJSON = 1 << 20

func readJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxJSON)).Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_json")
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}

// String names the API for logs.
func (s *Server) String() string { return fmt.Sprintf("workerapi v%d", APIVersion) }
