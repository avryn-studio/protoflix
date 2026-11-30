// Package engine runs a described module's graph (ADR 0038): one event at a time
// per thread, within a budget of cards, time, memory and requests. It has no
// access of its own: the network, the log and the clock come from its Host, and
// what it keeps goes in one folder. The official engine program
// (server/modules/blueprint) gives it the module's channel; the tests give it fakes.
package engine

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/blueprint"
	"protoflix/server/internal/modules/protocol"
)

// Limits of one run. A run over one of them stops at once, and none of what it
// would have kept is written.
type Limits struct {
	Steps    int           // cards run or computed
	Alloc    int64         // bytes of values made, roughly
	Requests int           // HTTP requests
	Text     int           // bytes of one text
	List     int           // elements of one list
	Render   time.Duration // a surface or an action
	Check    time.Duration // the check, a change of settings
	Timer    time.Duration // a timer's run
	Search   time.Duration // a search (a role)
	Role     time.Duration // another role's request
}

// DefaultLimits are those of ADR 0038.
var DefaultLimits = Limits{Steps: 10000, Alloc: 32 << 20, Requests: 20, Text: 4 << 20, List: 10000,
	Render: 1800 * time.Millisecond, Check: 8 * time.Second, Timer: 30 * time.Second, Search: 45 * time.Second, Role: 60 * time.Second}

// Host is what the engine may ask of the outside.
type Host interface {
	// Fetch makes a request through the server, which checks the host again.
	Fetch(ctx context.Context, method, url string, headers map[string][]string, body []byte) (Response, error)
	// Log writes a line for the administrator.
	Log(level, message string)
}

// Sealer is a host that seals the secrets a module keeps (its variables of scope
// "module" of type secret): only the server holds the key, so the module's
// data folder never holds them in clear. A host without it keeps no secret.
type Sealer interface {
	Seal(ctx context.Context, plaintext []byte) ([]byte, error)
	Open(ctx context.Context, sealed []byte) ([]byte, error)
}

// Response is what a host answered.
type Response struct {
	Status  int
	Headers map[string][]string
	Body    []byte
}

// Options of an engine.
type Options struct {
	Host Host
	// Dir is where the module's values are kept: its data folder.
	Dir    string
	Now    func() time.Time
	Limits Limits
	// Quota of what is kept, per person and for the module.
	SubjectBytes, ModuleBytes int
	// Trace, when set, is told each card run or computed, in order: the editor's
	// step by step. Values are as the engine holds them; secrets stay SecretValue.
	Trace func(Step)
}

// Engine runs one program.
type Engine struct {
	prog  *blueprint.Program
	o     Options
	store *store

	mu       sync.Mutex
	settings map[string]any
	// session holds the variables of scope "session": in memory, lost at stop.
	session map[string]any
}

// New prepares a program.
func New(prog *blueprint.Program, o Options) *Engine {
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Limits == (Limits{}) {
		o.Limits = DefaultLimits
	}
	if o.SubjectBytes == 0 {
		o.SubjectBytes = 1 << 20
	}
	if o.ModuleBytes == 0 {
		o.ModuleBytes = 4 << 20
	}
	return &Engine{prog: prog, o: o, store: newStore(o.Dir, o.SubjectBytes, o.ModuleBytes), settings: map[string]any{}}
}

// Configure takes new settings, then runs the settings event if there is one.
func (e *Engine) Configure(ctx context.Context, settings map[string]any) error {
	e.mu.Lock()
	e.settings = settings
	e.mu.Unlock()
	for _, ev := range e.prog.Events("event.settings_changed") {
		if _, err := e.run(ctx, ev, nil, e.o.Limits.Check); err != nil {
			return err
		}
	}
	return nil
}

func (e *Engine) setting(key string) (any, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	v, ok := e.settings[key]
	return v, ok
}

// Render answers surface.render.
func (e *Engine) Render(ctx context.Context, r protocol.SurfaceRequest) (map[string]any, error) {
	for _, ev := range e.prog.Events("event.surface_render") {
		if ev.Cfg.Str("surface") == r.Surface {
			return e.run(ctx, ev, &request{SurfaceRequest: r}, e.o.Limits.Render)
		}
	}
	return nil, protocol.Errorf(protocol.CodeBadRequest, "no surface %s", r.Surface)
}

// Action answers surface.action.
func (e *Engine) Action(ctx context.Context, r protocol.SurfaceActionRequest) (map[string]any, error) {
	for _, ev := range e.prog.Events("event.surface_action") {
		if ev.Cfg.Str("surface") == r.Surface && ev.Cfg.Str("action") == r.Action {
			return e.run(ctx, ev, &request{SurfaceRequest: r.SurfaceRequest, values: r.Values}, e.o.Limits.Render)
		}
	}
	return nil, protocol.Errorf(protocol.CodeBadRequest, "no action %s on %s", r.Action, r.Surface)
}

// Check answers module.check.
func (e *Engine) Check(ctx context.Context) protocol.CheckResult {
	evs := e.prog.Events("event.check")
	if len(evs) == 0 {
		return protocol.CheckResult{State: protocol.CheckOK}
	}
	out, err := e.run(ctx, evs[0], nil, e.o.Limits.Check)
	if err != nil {
		return protocol.CheckResult{State: protocol.CheckError, Message: err.Error()}
	}
	state, _ := out["state"].(string)
	msg, _ := out["message"].(string)
	return protocol.CheckResult{State: state, Message: msg}
}

// Search answers search.query (indexsearch).
func (e *Engine) Search(ctx context.Context, query string) (map[string]any, error) {
	b, _ := json.Marshal(map[string]string{"query": query})
	return e.Call(ctx, "search.query", b)
}

// Call answers a request of the server that a role brings (blueprint.EventOfMethod):
// its fields are the event's outputs, a secret staying a secret. A search has 45 s,
// the others 60 s, as the server waits; all have more steps than a screen.
func (e *Engine) Call(ctx context.Context, method string, params json.RawMessage) (map[string]any, error) {
	kind, ok := blueprint.EventOfMethod(method)
	if !ok {
		return nil, protocol.Errorf(protocol.CodeUnknown, "no method %s", method)
	}
	evs := e.prog.Events(kind)
	if len(evs) == 0 {
		return nil, protocol.Errorf(protocol.CodeUnknown, "this module does not answer %s", method)
	}
	var fields map[string]any
	if err := json.Unmarshal(params, &fields); err != nil {
		return nil, protocol.Errorf(protocol.CodeBadRequest, "%s", method)
	}
	ev := evs[0]
	inputs := map[string]any{}
	for _, p := range ev.Outs {
		switch {
		case p.Type == blueprint.Number:
			n, _ := fields[p.Name].(float64)
			inputs[p.Name] = n
		case p.Type == blueprint.Bool:
			b, _ := fields[p.Name].(bool)
			inputs[p.Name] = b
		case p.Type.IsList():
			l := blueprint.List{}
			raw, _ := fields[p.Name].([]any)
			for _, x := range raw {
				if s, ok := x.(string); ok && len(s) <= maxRoleField && len(l) < 64 {
					l = append(l, s)
				}
			}
			inputs[p.Name] = l
		default:
			s, _ := fields[p.Name].(string)
			if len(s) > maxRoleField {
				return nil, protocol.Errorf(protocol.CodeBadRequest, "%s: %s is too long", method, p.Name)
			}
			if p.Type == blueprint.Secret {
				inputs[p.Name] = blueprint.NewSecret(s)
			} else {
				inputs[p.Name] = s
			}
		}
	}
	limit := e.o.Limits.Role
	if kind == "event.search" {
		limit = e.o.Limits.Search
	}
	return e.run(ctx, ev, &request{inputs: inputs, role: blueprint.RoleOfEvent(kind)}, limit)
}

// maxRoleField bounds a field of a request (a magnet, a link, a token).
const maxRoleField = 16 << 10

// RunTimers runs each timer at its interval until ctx ends.
func (e *Engine) RunTimers(ctx context.Context) {
	var wg sync.WaitGroup
	for _, ev := range e.prog.Events("event.timer") {
		wg.Add(1)
		go func() {
			defer wg.Done()
			t := time.NewTicker(time.Duration(ev.Cfg.Int("every_min")) * time.Minute)
			defer t.Stop()
			for {
				select {
				case <-ctx.Done():
					return
				case <-t.C:
					_, _ = e.RunEvent(ctx, ev)
				}
			}
		}()
	}
	wg.Wait()
}

// RunEvent runs a timer's thread once (tests, and the timers).
func (e *Engine) RunEvent(ctx context.Context, ev *blueprint.CNode) (map[string]any, error) {
	return e.run(ctx, ev, nil, e.o.Limits.Timer)
}

// request is what a surface event gives.
type request struct {
	protocol.SurfaceRequest
	values map[string]any
	// inputs are a role's request fields, by the event's output names; role names it.
	inputs map[string]any
	role   string
}

// Error is a run that failed: where, and why.
type Error struct {
	Node   string `json:"node,omitempty"`
	Card   string `json:"card,omitempty"`
	Budget bool   `json:"budget,omitempty"` // over a limit: not caught by “try”
	Msg    string `json:"message"`
}

func (e *Error) Error() string {
	if e.Node == "" {
		return e.Msg
	}
	return fmt.Sprintf("%s (%s): %s", e.Node, e.Card, e.Msg)
}

var (
	errStop   = errors.New("stop")   // an answer was given
	errReturn = errors.New("return") // a function returned
)

func (e *Engine) run(ctx context.Context, ev *blueprint.CNode, req *request, limit time.Duration) (map[string]any, error) {
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	r := &run{e: e, ctx: ctx, lim: e.o.Limits, req: req, vars: map[string]any{}, now: e.o.Now().UTC()}
	if req != nil && req.role != "" {
		r.lim.Steps *= 5
	}
	if req != nil {
		r.locale = req.Locale
		r.subject = req.Subject
	}
	defer r.release()
	fr := &frame{unit: e.prog.Main, outs: map[*blueprint.CNode][]any{}}
	fr.outs[ev] = r.eventOutputs(ev)
	err := r.chain(fr, ev.Next[0])
	if err != nil && !errors.Is(err, errStop) {
		var re *Error
		if !errors.As(err, &re) {
			re = &Error{Msg: err.Error()}
		}
		e.o.Host.Log("warn", fmt.Sprintf("%s: %s", ev.ID, re.Error()))
		return nil, protocol.Errorf(protocol.CodeUnavailable, "%s", protocol.Text(re.Error()))
	}
	if err := r.commit(); err != nil {
		e.o.Host.Log("warn", fmt.Sprintf("%s: %v", ev.ID, err))
		return nil, protocol.Errorf(protocol.CodeUnavailable, "%v", err)
	}
	// A refusal goes back as the role's own error, which the server reads by its code.
	if r.result != nil && r.result["type"] == "refusal" {
		code := protocol.CodeUnavailable
		if req != nil {
			if c := blueprint.RefusalCodes[req.role][textOf(r.result["kind"])]; c != "" {
				code = c
			}
		}
		pe := protocol.Errorf(code, "%s", protocol.Text(textOf(r.result["message"])))
		if k := textOf(r.result["kind"]); blueprint.RefusalReasons[k] {
			pe.Reason = k
			if s, ok := r.result["retry_after"].(float64); ok && s > 0 {
				pe.RetryAfter = int(min(s, 2*86400))
			}
		}
		return nil, pe
	}
	if r.result == nil && blueprint.RoleOfEvent(ev.Card.Kind) != "" {
		return nil, protocol.Errorf(protocol.CodeUnavailable, "%s ended without an answer", ev.ID)
	}
	if r.result == nil {
		switch ev.Card.Kind {
		case "event.surface_render", "event.surface_action", "event.search":
			return nil, protocol.Errorf(protocol.CodeUnavailable, "%s ended without an answer", ev.ID)
		case "event.check":
			return map[string]any{"state": protocol.CheckOK}, nil
		}
	}
	return r.result, nil
}

func (r *run) eventOutputs(ev *blueprint.CNode) []any {
	outs := make([]any, len(ev.Outs))
	if r.req == nil {
		return outs
	}
	params := blueprint.Rec{}
	for k, v := range r.req.Params {
		params[k] = v
	}
	values := blueprint.Rec{}
	for k, v := range r.req.values {
		values[k] = blueprint.FromJSON(v)
	}
	for i, p := range ev.Outs {
		switch p.Name {
		case "params":
			outs[i] = params
		case "item":
			outs[i] = blueprint.ItemID(r.req.Context.ItemID)
		case "position_ms":
			outs[i] = float64(r.req.Context.PositionMS)
		default:
			if v, ok := r.req.inputs[p.Name]; ok {
				outs[i] = v
			}
		case "locale":
			outs[i] = r.req.Locale
		case "audience":
			outs[i] = r.req.Audience
		case "values":
			outs[i] = values
		}
	}
	return outs
}

// run is one thread, from its event to its answer.
type run struct {
	e       *Engine
	ctx     context.Context
	lim     Limits
	req     *request
	locale  string
	subject string
	now     time.Time

	steps    int
	alloc    int64
	requests int
	depth    int
	vars     map[string]any // run variables, and those kept once read
	tx       *txn
	result   map[string]any
}

// frame is the main graph's run, or one call of a function.
type frame struct {
	unit     *blueprint.Unit
	outs     map[*blueprint.CNode][]any
	ret      []any
	returned bool
}

func budget(format string, a ...any) error {
	return &Error{Budget: true, Msg: fmt.Sprintf(format, a...)}
}

func fail(n *blueprint.CNode, format string, a ...any) error {
	return &Error{Node: n.ID, Card: n.Card.Kind, Msg: fmt.Sprintf(format, a...)}
}

// step counts a card against the budget, and the time.
func (r *run) step(n *blueprint.CNode) error {
	r.steps++
	if r.steps > r.lim.Steps {
		return budget("more than %d cards run: the graph does too much at once", r.lim.Steps)
	}
	if r.steps%32 == 0 || n.Card.Family == blueprint.FamilyNetwork {
		if err := r.ctx.Err(); err != nil {
			return budget("out of time")
		}
	}
	return nil
}

// account counts a value made against the memory budget.
func (r *run) account(n *blueprint.CNode, v any) error {
	var size int64
	switch x := v.(type) {
	case string:
		if len(x) > r.lim.Text {
			return budget("a text of more than %d bytes, at %s", r.lim.Text, n.ID)
		}
		size = int64(len(x))
	case blueprint.List:
		if len(x) > r.lim.List {
			return budget("a list of more than %d elements, at %s", r.lim.List, n.ID)
		}
		// What the list holds, not only its length: the same long text held many
		// times over counts each time, as it would once written out.
		size = sizeOf(x, r.lim.Alloc-r.alloc+1)
	case blueprint.Rec:
		size = sizeOf(x, r.lim.Alloc-r.alloc+1)
	case blueprint.BlockList:
		size = 64 * int64(len(x))
	default:
		size = 16
	}
	r.alloc += size
	if r.alloc > r.lim.Alloc {
		return budget("more than %d bytes of values made: the graph holds too much", r.lim.Alloc)
	}
	return nil
}

// chain runs cards from n, along the execution links.
func (r *run) chain(fr *frame, n *blueprint.CNode) error {
	for n != nil {
		next, err := r.exec(fr, n)
		if err != nil {
			return err
		}
		n = next
	}
	return nil
}

func next(n *blueprint.CNode, name string) *blueprint.CNode {
	for i, o := range n.ExecOuts {
		if o == name {
			return n.Next[i]
		}
	}
	return nil
}

// caught says whether "try" may catch this error.
func caught(err error) (string, bool) {
	var re *Error
	if errors.Is(err, errStop) || errors.Is(err, errReturn) {
		return "", false
	}
	if errors.As(err, &re) {
		if re.Budget {
			return "", false
		}
		return re.Msg, true
	}
	return err.Error(), true
}

// Step is one card run or computed.
type Step struct {
	Function string // "" for the main graph
	Node     string
	Card     string
	Outputs  map[string]any
	Err      error
}

func (r *run) trace(fr *frame, n *blueprint.CNode, outs []any, err error) {
	if r.e.o.Trace == nil {
		return
	}
	s := Step{Function: fr.unit.Name, Node: n.ID, Card: n.Card.Kind, Err: err}
	if len(outs) > 0 {
		s.Outputs = map[string]any{}
		for i, p := range n.Outs {
			if i < len(outs) {
				s.Outputs[p.Name] = outs[i]
			}
		}
	}
	r.e.o.Trace(s)
}

func (r *run) exec(fr *frame, n *blueprint.CNode) (*blueprint.CNode, error) {
	if strings.HasPrefix(n.Card.Kind, "flow.") && n.Card.Kind != "flow.for_each" {
		r.trace(fr, n, nil, nil)
	}
	next, err := r.execCard(fr, n)
	if err != nil && !errors.Is(err, errStop) && !errors.Is(err, errReturn) {
		var re *Error
		if errors.As(err, &re) && re.Node == n.ID {
			r.trace(fr, n, nil, err)
		}
	} else if !strings.HasPrefix(n.Card.Kind, "flow.") {
		r.trace(fr, n, fr.outs[n], nil)
	}
	return next, err
}

func (r *run) execCard(fr *frame, n *blueprint.CNode) (*blueprint.CNode, error) {
	if err := r.step(n); err != nil {
		return nil, err
	}
	outs := make([]any, len(n.Outs))
	set := func(name string, v any) {
		if i := n.Out(name); i >= 0 {
			outs[i] = v
		}
	}
	switch n.Card.Kind {
	case "flow.sequence":
		for _, nx := range n.Next {
			if err := r.chain(fr, nx); err != nil {
				return nil, err
			}
		}
		return nil, nil
	case "flow.if":
		c, err := r.boolean(fr, n, "condition")
		if err != nil {
			return nil, err
		}
		if c {
			return next(n, "true"), nil
		}
		return next(n, "false"), nil
	case "flow.switch":
		v, err := r.text(fr, n, "value")
		if err != nil {
			return nil, err
		}
		for i, c := range n.Cfg.List("cases") {
			if c == v {
				return n.Next[i], nil
			}
		}
		return next(n, "default"), nil
	case "flow.for_each":
		l, err := r.list(fr, n, "list")
		if err != nil {
			return nil, err
		}
		if len(l) > r.lim.List {
			return nil, budget("a list of more than %d elements", r.lim.List)
		}
		body := next(n, "body")
		for i, it := range l {
			set("item", it)
			set("index", float64(i))
			fr.outs[n] = outs
			r.trace(fr, n, outs, nil)
			outs = append([]any(nil), outs...)
			if err := r.chain(fr, body); err != nil {
				return nil, err
			}
		}
		fr.outs[n] = outs
		return next(n, "done"), nil
	case "flow.try":
		err := r.chain(fr, next(n, "body"))
		if err != nil {
			msg, ok := caught(err)
			if !ok {
				return nil, err
			}
			set("error", protocol.Text(msg))
			fr.outs[n] = outs
			if err := r.chain(fr, next(n, "catch")); err != nil {
				return nil, err
			}
		}
		fr.outs[n] = outs
		return next(n, "then"), nil
	case "flow.wait":
		v, err := r.input(fr, n, 0)
		if err != nil {
			return nil, err
		}
		ms, _ := v.(float64)
		d := time.Duration(min(max(ms, 0), 3000)) * time.Millisecond
		select {
		case <-time.After(d):
		case <-r.ctx.Done():
			return nil, budget("out of time")
		}
		return n.Next[0], nil
	case "flow.fail":
		msg, err := r.text(fr, n, "message")
		if err != nil {
			return nil, err
		}
		return nil, fail(n, "%s", msg)
	case "function.return":
		fr.ret = make([]any, len(n.Ins))
		for i := range n.Ins {
			v, err := r.input(fr, n, i)
			if err != nil {
				return nil, err
			}
			fr.ret[i] = v
		}
		fr.returned = true
		return nil, errReturn
	case "function.call":
		if r.depth >= blueprint.MaxCallDepth {
			return nil, budget("functions nested more than %d deep", blueprint.MaxCallDepth)
		}
		args := make([]any, len(n.Ins))
		for i := range n.Ins {
			v, err := r.input(fr, n, i)
			if err != nil {
				return nil, err
			}
			args[i] = v
		}
		callee := n.Callee
		sub := &frame{unit: callee, outs: map[*blueprint.CNode][]any{callee.Entry: args}}
		r.depth++
		err := r.chain(sub, callee.Entry.Next[0])
		r.depth--
		if err != nil && !errors.Is(err, errReturn) {
			return nil, err
		}
		if !sub.returned && len(callee.Outputs) > 0 {
			return nil, fail(n, "function %s ended without returning", callee.Name)
		}
		if sub.returned {
			copy(outs, sub.ret)
		}
		fr.outs[n] = outs
		return next(n, "then"), nil
	case "var.set":
		v, err := r.input(fr, n, 0)
		if err != nil {
			return nil, err
		}
		if err := r.setVar(n.Var, v); err != nil {
			return nil, fail(n, "%v", err)
		}
		set("value", v)
	case "store.set", "store.delete":
		key, err := r.text(fr, n, "key")
		if err != nil {
			return nil, err
		}
		tx, err := r.txn(n.Cfg.Str("scope"))
		if err != nil {
			return nil, fail(n, "%v", err)
		}
		if n.Card.Kind == "store.delete" {
			tx.delete(n.Cfg.Str("scope"), "k:"+key)
			break
		}
		v, err := r.input(fr, n, n.In("value"))
		if err != nil {
			return nil, err
		}
		if err := tx.set(n.Cfg.Str("scope"), "k:"+key, v); err != nil {
			return nil, fail(n, "%v", err)
		}
	case "log.write":
		msg, err := r.text(fr, n, "message")
		if err != nil {
			return nil, err
		}
		r.e.o.Host.Log(n.Cfg.Str("level"), msg)
	case "http.request":
		if err := r.request(fr, n, set); err != nil {
			return nil, err
		}
	case "http.public":
		if err := r.public(fr, n, set); err != nil {
			return nil, err
		}
	default:
		if strings.HasPrefix(n.Card.Kind, "return.") {
			res, err := r.answer(fr, n)
			if err != nil {
				return nil, err
			}
			r.result = res
			return nil, errStop
		}
		return nil, fail(n, "card %s cannot run here", n.Card.Kind)
	}
	for _, v := range outs {
		if err := r.account(n, v); err != nil {
			return nil, err
		}
	}
	fr.outs[n] = outs
	return next(n, "then"), nil
}

// input gives the value of an input pin: its link, its literal, or nothing (nil)
// for an optional pin left empty.
func (r *run) input(fr *frame, n *blueprint.CNode, i int) (any, error) {
	in := n.Ins[i]
	var v any
	switch {
	case in.From == nil && in.HasLiteral:
		v = in.Literal
	case in.From == nil:
		return nil, nil
	case in.From.Card.Pure:
		outs, err := r.pure(fr, in.From)
		if err != nil {
			return nil, err
		}
		v = outs[in.FromOut]
	default:
		outs, ok := fr.outs[in.From]
		if !ok {
			return nil, fail(n, "%s has not run yet: its value does not exist", in.From.ID)
		}
		v = outs[in.FromOut]
	}
	return r.adapt(v, in.Type), nil
}

// adapt resolves a text in several languages, and wraps a text going into a
// secret pin.
func (r *run) adapt(v any, t blueprint.Type) any {
	if i18n, ok := v.(blueprint.I18n); ok {
		v = i18n.Pick(r.locale)
	}
	if t == blueprint.Secret {
		if s, ok := v.(string); ok {
			return blueprint.NewSecret(s)
		}
	}
	if l, ok := v.(blueprint.List); ok && t.IsList() {
		changed := false
		for _, e := range l {
			if _, ok := e.(blueprint.I18n); ok {
				changed = true
				break
			}
		}
		if changed {
			out := make(blueprint.List, len(l))
			for k, e := range l {
				out[k] = r.adapt(e, t.Elem())
			}
			return out
		}
	}
	return v
}

func (r *run) arg(fr *frame, n *blueprint.CNode, name string) (any, error) {
	i := n.In(name)
	if i < 0 {
		return nil, nil
	}
	return r.input(fr, n, i)
}

func (r *run) text(fr *frame, n *blueprint.CNode, name string) (string, error) {
	v, err := r.arg(fr, n, name)
	s, _ := v.(string)
	return s, err
}

func (r *run) number(fr *frame, n *blueprint.CNode, name string) (float64, error) {
	v, err := r.arg(fr, n, name)
	f, _ := v.(float64)
	return f, err
}

func (r *run) boolean(fr *frame, n *blueprint.CNode, name string) (bool, error) {
	v, err := r.arg(fr, n, name)
	b, _ := v.(bool)
	return b, err
}

func (r *run) list(fr *frame, n *blueprint.CNode, name string) (blueprint.List, error) {
	v, err := r.arg(fr, n, name)
	l, _ := v.(blueprint.List)
	return l, err
}

func (r *run) record(fr *frame, n *blueprint.CNode, name string) (blueprint.Rec, error) {
	v, err := r.arg(fr, n, name)
	m, _ := v.(blueprint.Rec)
	return m, err
}

// pure computes a pure card's outputs. It is computed again each time a value is
// needed, as values may change between two runs of a loop's body.
func (r *run) pure(fr *frame, n *blueprint.CNode) ([]any, error) {
	if err := r.step(n); err != nil {
		return nil, err
	}
	f := pureCards[n.Card.Kind]
	if f == nil {
		return nil, fail(n, "card %s has no computation", n.Card.Kind)
	}
	outs, err := f(r, fr, n)
	if err != nil {
		var re *Error
		if !errors.As(err, &re) {
			err = fail(n, "%v", err)
			r.trace(fr, n, nil, err)
		}
		return nil, err
	}
	for _, v := range outs {
		if err := r.account(n, v); err != nil {
			return nil, err
		}
	}
	r.trace(fr, n, outs, nil)
	return outs, nil
}

// Logger adapts a slog.Logger, for tests and tools.
type Logger struct{ L *slog.Logger }

// Log writes a line.
func (l Logger) Log(level, message string) {
	lv := slog.LevelInfo
	switch level {
	case "debug":
		lv = slog.LevelDebug
	case "warn":
		lv = slog.LevelWarn
	case "error":
		lv = slog.LevelError
	}
	l.L.Log(context.Background(), lv, message)
}

// SetSettings takes settings without running the settings event: the editor's
// trial of another event.
func (e *Engine) SetSettings(settings map[string]any) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.settings = settings
}

// sizeOf estimates the bytes a value would take written out, every element
// counted (shared or not); it stops once past limit.
func sizeOf(v any, limit int64) int64 {
	var total int64
	var walk func(v any) bool
	walk = func(v any) bool {
		switch x := v.(type) {
		case string:
			total += int64(len(x))
		case blueprint.SecretValue:
			total += 16
		case blueprint.List:
			total += 16
			for _, e := range x {
				if !walk(e) {
					return false
				}
			}
		case blueprint.Rec:
			total += 48
			for k, e := range x {
				total += int64(len(k))
				if !walk(e) {
					return false
				}
			}
		case blueprint.JSONValue:
			return walk(x.V)
		case []any:
			total += 16
			for _, e := range x {
				if !walk(e) {
					return false
				}
			}
		case map[string]any:
			total += 48
			for k, e := range x {
				total += int64(len(k))
				if !walk(e) {
					return false
				}
			}
		case blueprint.BlockList:
			total += 64 * int64(len(x))
		default:
			total += 16
		}
		return total <= limit
	}
	walk(v)
	return total
}
