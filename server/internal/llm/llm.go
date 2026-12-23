// Package llm speaks to the language models an administrator may choose: Claude, OpenAI,
// or a model behind an address that speaks as OpenAI does, often one of the house. The
// translation of subtitles (ADR 0069) and that of books (ADR 0076) share it: one
// place for the keys, the hosts that may be reached, the failures and the prices.
//
// It knows nothing of what is asked. What a provider writes when it fails may quote the
// key: it never leaves this package.
package llm

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"protoflix/server/internal/platform/outbound"
)

// Part of a question: a text, or a picture.
type Part struct {
	Text string
	JPEG []byte
}

// Question is one call. The answer is a JSON object that follows Schema.
type Question struct {
	System string
	Parts  []Part
	Schema json.RawMessage
	// Name of the schema, and Shape: an example of the answer, for the servers that know
	// no schema.
	Name, Shape string
	// Effort of a Claude model ("" for its own default), and Reasoning, the same for an
	// OpenAI model that reasons.
	Effort, Reasoning string
}

// Model answers.
type Model interface {
	// Ask gives the text of the answer; Object reads it.
	Ask(ctx context.Context, q Question) (string, Usage, error)
	// Check tells whether the address, the key and the model answer. It is free.
	Check(ctx context.Context) error
}

// Usage is what a call consumed, in tokens.
type Usage struct {
	Input  int64 `json:"input"`
	Output int64 `json:"output"`
}

// Add counts another call.
func (u *Usage) Add(v Usage) { u.Input += v.Input; u.Output += v.Output }

// Fault is a provider's failure, said by a code: what a provider writes may
// quote the key, and never goes further than this package.
type Fault struct {
	Code   string
	Status int
	// Again: the same call may work later.
	Again bool
}

func (f *Fault) Error() string {
	if f.Status > 0 {
		return fmt.Sprintf("%s (HTTP %d)", f.Code, f.Status)
	}
	return f.Code
}

// Codes of a Fault, worded by the clients.
const (
	FaultKey         = "ai_key_refused"
	FaultModel       = "ai_model_unknown"
	FaultCredit      = "ai_no_credit"
	FaultBusy        = "ai_busy"
	FaultUnreachable = "ai_unreachable"
	FaultRequest     = "ai_request_refused"
	FaultAnswer      = "ai_answer_unreadable"
)

// Internal to a job: the question must be cut. ErrDeclined: the model will not answer it.
// ErrShort: its answer did not fit, or never took the shape asked.
var (
	ErrDeclined = errors.New("llm: the model declined")
	ErrShort    = errors.New("llm: the answer was cut")
)

// AsFault words what a job may meet as a Fault.
func AsFault(err error) error {
	var f *Fault
	switch {
	case errors.As(err, &f):
		return f
	case errors.Is(err, ErrDeclined):
		return &Fault{Code: FaultRequest}
	case errors.Is(err, ErrShort):
		return &Fault{Code: FaultAnswer}
	}
	return err
}

// ErrorCode is the API error code of a provider's failure.
func (f *Fault) ErrorCode() string { return f.Code }

// HTTPStatus: the fault is the provider's or the set-up's, not the server's.
func (f *Fault) HTTPStatus() int {
	switch f.Code {
	case FaultUnreachable, FaultBusy, FaultAnswer:
		return 502
	}
	return 409
}

const (
	callTimeout = 10 * time.Minute
	maxAnswer   = 4 << 20
	// claudeURL is where Claude answers; ClaudeVersion is the one this code was
	// written for.
	claudeURL     = "https://api.anthropic.com"
	ClaudeVersion = "2026-10-21"
	claudeTokens  = 16000
	// Where a request a model declines goes to another, by Anthropic's own rules.
	claudeFallback = "server-side-fallback-2026-07-01"
)

// Object cuts the JSON object out of an answer: a model of the house may think aloud or
// fence it.
func Object(text string, into any) error {
	if i := strings.LastIndex(text, "</think>"); i >= 0 {
		text = text[i+len("</think>"):]
	}
	from, to := strings.IndexByte(text, '{'), strings.LastIndexByte(text, '}')
	if from < 0 || to < from || json.Unmarshal([]byte(text[from:to+1]), into) != nil {
		return &Fault{Code: FaultAnswer, Again: true}
	}
	return nil
}

// caller sends JSON to one address.
type caller struct {
	http *outbound.Client
	base string
	head http.Header
}

func (c caller) get(ctx context.Context, path string) (outbound.Response, error) {
	res, err := c.http.Get(ctx, c.base+path, c.head)
	return c.judge(ctx, res, err)
}

func (c caller) post(ctx context.Context, path string, body, into any) (outbound.Response, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return outbound.Response{}, err
	}
	res, err := c.http.Post(ctx, c.base+path, c.head, b)
	if res, err = c.judge(ctx, res, err); err != nil {
		return res, err
	}
	if json.Unmarshal(res.Body, into) != nil {
		return res, &Fault{Code: FaultAnswer, Status: res.Status, Again: true}
	}
	return res, nil
}

// judge turns a failure into a code. The provider's words stay here.
func (c caller) judge(ctx context.Context, res outbound.Response, err error) (outbound.Response, error) {
	switch {
	case ctx.Err() != nil:
		return res, ctx.Err()
	case errors.Is(err, outbound.ErrTooLarge):
		return res, &Fault{Code: FaultAnswer, Again: true}
	case err != nil:
		return res, &Fault{Code: FaultUnreachable, Again: true}
	case res.Status >= 200 && res.Status < 300:
		return res, nil
	}
	said := strings.ToLower(string(res.Body))
	f := &Fault{Code: FaultRequest, Status: res.Status}
	switch {
	case strings.Contains(said, "credit balance") || strings.Contains(said, "insufficient_quota") || res.Status == http.StatusPaymentRequired:
		f.Code = FaultCredit
	case res.Status == http.StatusUnauthorized || res.Status == http.StatusForbidden:
		f.Code = FaultKey
	case res.Status == http.StatusNotFound:
		f.Code = FaultModel
	case res.Status == http.StatusTooManyRequests || res.Status >= 500:
		f.Code, f.Again = FaultBusy, true
	}
	return res, f
}

/* ---------- Claude ---------- */

// Claude is a model of Anthropic.
type Claude struct {
	caller
	model string
}

// NewClaude speaks to Anthropic's API.
func NewClaude(key, model string) Claude {
	return Claude{model: model, caller: caller{base: claudeURL,
		http: outbound.New(outbound.Options{Hosts: []string{"api.anthropic.com"}, Timeout: callTimeout, MaxBody: maxAnswer, NoRedirects: true}),
		head: http.Header{"X-Api-Key": {key}, "Anthropic-Version": {ClaudeVersion}, "Content-Type": {"application/json"}}}}
}

// Through sends the same requests elsewhere: a test's server.
func (c Claude) Through(base string, client *outbound.Client) Claude {
	c.base, c.http = base, client
	return c
}

// Check asks for the model's description.
func (c Claude) Check(ctx context.Context) error {
	_, err := c.get(ctx, "/v1/models/"+url.PathEscape(c.model))
	return err
}

// falls says the model's requests may be taken by another when it declines.
func (c Claude) falls() bool {
	for _, p := range []string{"claude-opus-5", "claude-sonnet-5-5", "claude-sonnet-5-6", "claude-fable-5"} {
		if strings.HasPrefix(c.model, p) {
			return true
		}
	}
	return false
}

// Ask is one call to the Messages API.
func (c Claude) Ask(ctx context.Context, q Question) (string, Usage, error) {
	type block map[string]any
	content := make([]block, 0, len(q.Parts))
	for _, p := range q.Parts {
		if p.JPEG == nil {
			content = append(content, block{"type": "text", "text": p.Text})
			continue
		}
		content = append(content, block{"type": "image", "source": block{"type": "base64", "media_type": "image/jpeg", "data": base64.StdEncoding.EncodeToString(p.JPEG)}})
	}
	output := map[string]any{"format": map[string]any{"type": "json_schema", "schema": q.Schema}}
	if q.Effort != "" && !strings.HasPrefix(c.model, "claude-haiku-4") && !strings.HasPrefix(c.model, "claude-sonnet-4-5") {
		output["effort"] = q.Effort
	}
	body := map[string]any{"model": c.model, "max_tokens": claudeTokens, "system": q.System, "output_config": output,
		"messages": []block{{"role": "user", "content": content}}}
	if c.falls() {
		body["fallbacks"] = "default"
		c.head = c.head.Clone()
		c.head.Set("Anthropic-Beta", claudeFallback)
	}
	var out struct {
		StopReason string `json:"stop_reason"`
		Content    []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
		Usage struct {
			Input  int64 `json:"input_tokens"`
			Output int64 `json:"output_tokens"`
		} `json:"usage"`
	}
	if _, err := c.post(ctx, "/v1/messages", body, &out); err != nil {
		return "", Usage{}, err
	}
	use := Usage{Input: out.Usage.Input, Output: out.Usage.Output}
	switch out.StopReason {
	case "refusal":
		return "", use, ErrDeclined
	case "max_tokens", "model_context_window_exceeded", "schema_enforcement_failed":
		return "", use, ErrShort
	}
	var text strings.Builder
	for _, b := range out.Content {
		if b.Type == "text" {
			text.WriteString(b.Text)
		}
	}
	return text.String(), use, nil
}

/* ---------- OpenAI, and what speaks as it does ---------- */

// OpenAI is a model behind the Chat Completions API.
type OpenAI struct {
	caller
	model string
}

// NewOpenAI speaks to base ("https://api.openai.com/v1", "http://192.168.1.20:11434/v1").
func NewOpenAI(base *url.URL, key, model string) OpenAI {
	head := http.Header{"Content-Type": {"application/json"}}
	if key != "" {
		head.Set("Authorization", "Bearer "+key)
	}
	home := AtHome(base.Hostname())
	return OpenAI{model: model, caller: caller{base: strings.TrimRight(base.String(), "/"), head: head,
		http: outbound.New(outbound.Options{Hosts: []string{base.Hostname()}, LocalNetwork: home, OnlyLocal: home, AllowHTTP: home,
			Timeout: callTimeout, MaxBody: maxAnswer, NoRedirects: true})}}
}

// Check lists the models: every one of these servers does. A name it does not
// list is refused, but a server that lists none is taken at its word.
func (o OpenAI) Check(ctx context.Context) error {
	res, err := o.get(ctx, "/models")
	if err != nil {
		var f *Fault
		if errors.As(err, &f) && f.Status == http.StatusNotFound {
			return &Fault{Code: FaultUnreachable, Status: f.Status} // not such a server, or not its address
		}
		return err
	}
	var list struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if json.Unmarshal(res.Body, &list) != nil {
		return &Fault{Code: FaultUnreachable, Status: res.Status}
	}
	for _, m := range list.Data {
		if m.ID == o.model || m.ID == o.model+":latest" {
			return nil
		}
	}
	if len(list.Data) > 0 {
		return &Fault{Code: FaultModel}
	}
	return nil
}

// Ask is one call to Chat Completions.
func (o OpenAI) Ask(ctx context.Context, q Question) (string, Usage, error) {
	type part map[string]any
	content := make([]part, 0, len(q.Parts))
	pictures := false
	for _, p := range q.Parts {
		if p.JPEG == nil {
			content = append(content, part{"type": "text", "text": p.Text})
			continue
		}
		pictures = true
		content = append(content, part{"type": "image_url", "image_url": part{"url": "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(p.JPEG)}})
	}
	var user any = content
	if !pictures { // a single text: some small servers take nothing else
		var b strings.Builder
		for _, p := range q.Parts {
			b.WriteString(p.Text + "\n\n")
		}
		user = b.String()
	}
	body := map[string]any{"model": o.model,
		"messages": []part{{"role": "system", "content": q.System + "\n\nAnswer with one JSON object of this form: " + q.Shape}, {"role": "user", "content": user}},
		"response_format": map[string]any{"type": "json_schema",
			"json_schema": map[string]any{"name": q.Name, "strict": true, "schema": q.Schema}}}
	if q.Reasoning != "" && strings.HasPrefix(o.model, "gpt-6") {
		body["reasoning_effort"] = q.Reasoning
	}
	var out struct {
		Choices []struct {
			FinishReason string `json:"finish_reason"`
			Message      struct {
				Content string `json:"content"`
				Refusal string `json:"refusal"`
			} `json:"message"`
		} `json:"choices"`
		Usage struct {
			Input  int64 `json:"prompt_tokens"`
			Output int64 `json:"completion_tokens"`
		} `json:"usage"`
	}
	_, err := o.post(ctx, "/chat/completions", body, &out)
	var f *Fault
	if errors.As(err, &f) && f.Code == FaultRequest && (f.Status == http.StatusBadRequest || f.Status == http.StatusUnprocessableEntity) {
		// A server that does not know answer schemas: the words ask for the same.
		delete(body, "response_format")
		delete(body, "reasoning_effort")
		_, err = o.post(ctx, "/chat/completions", body, &out)
	}
	if err != nil {
		return "", Usage{}, err
	}
	use := Usage{Input: out.Usage.Input, Output: out.Usage.Output}
	if len(out.Choices) == 0 {
		return "", use, &Fault{Code: FaultAnswer, Again: true}
	}
	switch c := out.Choices[0]; {
	case c.Message.Refusal != "" || c.FinishReason == "content_filter":
		return "", use, ErrDeclined
	case c.FinishReason == "length":
		return "", use, ErrShort
	default:
		return c.Message.Content, use, nil
	}
}
