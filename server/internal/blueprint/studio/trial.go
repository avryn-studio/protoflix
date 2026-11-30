package studio

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/blueprint/engine"
	"protoflix/server/internal/modules/protocol"
	"protoflix/server/internal/platform/outbound"
	"protoflix/server/internal/surfaces"
)

// TrialRequest runs one event of a draft with sample inputs.
type TrialRequest struct {
	Manifest json.RawMessage `json:"manifest"`
	Graph    json.RawMessage `json:"graph"`
	// Event is "surface_render", "surface_action", "check", "settings_changed",
	// "timer" or "search"; Node names a timer's card.
	Event      string            `json:"event"`
	Node       string            `json:"node,omitempty"`
	Surface    string            `json:"surface,omitempty"`
	Action     string            `json:"action,omitempty"`
	Params     map[string]string `json:"params,omitempty"`
	Values     map[string]any    `json:"values,omitempty"`
	ItemID     string            `json:"item_id,omitempty"`
	PositionMS int64             `json:"position_ms,omitempty"`
	Locale     string            `json:"locale,omitempty"`
	Audience   string            `json:"audience,omitempty"`
	Settings   map[string]any    `json:"settings,omitempty"`
	// Query is the text of a search (event "search").
	Query string `json:"query,omitempty"`
	// Inputs are the fields of another role's request (event "transfer_add",
	// "debrid_unlock"…), by the event's output names.
	Inputs map[string]string `json:"inputs,omitempty"`
}

// TrialResult is what happened, card by card.
type TrialResult struct {
	Result     any              `json:"result,omitempty"`
	Error      string           `json:"error,omitempty"`
	Steps      []TraceStep      `json:"steps"`
	Truncated  bool             `json:"truncated,omitempty"`
	Logs       []LogLine        `json:"logs"`
	Requests   []RequestLine    `json:"requests"`
	DurationMS int64            `json:"duration_ms"`
	Check      *blueprint.Error `json:"check_error,omitempty"`
	// Preview is the answer as the clients receive it; PreviewError, why the
	// server would refuse it.
	Preview      any    `json:"preview,omitempty"`
	PreviewError string `json:"preview_error,omitempty"`
}

// TraceStep is one card run or computed, with its outputs as the editor shows them.
type TraceStep struct {
	Function string         `json:"function,omitempty"`
	Node     string         `json:"node"`
	Card     string         `json:"card"`
	Outputs  map[string]any `json:"outputs,omitempty"`
	Error    string         `json:"error,omitempty"`
}

// LogLine is a line the graph wrote.
type LogLine struct {
	Level   string `json:"level"`
	Message string `json:"message"`
}

// RequestLine is a request the graph made: where, never its query, which may hold
// what a person typed.
type RequestLine struct {
	Method string `json:"method"`
	Host   string `json:"host"`
	Path   string `json:"path"`
	Status int    `json:"status,omitempty"`
	Error  string `json:"error,omitempty"`
}

const (
	maxSteps   = 2000
	maxPreview = 500
	maxItems   = 50
	// trialSubject stands for the person trying: a pseudonym like the server's.
	trialSubject = "studio-trial-person"
)

// preview writes a value for the editor: short, and never a secret.
func preview(v any, depth int) any {
	if depth > 4 {
		return "…"
	}
	switch x := v.(type) {
	case blueprint.SecretValue:
		return "••••"
	case string:
		if len(x) > maxPreview {
			cut := x[:maxPreview]
			for !utf8.ValidString(cut) {
				cut = cut[:len(cut)-1]
			}
			return cut + "…"
		}
		return x
	case blueprint.I18n:
		return map[string]string(x)
	case time.Time:
		return x.UTC().Format(time.RFC3339)
	case blueprint.ItemID:
		return string(x)
	case blueprint.JSONValue:
		return preview(blueprint.FromJSON(x.V), depth)
	case blueprint.List:
		out := []any{}
		for i, e := range x {
			if i == maxItems {
				out = append(out, "…")
				break
			}
			out = append(out, preview(e, depth+1))
		}
		return out
	case blueprint.Rec:
		out := map[string]any{}
		for k, e := range x {
			out[k] = preview(e, depth+1)
		}
		return out
	case blueprint.BlockList:
		out := []any{}
		for i, b := range x {
			if i == maxItems {
				out = append(out, "…")
				break
			}
			out = append(out, b)
		}
		return out
	}
	return v
}

// host lets a trial reach what its graph declares, and nothing else, as the
// broker does for an installed module.
// trialSecrets seals what a draft keeps secret: lost when the server stops.
var trialSecrets = engine.NewLocalSealer()

type host struct {
	*engine.LocalSealer
	hosts      *outbound.Client // the hosts written in the graph
	configured string           // the setting's addresses
	settings   map[string]any

	mu       sync.Mutex
	logs     []LogLine
	requests []RequestLine
}

var refusedHeaders = []string{"Host", "Connection", "Content-Length", "Transfer-Encoding", "Upgrade", "Te", "Trailer"}

func addressKey(u *url.URL) string {
	scheme, port := strings.ToLower(u.Scheme), u.Port()
	switch {
	case scheme != "http" && scheme != "https":
		return ""
	case port == "" && scheme == "http":
		port = "80"
	case port == "":
		port = "443"
	}
	return scheme + "://" + net.JoinHostPort(strings.ToLower(u.Hostname()), port)
}

func (h *host) Fetch(ctx context.Context, method, rawURL string, headers map[string][]string, body []byte) (engine.Response, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return engine.Response{}, errors.New("bad address")
	}
	line := RequestLine{Method: method, Host: u.Host, Path: u.Path}
	resp, err := h.fetch(ctx, method, u, headers, body)
	if err != nil {
		line.Error = err.Error()
	} else {
		line.Status = resp.Status
	}
	h.mu.Lock()
	h.requests = append(h.requests, line)
	h.mu.Unlock()
	return resp, err
}

func (h *host) fetch(ctx context.Context, method string, u *url.URL, headers map[string][]string, body []byte) (engine.Response, error) {
	client := h.hosts
	if h.configured != "" {
		text, _ := h.settings[h.configured].(string)
		var keys, names []string
		for _, f := range strings.Fields(text) {
			if a, err := url.Parse(f); err == nil && a.Host != "" && addressKey(a) != "" {
				keys = append(keys, addressKey(a))
				names = append(names, strings.ToLower(a.Host))
			}
		}
		if slices.Contains(keys, addressKey(u)) {
			// The administrator typed this address in his own trial: his local
			// network, yes; cloud metadata and this server's ports, never.
			client = outbound.New(outbound.Options{Hosts: names, LocalNetwork: true, AllowHTTP: true, NoRedirects: true,
				Timeout: 30 * time.Second, MaxBody: protocol.MaxFetchBody, UserAgent: "ProtoFlix-studio"})
		}
	}
	if client == nil {
		return engine.Response{}, errors.New("host_refused")
	}
	if client == h.hosts && u.Port() != "" && u.Port() != "443" {
		return engine.Response{}, errors.New("host_refused")
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(body))
	if err != nil {
		return engine.Response{}, errors.New("bad_request")
	}
	for k, vs := range headers {
		canon := http.CanonicalHeaderKey(k)
		if slices.Contains(refusedHeaders, canon) || strings.HasPrefix(canon, "Proxy-") {
			return engine.Response{}, errors.New("bad_request")
		}
		for _, v := range vs {
			req.Header.Add(canon, v)
		}
	}
	resp, err := client.Do(ctx, req)
	if err != nil {
		if errors.Is(err, outbound.ErrHostNotAllowed) || errors.Is(err, outbound.ErrPrivateAddress) {
			return engine.Response{}, errors.New("host_refused")
		}
		return engine.Response{}, errors.New("unavailable")
	}
	defer resp.Body.Close()
	b, err := io.ReadAll(io.LimitReader(resp.Body, protocol.MaxFetchBody+1))
	if err != nil || len(b) > protocol.MaxFetchBody {
		return engine.Response{}, errors.New("too_large")
	}
	return engine.Response{Status: resp.StatusCode, Headers: resp.Header, Body: b}, nil
}

func (h *host) Log(level, message string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.logs) < 200 {
		h.logs = append(h.logs, LogLine{Level: level, Message: protocol.Text(message)})
	}
}

// Trial runs one event of a draft. dir keeps what the trials of this draft keep,
// so that an action and the page after it see the same values.
// Where a trial finds and shows a draft's images.
type Files struct {
	Dir      string                   // the draft's folder, "" for none
	AssetURL func(name string) string // the path an image is served at
}

func Trial(ctx context.Context, req TrialRequest, dir string, files Files) (TrialResult, error) {
	res := TrialResult{Steps: []TraceStep{}, Logs: []LogLine{}, Requests: []RequestLine{}}
	d, err := definition(req.Manifest)
	if err != nil {
		return res, invalid("manifest: %v", err)
	}
	g, err := blueprint.ParseBytes(req.Graph)
	if err != nil {
		return res, invalid("%v", err)
	}
	prog, err := blueprint.Check(g, d.BlueprintEnv(files.Dir))
	if err != nil {
		var be *blueprint.Error
		if errors.As(err, &be) {
			res.Check = be
			return res, nil
		}
		return res, err
	}
	h := &host{LocalSealer: trialSecrets, settings: req.Settings, configured: prog.Analysis.ConfiguredSetting}
	if len(prog.Analysis.Hosts) > 0 {
		h.hosts = outbound.New(outbound.Options{Hosts: prog.Analysis.Hosts, Timeout: 30 * time.Second, MaxBody: protocol.MaxFetchBody,
			UserAgent: "ProtoFlix-studio"})
	}
	var mu sync.Mutex
	trace := func(s engine.Step) {
		mu.Lock()
		defer mu.Unlock()
		if len(res.Steps) >= maxSteps {
			res.Truncated = true
			return
		}
		t := TraceStep{Function: s.Function, Node: s.Node, Card: s.Card}
		if len(s.Outputs) > 0 {
			t.Outputs = map[string]any{}
			for k, v := range s.Outputs {
				t.Outputs[k] = preview(v, 0)
			}
		}
		if s.Err != nil {
			t.Error = s.Err.Error()
		}
		res.Steps = append(res.Steps, t)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return res, err
	}
	e := engine.New(prog, engine.Options{Host: h, Dir: dir, Trace: trace})
	start := time.Now()
	locale := req.Locale
	if locale == "" {
		locale = "fr"
	}
	audience := req.Audience
	if audience == "" {
		audience = "admin"
	}
	sr := protocol.SurfaceRequest{Surface: req.Surface, Params: req.Params, Context: protocol.SurfaceContext{ItemID: req.ItemID,
		PositionMS: req.PositionMS}, Locale: locale, Audience: audience, Subject: trialSubject}
	var out any
	switch req.Event {
	case "settings_changed":
		err = e.Configure(ctx, req.Settings)
	case "check":
		e.SetSettings(req.Settings)
		c := e.Check(ctx)
		out = c
	case "surface_render":
		e.SetSettings(req.Settings)
		out, err = e.Render(ctx, sr)
	case "surface_action":
		e.SetSettings(req.Settings)
		out, err = e.Action(ctx, protocol.SurfaceActionRequest{SurfaceRequest: sr, Action: req.Action, Values: req.Values})
	case "search":
		e.SetSettings(req.Settings)
		out, err = e.Search(ctx, req.Query)
	case "timer":
		e.SetSettings(req.Settings)
		var ev *blueprint.CNode
		for _, n := range prog.Events("event.timer") {
			if n.ID == req.Node {
				ev = n
			}
		}
		if ev == nil {
			return res, invalid("no timer %q", req.Node)
		}
		out, err = e.RunEvent(ctx, ev)
	default:
		method, ok := blueprint.MethodOfEvent("event." + req.Event)
		if !ok {
			return res, invalid("unknown event %q", req.Event)
		}
		e.SetSettings(req.Settings)
		// Typed as the event's outputs: a number, a list written with commas.
		fields := map[string]any{}
		if evs := prog.Events("event." + req.Event); len(evs) > 0 {
			for _, p := range evs[0].Outs {
				v := req.Inputs[p.Name]
				switch {
				case p.Type == blueprint.Number:
					n, _ := strconv.ParseFloat(strings.TrimSpace(v), 64)
					fields[p.Name] = n
				case p.Type == blueprint.Bool:
					fields[p.Name] = slices.Contains([]string{"true", "1", "oui", "yes"}, strings.ToLower(strings.TrimSpace(v)))
				case p.Type.IsList():
					list := []string{}
					for _, x := range strings.Split(v, ",") {
						if x = strings.TrimSpace(x); x != "" {
							list = append(list, x)
						}
					}
					fields[p.Name] = list
				default:
					fields[p.Name] = v
				}
			}
		}
		params, _ := json.Marshal(fields)
		out, err = e.Call(ctx, method, params)
	}
	res.DurationMS = time.Since(start).Milliseconds()
	if err != nil {
		res.Error = err.Error()
	} else if out != nil {
		res.Result = out
		// What the clients would receive: checked as the registry checks any module.
		if req.Event == "surface_render" || req.Event == "surface_action" {
			if raw, err := json.Marshal(out); err == nil {
				if p, err := surfaces.Preview(d.ID, raw, req.Event == "surface_action", files.AssetURL, nil); err != nil {
					res.PreviewError = err.Error()
				} else {
					res.Preview = p
				}
			}
		}
	}
	h.mu.Lock()
	res.Logs, res.Requests = h.logs, h.requests
	h.mu.Unlock()
	if res.Logs == nil {
		res.Logs = []LogLine{}
	}
	if res.Requests == nil {
		res.Requests = []RequestLine{}
	}
	return res, nil
}
