package workerapi

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/jobs"
	"protoflix/server/internal/platform/id"
)

// Client is a remote worker's side of the API: a jobs.Source over HTTP, plus
// the sending of a job's file.
type Client struct {
	base     *url.URL
	token    string
	instance string
	http     *http.Client

	mu    sync.Mutex
	hello Hello

	refused     chan struct{} // closed at the first 401: revoked, or a wrong token
	refusedOnce sync.Once
}

var _ jobs.Source = (*Client)(nil)

// ErrBadToken is a token that is not a worker's.
var ErrBadToken = errors.New("workerapi: this is not a worker token (pfw1_…)")

// ErrNotPinned is a coordinator whose certificate is not the key the token names.
var ErrNotPinned = errors.New("workerapi: the coordinator's certificate is not the key of the token")

// NewClient returns the client of a worker. base is the coordinator's internal
// address (https://host:port); the token, given at enrollment, names its key.
func NewClient(base, token string, hello Hello) (*Client, error) {
	u, err := url.Parse(strings.TrimRight(base, "/"))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("workerapi: the coordinator's address must be https://host:port, not %q", base)
	}
	token = strings.TrimSpace(token)
	rest, ok := strings.CutPrefix(token, tokenPrefix)
	if !ok {
		return nil, ErrBadToken
	}
	// The pin's 43 characters, then "_" and the secret: base64url has "_" of its own.
	pinLen := base64.RawURLEncoding.EncodedLen(sha256.Size)
	if len(rest) <= pinLen+1 || rest[pinLen] != '_' {
		return nil, ErrBadToken
	}
	pin, err := base64.RawURLEncoding.DecodeString(rest[:pinLen])
	if err != nil || len(pin) != sha256.Size {
		return nil, ErrBadToken
	}
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	host, _ := os.Hostname()
	inst := strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.' {
			return r
		}
		return '-'
	}, host)
	if len(inst) > 60 {
		inst = inst[:60]
	}
	hello.API = APIVersion
	tr := &http.Transport{
		TLSClientConfig: &tls.Config{
			MinVersion: tls.VersionTLS13,
			// Checked below: the key the token names, and nothing else.
			InsecureSkipVerify: true,
			VerifyConnection: func(cs tls.ConnectionState) error {
				if len(cs.PeerCertificates) == 0 {
					return ErrNotPinned
				}
				k, ok := cs.PeerCertificates[0].PublicKey.(ed25519.PublicKey)
				if !ok || !bytes.Equal(Pin(k), pin) {
					return ErrNotPinned
				}
				return nil
			},
		},
		ResponseHeaderTimeout: time.Minute,
		IdleConnTimeout:       2 * time.Minute,
	}
	return &Client{base: u, token: token, instance: inst + "-" + hex.EncodeToString(b), http: &http.Client{Transport: tr}, hello: hello,
		refused: make(chan struct{})}, nil
}

// apiError is the coordinator's answer to a request it refused.
type apiError struct {
	Status int
	Code   string
}

func (e *apiError) Error() string { return fmt.Sprintf("coordinator: %d %s", e.Status, e.Code) }

func (c *Client) do(ctx context.Context, method, path string, body io.Reader, size int64, out any) error {
	req, err := http.NewRequestWithContext(ctx, method, c.base.String()+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("X-Protoflix-Worker", c.instance)
	if size >= 0 {
		req.ContentLength = size
	}
	if method != http.MethodPut {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 300 {
		var e struct {
			Error    string         `json:"error"`
			JobError *jobs.JobError `json:"job_error"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 4096)).Decode(&e)
		if e.JobError != nil {
			return e.JobError // the coordinator's reason, as a job error: permanent or not
		}
		if resp.StatusCode == http.StatusConflict && e.Error == "lease_lost" {
			return jobs.ErrLeaseLost
		}
		if resp.StatusCode == http.StatusUnauthorized {
			c.refusedOnce.Do(func() { close(c.refused) })
		}
		return &apiError{Status: resp.StatusCode, Code: e.Error}
	}
	if out != nil {
		return json.NewDecoder(io.LimitReader(resp.Body, 8<<20)).Decode(out)
	}
	return nil
}

func (c *Client) post(ctx context.Context, path string, in, out any) error {
	b, err := json.Marshal(in)
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPost, path, bytes.NewReader(b), int64(len(b)), out)
}

// Hello tells the coordinator who this worker is, and returns the types it will hand out.
func (c *Client) Hello(ctx context.Context) (HelloReply, error) {
	c.mu.Lock()
	h := c.hello
	c.mu.Unlock()
	var r HelloReply
	err := c.post(ctx, "/internal/v1/hello", h, &r)
	var ae *apiError
	if errors.As(err, &ae) && ae.Code == "api_version" {
		return r, fmt.Errorf("workerapi: the coordinator speaks another version of the internal API: update this worker or the server")
	}
	return r, err
}

// Claim implements jobs.Source. A coordinator restarted since the last hello
// asks for it again: it is said, then the claim is made once more.
func (c *Client) Claim(ctx context.Context, _ jobs.WorkerInfo, types []string, max int) ([]jobs.Lease, error) {
	var got []Lease
	err := c.post(ctx, "/internal/v1/jobs/claim", claimRequest{Types: types, Max: max}, &got)
	var ae *apiError
	if errors.As(err, &ae) && ae.Code == "hello_first" {
		if _, err := c.Hello(ctx); err != nil {
			return nil, err
		}
		err = c.post(ctx, "/internal/v1/jobs/claim", claimRequest{Types: types, Max: max}, &got)
	}
	if err != nil {
		return nil, err
	}
	out := make([]jobs.Lease, 0, len(got))
	for _, l := range got {
		jid, err := id.Decode(id.Job, l.JobID)
		if err != nil {
			return nil, err
		}
		out = append(out, jobs.Lease{JobID: jid, Type: l.Type, Payload: l.Payload, PayloadVersion: l.PayloadVersion,
			Attempt: l.Attempt, MaxAttempts: l.MaxAttempts, ExpiresAt: l.ExpiresAt})
	}
	return out, nil
}

func jobPath(jobID id.ID, what string) string {
	return "/internal/v1/jobs/" + id.Encode(id.Job, jobID) + "/" + what
}

// Heartbeat implements jobs.Source.
func (c *Client) Heartbeat(ctx context.Context, _ jobs.WorkerInfo, jobID id.ID, progress *float64) (bool, error) {
	var r struct {
		Cancel bool `json:"cancel"`
	}
	err := c.post(ctx, jobPath(jobID, "heartbeat"), heartbeatRequest{Progress: progress}, &r)
	return r.Cancel, err
}

// Complete implements jobs.Source.
func (c *Client) Complete(ctx context.Context, _ jobs.WorkerInfo, jobID id.ID, result json.RawMessage) error {
	return c.post(ctx, jobPath(jobID, "complete"), completeRequest{Result: result}, nil)
}

// Fail implements jobs.Source.
func (c *Client) Fail(ctx context.Context, _ jobs.WorkerInfo, jobID id.ID, jerr jobs.JobError) error {
	return c.post(ctx, jobPath(jobID, "fail"), jerr, nil)
}

// Release implements jobs.Source.
func (c *Client) Release(ctx context.Context, _ jobs.WorkerInfo, jobID id.ID) error {
	return c.post(ctx, jobPath(jobID, "release"), struct{}{}, nil)
}

// Call asks the coordinator something about a job this worker holds.
func (c *Client) Call(ctx context.Context, jobID id.ID, op string, in, out any) error {
	return c.post(ctx, jobPath(jobID, "call/"+op), in, out)
}

// Upload sends the file a job made, before Complete.
func (c *Client) Upload(ctx context.Context, jobID id.ID, path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	return c.do(ctx, http.MethodPut, jobPath(jobID, "output"), f, st.Size(), nil)
}

// Refused is closed once the coordinator refuses the token: the worker was
// revoked, or the token is not this server's. Asking again is no use.
func (c *Client) Refused() <-chan struct{} { return c.refused }

// Instance is how this process is known to the coordinator.
func (c *Client) Instance() string { return c.instance }
