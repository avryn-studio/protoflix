// Package subtitles fetches subtitles through a module (ADR 0024, lot 8), keeps them
// outside the libraries, which the server only reads, and offers them to playback
// as more tracks. Both sides of the module protocol are here.
package subtitles

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"protoflix/server/internal/modules/protocol"
)

// The calls a subtitle module answers.
const (
	MethodSearch = "subtitles.search"
	MethodFetch  = "subtitles.fetch"
)

// Limits on what comes back.
const (
	MaxResults = 60
	MaxFile    = 2 << 20 // a real subtitle file is far smaller
	callLimit  = 45 * time.Second
	maxID      = 64
)

// Query describes what is played. Languages are two letters ("fr").
type Query struct {
	Kind         string   `json:"kind"` // movie, episode
	Title        string   `json:"title,omitempty"`
	Year         int      `json:"year,omitempty"`
	IMDbID       string   `json:"imdb_id,omitempty"`
	TMDbID       string   `json:"tmdb_id,omitempty"`
	ParentIMDbID string   `json:"parent_imdb_id,omitempty"`
	ParentTMDbID string   `json:"parent_tmdb_id,omitempty"`
	Season       int      `json:"season,omitempty"`
	Episode      int      `json:"episode,omitempty"`
	Languages    []string `json:"languages"`
	MovieHash    string   `json:"moviehash,omitempty"`
	FileName     string   `json:"file_name,omitempty"`
}

// Result is one subtitle offered.
type Result struct {
	ID              string  `json:"id"`
	Language        string  `json:"language"`
	Release         string  `json:"release"`
	Downloads       int     `json:"downloads"`
	HearingImpaired bool    `json:"hearing_impaired"`
	HashMatch       bool    `json:"hash_match"`
	MachineMade     bool    `json:"machine_made"`
	FPS             float64 `json:"fps,omitempty"`
	// Saved: already kept for this file. Set by the server; fetching it again
	// would spend a download for nothing.
	Saved bool `json:"saved"`
}

// Quota is what the service still allows today, when it is known: downloads
// are counted per account, or per address without one.
type Quota struct {
	Remaining int    `json:"remaining"`
	ResetAt   string `json:"reset_at,omitempty"` // RFC 3339, UTC
}

// clean keeps a quota that reads as one.
func (q *Quota) clean() *Quota {
	if q == nil || q.Remaining < 0 || q.Remaining > 100000 {
		return nil
	}
	out := &Quota{Remaining: q.Remaining}
	if t, err := time.Parse(time.RFC3339, q.ResetAt); err == nil {
		out.ResetAt = t.UTC().Format(time.RFC3339)
	}
	return out
}

// Answer is a search's results, and what the service says alongside (a credit
// it asks for, a quota).
type Answer struct {
	Results []Result `json:"results"`
	Credit  string   `json:"credit,omitempty"`
	Quota   *Quota   `json:"quota,omitempty"`
}

// File is a fetched subtitle, as text.
type File struct {
	Name  string `json:"name"`
	Data  []byte `json:"data"`
	Quota *Quota `json:"quota,omitempty"`
}

// Provider finds and fetches subtitles.
type Provider interface {
	Search(ctx context.Context, q Query) (Answer, error)
	Fetch(ctx context.Context, id string) (File, error)
}

// Error is a refusal the administrator should read.
type Error struct {
	Code   string
	Status int
	Msg    string
	// In a module: why, and for how long (see Refusal).
	Reason string
	Wait   time.Duration
}

// Reasons of a refusal, known to the server and the web.
const (
	ReasonQuota = "quota" // the day's downloads are spent
	ReasonBusy  = "busy"  // too many requests: try again in a moment
	ReasonLogin = "login" // the account set is refused
)

func (e *Error) Error() string { return e.Msg }

// RetryAfter is sent to the client as Retry-After.
func (e *Error) RetryAfter() time.Duration { return e.Wait }
func (e *Error) ErrorCode() string         { return e.Code }
func (e *Error) HTTPStatus() int           { return e.Status }
func failed(msg string) *Error             { return &Error{Code: "subtitles_failed", Status: 502, Msg: msg} }
func refusedBy(msg string) *Error          { return &Error{Code: "subtitles_refused", Status: 422, Msg: msg} }
func unavailable(msg string) *Error {
	return &Error{Code: "subtitles_unavailable", Status: 502, Msg: msg}
}

// Remote is the server's side: what comes back is checked and cleaned, since it
// is shown to people and written to disk.
type Remote struct {
	Call func(ctx context.Context, method string, params, result any) error
}

var _ Provider = Remote{}

func (r Remote) call(ctx context.Context, method string, params, result any) error {
	limited, cancel := context.WithTimeout(ctx, callLimit)
	defer cancel()
	err := r.Call(limited, method, params, result)
	switch {
	case err == nil:
		return nil
	case ctx.Err() != nil:
		return ctx.Err()
	}
	var e *protocol.Error
	if errors.As(err, &e) && e.Code == CodeRefused {
		out := refusedBy(protocol.Text(e.Message))
		wait := time.Duration(min(max(e.RetryAfter, 0), 2*86400)) * time.Second
		switch e.Reason {
		case ReasonQuota:
			out.Code, out.Status, out.Wait = "subtitles_quota", 429, wait
		case ReasonBusy:
			out.Code, out.Status, out.Wait = "subtitles_busy", 429, max(wait, time.Second)
		case ReasonLogin:
			out.Code = "subtitles_login"
		}
		return out
	}
	if errors.As(err, &e) && e.Code == protocol.CodeUnavailable {
		return failed(protocol.Text(e.Message))
	}
	return unavailable("Le module de sous-titres ne répond pas.")
}

// Search implements Provider.
func (r Remote) Search(ctx context.Context, q Query) (Answer, error) {
	var a Answer
	if err := r.call(ctx, MethodSearch, q, &a); err != nil {
		return Answer{}, err
	}
	out := Answer{Results: []Result{}, Credit: protocol.Text(a.Credit), Quota: a.Quota.clean()}
	seen := map[string]bool{}
	for _, x := range a.Results {
		if len(out.Results) == MaxResults {
			break
		}
		if x.ID == "" || len(x.ID) > maxID || seen[x.ID] {
			continue
		}
		seen[x.ID] = true
		x.Language, x.Release = protocol.Text(x.Language), protocol.Text(x.Release)
		if len(x.Language) > 8 {
			continue
		}
		x.Downloads = max(x.Downloads, 0)
		x.Saved = false
		out.Results = append(out.Results, x)
	}
	return out, nil
}

// Fetch implements Provider.
func (r Remote) Fetch(ctx context.Context, id string) (File, error) {
	var f File
	if err := r.call(ctx, MethodFetch, fetchRequest{id}, &f); err != nil {
		return File{}, err
	}
	if len(f.Data) == 0 || len(f.Data) > MaxFile {
		return File{}, failed("Le fichier de sous-titres reçu est vide ou trop grand.")
	}
	f.Name, f.Quota = protocol.Text(f.Name), f.Quota.clean()
	return f, nil
}

// CodeRefused: this request will not work as it is (a quota, a login).
const CodeRefused = "subtitles_refused"

type fetchRequest struct {
	ID string `json:"id"`
}

// Handle answers the server's calls in a module.
func Handle(ctx context.Context, p Provider, method string, params json.RawMessage) (any, error) {
	switch method {
	case MethodSearch:
		var q Query
		if err := json.Unmarshal(params, &q); err != nil {
			return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
		}
		a, err := p.Search(ctx, q)
		return a, answer(err)
	case MethodFetch:
		var q fetchRequest
		if err := json.Unmarshal(params, &q); err != nil {
			return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
		}
		f, err := p.Fetch(ctx, q.ID)
		return f, answer(err)
	}
	return nil, protocol.Errorf(protocol.CodeUnknown, "no method %s", method)
}

// Refused marks an error as a refusal, in a module.
func Refused(msg string) error { return &Error{Code: CodeRefused, Msg: msg} }

// Refusal is a refusal with its reason, and how long to wait when it passes.
func Refusal(reason string, wait time.Duration, msg string) error {
	return &Error{Code: CodeRefused, Msg: msg, Reason: reason, Wait: wait}
}

func answer(err error) error {
	if err == nil {
		return nil
	}
	var e *Error
	if errors.As(err, &e) && e.Code == CodeRefused {
		return &protocol.Error{Code: CodeRefused, Message: e.Msg, Reason: e.Reason, RetryAfter: int(e.Wait.Round(time.Second) / time.Second)}
	}
	return protocol.Errorf(protocol.CodeUnavailable, "%s", err.Error())
}
