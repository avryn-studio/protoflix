package surfaces

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// Audiences a surface may have. A permission audience also lets admins in.
const (
	Everyone         = "everyone"
	Admins           = "admins"
	DownloadsAllowed = "downloads_allowed"
	LiveTVAllowed    = "live_tv_allowed"
)

// Clients that draw surfaces. The phone app (ADR 0033) follows the web
// wherever a module says nothing of it: see Offered.
var Clients = []string{"tv", "web", "mobile"}

// Mobile is the phone and tablet app.
const Mobile = "mobile"

// IsClient says whether c is one of Clients.
func IsClient(c string) bool { return slices.Contains(Clients, c) }

// Offered gives a surface's default on client, and whether it shows there at
// all. A module that names no default for phones gets the web's: the phone
// app is the web's small screen, and modules written before it appear there
// without a new version.
func Offered(clients map[string]bool, client string) (bool, bool) {
	def, ok := clients[client]
	if !ok && client == Mobile {
		def, ok = clients["web"]
	}
	return def, ok
}

// Internal is a built-in provider: it renders with the account itself, as any
// other part of the core would. Its Render and Action are not called.
type Internal interface {
	RenderFor(ctx context.Context, p identity.Principal, r Request) (json.RawMessage, error)
	ActionFor(ctx context.Context, p identity.Principal, r Request, action string, values map[string]any) (json.RawMessage, error)
}

// Error is an API error.
type Error struct {
	Code   string
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

// ErrorCode is the API code.
func (e *Error) ErrorCode() string { return e.Code }

// HTTPStatus is the HTTP status.
func (e *Error) HTTPStatus() int { return e.Status }

// Errors.
var (
	ErrNotFound = &Error{"not_found", 404, "no such surface here"}
	ErrRate     = &Error{"rate_limited", 429, "too many actions: wait a minute"}
	ErrModule   = &Error{"module_failed", 502, "the module could not answer"}
)

func invalidInput(format string, a ...any) error {
	return &Error{"validation_failed", 422, fmt.Sprintf(format, a...)}
}

// Store keeps the administrator's choices (the settings table).
type Store interface {
	Settings(ctx context.Context, prefix string) (map[string]json.RawMessage, error)
	Put(ctx context.Context, values map[string]json.RawMessage, by *id.ID, now time.Time) error
}

// Options wires a registry.
type Options struct {
	Store Store
	// Enabled says whether a module is on and working: off, it has no surface.
	Enabled func(ctx context.Context, module string) bool
	Bus     *events.Bus
	Log     *slog.Logger
	Now     func() time.Time
	// Subject gives an account's pseudonym for a module outside the core
	// (subject.Keys.Of); nil: none.
	Subject func(ctx context.Context, module string, account id.ID) (string, error)
	// Origin gives a module's name and where it comes from ("official", or a repository's name);
	// nil: the clients show its id.
	Origin func(ctx context.Context, module string) (name, source string)
	// Timeout of a module's answer (2 s).
	Timeout time.Duration
	// ItemImage gives the server path of a work's image of a kind (poster,
	// backdrop) for p, "" when there is none or p may not see the work.
	ItemImage func(ctx context.Context, p identity.Principal, itemID, kind string) string
}

// Registry holds the surfaces of every module.
type Registry struct {
	o Options

	mu        sync.Mutex
	providers map[string]Provider
	cache     map[string]*entry
	flights   map[string]*flight
	// served: the shape of the last page given, per cache key and client.
	// An action empties the cache, never this: /live then sees rows came or
	// went, and says so.
	served  map[string]string
	actions map[id.ID][]time.Time
}

type entry struct {
	page    Page
	expires time.Time
}

type flight struct {
	done chan struct{}
	page Page
	err  error
}

// New returns an empty registry.
func New(o Options) *Registry {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Timeout == 0 {
		o.Timeout = 2 * time.Second
	}
	return &Registry{o: o, providers: map[string]Provider{}, cache: map[string]*entry{}, flights: map[string]*flight{},
		actions: map[id.ID][]time.Time{}, served: map[string]string{}}
}

// SetItemImage says how a work's image is found (Options.ItemImage), for a
// catalogue made after the registry.
func (r *Registry) SetItemImage(f func(ctx context.Context, p identity.Principal, itemID, kind string) string) {
	r.mu.Lock()
	r.o.ItemImage = f
	r.mu.Unlock()
}

// Add puts a module's surfaces in, in place of what it had: modules outside
// the core while they are enabled (external.SurfaceHost), built-ins at start.
// The module is the one its declarations name.
func (r *Registry) Add(p Provider) {
	decls := p.Surfaces()
	if len(decls) == 0 {
		return
	}
	module := decls[0].Module
	r.mu.Lock()
	r.providers[module] = p
	r.forget(module)
	r.mu.Unlock()
}

// Remove takes a module's surfaces out.
func (r *Registry) Remove(module string) {
	r.mu.Lock()
	delete(r.providers, module)
	r.forget(module)
	r.mu.Unlock()
}

// forget drops a module's cached pages; r.mu held.
func (r *Registry) forget(module string) {
	for k := range r.cache {
		if strings.HasPrefix(k, module+"\x00") {
			delete(r.cache, k)
		}
	}
}

// maxCached bounds the cache: positions in a film make many keys. Past it,
// expired pages go; a stale answer is then a notice instead.
const maxCached = 2000

// prune drops expired pages when the cache is full; r.mu held.
func (r *Registry) prune(now time.Time) {
	if len(r.cache) <= maxCached {
		return
	}
	for k, e := range r.cache {
		if now.After(e.expires) {
			delete(r.cache, k)
		}
	}
	for k := range r.cache { // still full of fresh pages: any will do
		if len(r.cache) <= maxCached {
			break
		}
		delete(r.cache, k)
	}
}

// Changed says a surface's data changed: cached pages go, clients reading it
// are told (surface.updated).
func (r *Registry) Changed(module, name string) {
	r.mu.Lock()
	for k := range r.cache {
		if strings.HasPrefix(k, module+"\x00"+name+"\x00") {
			delete(r.cache, k)
		}
	}
	r.mu.Unlock()
	if r.o.Bus != nil {
		r.o.Bus.Publish("surface", "updated", map[string]string{"module": module, "name": name}, events.Audience{Everyone: true})
	}
}

// all gives every provider, by module.
func (r *Registry) all() map[string]Provider {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make(map[string]Provider, len(r.providers))
	for m, p := range r.providers {
		out[m] = p
	}
	return out
}

// decls returns every declaration, with its provider, by module then name.
func (r *Registry) decls() []declared {
	var out []declared
	for m, p := range r.all() {
		for _, d := range p.Surfaces() {
			if d.Module != m || !namePattern.MatchString(d.Name) {
				continue // a module only declares its own
			}
			if d.Since == 0 {
				d.Since = 1
			}
			if d.RefreshS != 0 && d.RefreshS < 5 {
				d.RefreshS = 5
			}
			out = append(out, declared{d, p})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Module != out[j].Module {
			return out[i].Module < out[j].Module
		}
		return out[i].Name < out[j].Name
	})
	return out
}

type declared struct {
	Decl
	p Provider
}

func (r *Registry) find(module, name string) (declared, bool) {
	for _, d := range r.decls() {
		if d.Module == module && d.Name == name {
			return d, true
		}
	}
	return declared{}, false
}

// May reports whether p is of audience aud.
func May(p identity.Principal, aud string) bool {
	switch aud {
	case Everyone:
		return true
	case DownloadsAllowed:
		return p.IsAdmin() || p.Policy.DownloadsAllowed
	case LiveTVAllowed:
		return p.IsAdmin() || p.Policy.LiveTVAllowed
	default: // admins, and anything unknown
		return p.IsAdmin()
	}
}

// audiences an administrator may choose: the declared one, or narrower.
func audiences(declared string) []string {
	switch declared {
	case Everyone:
		return []string{Everyone, DownloadsAllowed, LiveTVAllowed, Admins}
	case DownloadsAllowed, LiveTVAllowed:
		return []string{declared, Admins}
	default:
		return []string{Admins}
	}
}

// choice is what the administrator chose for a surface on a client.
type choice struct {
	Enabled  *bool   `json:"enabled,omitempty"`
	Audience *string `json:"audience,omitempty"`
}

// settingKey: no module id has a "/", so module x.a never reads x.a.b's.
func settingKey(module, name, client string) string {
	return "surface." + module + "/" + name + "/" + client
}

// SettingsPrefix is where a module's choices are kept: erased with it.
func SettingsPrefix(module string) string { return "surface." + module + "/" }

// effective is a surface on a client as it is now.
type effective struct {
	enabled  bool
	audience string
	def      bool // the module's default
}

func (r *Registry) choices(ctx context.Context) (map[string]choice, error) {
	raw, err := r.o.Store.Settings(ctx, "surface.")
	if err != nil {
		return nil, err
	}
	out := map[string]choice{}
	for k, v := range raw {
		var c choice
		if json.Unmarshal(v, &c) == nil {
			out[k] = c
		}
	}
	return out, nil
}

func resolve(d Decl, client string, chosen map[string]choice) (effective, bool) {
	def, ok := Offered(d.Clients, client)
	if !ok {
		return effective{}, false
	}
	e := effective{enabled: def, audience: d.Audience, def: def}
	c := chosen[settingKey(d.Module, d.Name, client)]
	if c.Enabled != nil {
		e.enabled = *c.Enabled
	}
	if c.Audience != nil {
		for _, a := range audiences(d.Audience) {
			if a == *c.Audience {
				e.audience = a
			}
		}
	}
	return e, true
}

func label(d Decl, locale string) string {
	lang := strings.ToLower(locale)
	if i := strings.IndexAny(lang, "-_"); i > 0 {
		lang = lang[:i]
	}
	for _, l := range []string{lang, "fr", "en"} {
		if s := d.Label[l]; s != "" {
			return cut(s, maxLabel)
		}
	}
	keys := make([]string, 0, len(d.Label))
	for k := range d.Label {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	if len(keys) > 0 {
		return cut(d.Label[keys[0]], maxLabel)
	}
	return d.Name
}

// Summary is a surface in the list a client reads at start.
type Summary struct {
	Module string `json:"module"`
	// ModuleName and ModuleSource say whose screen it is: every client shows them on a module's pages
	// and forms, so that none passes for the server's own (audit V1, 5.3). Source: "official", or the
	// name of the repository it came from.
	ModuleName   string `json:"module_name,omitempty"`
	ModuleSource string `json:"module_source,omitempty"`
	Name         string `json:"name"`
	Placement    string `json:"placement"`
	Label        string `json:"label"`
	Icon         string `json:"icon"`
	// IconPaths: the module's own drawing of it (ADR 0058), SVG path data in a
	// 24×24 box, stroked like the built-in icons; Icon is for the clients that
	// do not draw it.
	IconPaths []string `json:"icon_paths,omitempty"`
	RefreshS  int      `json:"refresh_s"`
}

// visible finds a surface p may read on client, or says why not (404 for
// all: a client learns nothing of what it does not see).
func (r *Registry) visible(ctx context.Context, p identity.Principal, client string, blocks int, module, name string) (declared, error) {
	d, ok := r.find(module, name)
	if !ok || d.Since > blocks && !d.Essential {
		return declared{}, ErrNotFound
	}
	if r.o.Enabled != nil && !r.o.Enabled(ctx, module) {
		return declared{}, ErrNotFound
	}
	chosen, err := r.choices(ctx)
	if err != nil {
		return declared{}, err
	}
	e, ok := resolve(d.Decl, client, chosen)
	if !ok || !e.enabled || !May(p, e.audience) {
		return declared{}, ErrNotFound
	}
	return d, nil
}

// List gives the surfaces p sees on client.
func (r *Registry) List(ctx context.Context, p identity.Principal, client string, blocks int, locale string) ([]Summary, error) {
	chosen, err := r.choices(ctx)
	if err != nil {
		return nil, err
	}
	on := map[string]bool{}
	origins := map[string][2]string{}
	out := []Summary{}
	for _, d := range r.decls() {
		if d.Since > blocks && !d.Essential {
			continue
		}
		e, ok := resolve(d.Decl, client, chosen)
		if !ok || !e.enabled || !May(p, e.audience) {
			continue
		}
		enabled, seen := on[d.Module]
		if !seen {
			enabled = r.o.Enabled == nil || r.o.Enabled(ctx, d.Module)
			on[d.Module] = enabled
		}
		if !enabled {
			continue
		}
		icon := d.Icon
		if !iconPattern.MatchString(icon) {
			icon = "info"
		}
		sum := Summary{Module: d.Module, Name: d.Name, Placement: d.Placement, Label: label(d.Decl, locale),
			Icon: icon, IconPaths: d.IconPaths, RefreshS: d.RefreshS}
		if r.o.Origin != nil {
			o, ok := origins[d.Module]
			if !ok {
				o[0], o[1] = r.o.Origin(ctx, d.Module)
				origins[d.Module] = o
			}
			sum.ModuleName, sum.ModuleSource = o[0], o[1]
		}
		out = append(out, sum)
	}
	return out, nil
}

// Page is a surface's data for a client.
type Page struct {
	Title    string `json:"title,omitempty"`
	RefreshS int    `json:"refresh_s"`
	Stale    bool   `json:"stale"`
	// LiveS: the page has live elements, read again by /live this often.
	LiveS  int   `json:"live_s,omitempty"`
	Blocks []any `json:"blocks"`
}

// Slice cuts a player position to the cache's 10 s slices.
func Slice(ms int64) int64 {
	if ms < 0 {
		return 0
	}
	return ms - ms%10_000
}

func audienceOf(p identity.Principal) string {
	if p.IsAdmin() {
		return "admin"
	}
	return "member"
}

func (r *Registry) request(ctx context.Context, p identity.Principal, d declared, params map[string]string, c Context, locale string) (Request, error) {
	if len(params) > maxParams {
		return Request{}, invalidInput("at most %d parameters", maxParams)
	}
	for k, v := range params {
		if !namePattern.MatchString(k) || len(v) > maxParamLen {
			return Request{}, invalidInput("parameter %q is not valid", k)
		}
	}
	if c.ItemID != "" && !itemPattern.MatchString(c.ItemID) {
		return Request{}, invalidInput("item_id is not valid")
	}
	c.PositionMS = Slice(c.PositionMS)
	req := Request{Surface: d.Name, Params: params, Context: c, Locale: locale, Audience: audienceOf(p)}
	if _, internal := d.p.(Internal); !internal && r.o.Subject != nil {
		s, err := r.o.Subject(ctx, d.Module, p.AccountID)
		if err != nil {
			return Request{}, err
		}
		req.Subject = s
	}
	return req, nil
}

// cacheKey: a page is kept for one account and one way of asking. The
// account is in it through its pseudonym, or itself for a built-in, which
// renders with it.
func cacheKey(module string, req Request, account id.ID) string {
	keys := make([]string, 0, len(req.Params))
	for k := range req.Params {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(module + "\x00" + req.Surface + "\x00")
	for _, k := range keys {
		b.WriteString(k + "=" + req.Params[k] + "&")
	}
	b.WriteString("\x00" + req.Context.ItemID + "\x00" + strconv.FormatInt(req.Context.PositionMS, 10) + "\x00" + req.Locale + "\x00" +
		req.Audience + "\x00" + req.Subject + "\x00" + account.String())
	return b.String()
}

// notice is what replaces a page a module could not give.
func notice(text string) []any {
	return []any{map[string]any{"type": "notice", "tone": "warning", "text": text}}
}

func etagOf(pg Page) string {
	b, _ := json.Marshal(pg)
	sum := sha256.Sum256(b)
	return `"` + hex.EncodeToString(sum[:12]) + `"`
}

// Read gives a surface's data to p, as client draws it, with its ETag.
func (r *Registry) Read(ctx context.Context, p identity.Principal, client string, blocks int, module, name string,
	params map[string]string, c Context, locale string) (Page, string, error) {
	d, err := r.visible(ctx, p, client, blocks, module, name)
	if err != nil {
		return Page{}, "", err
	}
	req, err := r.request(ctx, p, d, params, c, locale)
	if err != nil {
		return Page{}, "", err
	}
	key := cacheKey(module, req, p.AccountID)
	pg, err := r.fetch(ctx, p, d, req, key, time.Duration(max(d.RefreshS, 5))*time.Second)
	if err != nil {
		return Page{}, "", err
	}
	pg = pg.For(client, blocks)
	r.remember(key, client, pg)
	return pg, etagOf(pg), nil
}

// Live gives the state of a page's live elements, as client sees them. The
// page is rendered again at most every live_s seconds, once for all screens.
// When it changed beyond its live values, the client is told to read it again.
func (r *Registry) Live(ctx context.Context, p identity.Principal, client string, blocks int, module, name string,
	params map[string]string, c Context, locale string) (Live, string, error) {
	if blocks < 2 {
		return Live{}, "", ErrNotFound // a version 1 client has nothing live
	}
	d, err := r.visible(ctx, p, client, blocks, module, name)
	if err != nil {
		return Live{}, "", err
	}
	req, err := r.request(ctx, p, d, params, c, locale)
	if err != nil {
		return Live{}, "", err
	}
	key := cacheKey(module, req, p.AccountID)
	r.mu.Lock()
	var every time.Duration
	if e, ok := r.cache[key]; ok && e.page.LiveS > 0 {
		every = time.Duration(e.page.LiveS) * time.Second
	}
	r.mu.Unlock()
	if every == 0 {
		every = 2 * time.Second
	}
	fresh, err := r.fetch(ctx, p, d, req, key+"\x00live", every)
	if err != nil {
		return Live{}, "", err
	}
	mine := fresh.For(client, blocks)
	out := Live{Patches: patches(mine.Blocks)}
	r.mu.Lock()
	if was, ok := r.served[key+"\x00"+client]; ok && was != shape(mine.Blocks) {
		// Rows came or went: the client reads the page again, and the page
		// kept for this key is the fresh one.
		out.Reload = true
		if e, ok := r.cache[key]; ok {
			e.page = fresh
		}
	}
	r.mu.Unlock()
	b, _ := json.Marshal(out)
	sum := sha256.Sum256(b)
	return out, `"` + hex.EncodeToString(sum[:12]) + `"`, nil
}

// remember keeps the shape of the page a client was given.
func (r *Registry) remember(key, client string, pg Page) {
	s := shape(pg.Blocks)
	r.mu.Lock()
	if len(r.served) > 2*maxCached {
		clear(r.served) // a reload missed at worst, until the next page read
	}
	r.served[key+"\x00"+client] = s
	r.mu.Unlock()
}

// fetch gives the page under key: kept if younger than ttl, else rendered
// once for every caller waiting; a module that fails gives its last good page,
// said stale, or a notice. The page is as checked, for every client.
func (r *Registry) fetch(ctx context.Context, p identity.Principal, d declared, req Request, key string, ttl time.Duration) (Page, error) {
	now := r.o.Now()
	r.mu.Lock()
	if e, ok := r.cache[key]; ok && now.Before(e.expires) {
		r.mu.Unlock()
		return e.page, nil
	}
	f, running := r.flights[key]
	if !running {
		f = &flight{done: make(chan struct{})}
		r.flights[key] = f
	}
	last := r.cache[key]
	r.mu.Unlock()

	if !running {
		f.page, f.err = r.render(ctx, p, d, req)
		if f.err == nil {
			f.page.RefreshS = d.RefreshS
		}
		r.mu.Lock()
		delete(r.flights, key)
		if f.err == nil {
			r.cache[key] = &entry{page: f.page, expires: now.Add(ttl)}
			r.prune(now)
		}
		r.mu.Unlock()
		close(f.done)
	} else {
		select {
		case <-f.done:
		case <-ctx.Done():
			return Page{}, ctx.Err()
		}
	}
	if f.err == nil {
		return f.page, nil
	}
	if last != nil { // its last good answer, said to be old
		pg := last.page
		pg.Stale = true
		return pg, nil
	}
	return Page{RefreshS: d.RefreshS, Blocks: notice("Ce module n'a pas pu s'afficher.")}, nil
}

func (r *Registry) render(ctx context.Context, p identity.Principal, d declared, req Request) (Page, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.o.Timeout)
	defer cancel()
	var raw json.RawMessage
	var err error
	if in, ok := d.p.(Internal); ok {
		raw, err = in.RenderFor(ctx, p, req)
	} else {
		raw, err = d.p.Render(ctx, req)
	}
	if err != nil {
		r.o.Log.WarnContext(ctx, "surface render failed", slog.String("module", d.Module), slog.String("surface", d.Name), slog.Any("err", err))
		return Page{}, err
	}
	pg, err := checkPage(r.checker(ctx, p, d), raw)
	if err != nil {
		r.o.Log.WarnContext(ctx, "surface out of contract", slog.String("module", d.Module), slog.String("surface", d.Name), slog.Any("err", err))
		return Page{}, err
	}
	return pg, nil
}

func (r *Registry) checker(ctx context.Context, p identity.Principal, d declared) *checker {
	_, internal := d.p.(Internal)
	c := &checker{module: d.Module, trusted: internal}
	r.mu.Lock()
	itemImage := r.o.ItemImage
	r.mu.Unlock()
	if itemImage != nil {
		c.itemImage = func(itemID, kind string) string { return itemImage(ctx, p, itemID, kind) }
	}
	return c
}

// Act runs an action of a surface for p. values are typed and bounded here
// before the module sees them.
func (r *Registry) Act(ctx context.Context, p identity.Principal, client string, blocks int, module, name, action string,
	params map[string]string, values map[string]any, c Context, locale string) (map[string]any, error) {
	if !namePattern.MatchString(action) {
		return nil, ErrNotFound
	}
	d, err := r.visible(ctx, p, client, blocks, module, name)
	if err != nil {
		return nil, err
	}
	clean, err := cleanValues(values)
	if err != nil {
		return nil, err
	}
	if !r.allowAction(p.AccountID) {
		return nil, ErrRate
	}
	req, err := r.request(ctx, p, d, params, c, locale)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), r.o.Timeout)
	defer cancel()
	var raw json.RawMessage
	if in, ok := d.p.(Internal); ok {
		raw, err = in.ActionFor(ctx, p, req, action, clean)
	} else {
		raw, err = d.p.Action(ctx, req, action, clean)
	}
	var apiErr interface{ HTTPStatus() int }
	if errors.As(err, &apiErr) { // the core's own refusal: said as such
		return nil, err
	}
	if err != nil {
		r.o.Log.WarnContext(ctx, "surface action failed", slog.String("module", module), slog.String("surface", name), slog.String("action", action), slog.Any("err", err))
		return nil, ErrModule
	}
	res, err := checkResult(r.checker(ctx, p, d), raw)
	if err != nil {
		r.o.Log.WarnContext(ctx, "surface action out of contract", slog.String("module", module), slog.String("surface", name), slog.Any("err", err))
		return nil, ErrModule
	}
	// What it did may show on any page of the module: a note kept from one
	// page counts on another, which the answer often opens next.
	r.mu.Lock()
	r.forget(module)
	r.mu.Unlock()
	r.Changed(module, name)
	return res, nil
}

// cleanValues types and bounds what a form sends, before a module sees it.
// A file (version 2) is {name, data_base64}, MaxFileBytes at most once decoded.
func cleanValues(values map[string]any) (map[string]any, error) {
	if len(values) > 20 {
		return nil, invalidInput("at most 20 values")
	}
	clean := map[string]any{}
	for k, v := range values {
		if !namePattern.MatchString(k) {
			return nil, invalidInput("value %q is not valid", k)
		}
		switch x := v.(type) {
		case nil, bool:
			clean[k] = x
		case string:
			clean[k] = cut(x, maxText)
		case float64:
			if x != float64(int64(x)) {
				return nil, invalidInput("value %q: an integer is expected", k)
			}
			clean[k] = int64(x)
		case map[string]any:
			name, _ := x["name"].(string)
			data, _ := x["data_base64"].(string)
			if len(x) != 2 || name == "" || len(name) > 200 || strings.ContainsAny(name, "/\\\x00") {
				return nil, invalidInput("value %q: a file is {name, data_base64}", k)
			}
			raw, err := base64.StdEncoding.DecodeString(data)
			if err != nil || len(raw) == 0 || len(raw) > MaxFileBytes {
				return nil, invalidInput("value %q: a file of 1 byte to %d bytes, in base64", k, MaxFileBytes)
			}
			clean[k] = map[string]any{"name": name, "data_base64": data}
		default:
			return nil, invalidInput("value %q is not valid", k)
		}
	}
	return clean, nil
}

// actionsPerMinute bounds an account's actions: pausing six rows in a row
// passes, a script hammering a module does not.
const actionsPerMinute = 30

// allowAction: actionsPerMinute actions a minute per account.
func (r *Registry) allowAction(account id.ID) bool {
	now := r.o.Now()
	r.mu.Lock()
	defer r.mu.Unlock()
	recent := r.actions[account][:0]
	for _, t := range r.actions[account] {
		if now.Sub(t) < time.Minute {
			recent = append(recent, t)
		}
	}
	if len(recent) >= actionsPerMinute {
		r.actions[account] = recent
		return false
	}
	r.actions[account] = append(recent, now)
	return true
}

// Asset gives a module's file to an account that sees one of its surfaces,
// on any client: an image's address does not say which.
func (r *Registry) Asset(ctx context.Context, p identity.Principal, module, name string) ([]byte, string, error) {
	if !assetPattern.MatchString(name) {
		return nil, "", ErrNotFound
	}
	visible := false
	for _, d := range r.decls() {
		for _, client := range Clients {
			if d.Module == module && !visible {
				_, err := r.visible(ctx, p, client, BlocksVersion, module, d.Name)
				visible = err == nil
			}
		}
	}
	pr := r.all()[module]
	if !visible || pr == nil {
		return nil, "", ErrNotFound
	}
	ctx, cancel := context.WithTimeout(ctx, r.o.Timeout)
	defer cancel()
	b, ct, err := pr.Asset(ctx, name)
	if errors.Is(err, ErrNoAsset) {
		return nil, "", ErrNotFound
	}
	return b, ct, err
}

// AdminSurface is a surface with the administrator's choices.
type AdminSurface struct {
	Module        string                 `json:"module"`
	Name          string                 `json:"name"`
	Placement     string                 `json:"placement"`
	Label         string                 `json:"label"`
	Icon          string                 `json:"icon"`
	IconPaths     []string               `json:"icon_paths,omitempty"`
	ModuleEnabled bool                   `json:"module_enabled"`
	Audiences     []string               `json:"audiences"`
	Clients       map[string]ClientState `json:"clients"`
}

// ClientState is a surface on one client.
type ClientState struct {
	Enabled  bool        `json:"enabled"`
	Audience string      `json:"audience"`
	Default  ClientValue `json:"default"`
}

// ClientValue is what the module proposes.
type ClientValue struct {
	Enabled  bool   `json:"enabled"`
	Audience string `json:"audience"`
}

// Admin lists every surface with its choices; module "" for all.
func (r *Registry) Admin(ctx context.Context, module, locale string) ([]AdminSurface, error) {
	chosen, err := r.choices(ctx)
	if err != nil {
		return nil, err
	}
	out := []AdminSurface{}
	for _, d := range r.decls() {
		if module != "" && d.Module != module {
			continue
		}
		out = append(out, r.admin(ctx, d, chosen, locale))
	}
	return out, nil
}

func (r *Registry) admin(ctx context.Context, d declared, chosen map[string]choice, locale string) AdminSurface {
	a := AdminSurface{Module: d.Module, Name: d.Name, Placement: d.Placement, Label: label(d.Decl, locale), Icon: d.Icon, IconPaths: d.IconPaths,
		ModuleEnabled: r.o.Enabled == nil || r.o.Enabled(ctx, d.Module), Audiences: audiences(d.Audience), Clients: map[string]ClientState{}}
	for _, c := range Clients {
		if e, ok := resolve(d.Decl, c, chosen); ok {
			a.Clients[c] = ClientState{Enabled: e.enabled, Audience: e.audience, Default: ClientValue{Enabled: e.def, Audience: d.Audience}}
		}
	}
	return a
}

// Choose sets or clears (nil) the administrator's choice for a surface on a
// client. setEnabled and setAudience say whether each was in the request.
func (r *Registry) Choose(ctx context.Context, module, name, client string, setEnabled bool, enabled *bool, setAudience bool,
	audience *string, by *id.ID, locale string) (AdminSurface, error) {
	d, ok := r.find(module, name)
	if !ok {
		return AdminSurface{}, ErrNotFound
	}
	if _, ok := Offered(d.Clients, client); !ok {
		return AdminSurface{}, invalidInput("this surface is not offered on %q", client)
	}
	chosen, err := r.choices(ctx)
	if err != nil {
		return AdminSurface{}, err
	}
	key := settingKey(module, name, client)
	c := chosen[key]
	if setEnabled {
		c.Enabled = enabled
	}
	if setAudience {
		if audience != nil {
			allowed := false
			for _, a := range audiences(d.Audience) {
				allowed = allowed || a == *audience
			}
			if !allowed {
				return AdminSurface{}, invalidInput("audience: one of %v", audiences(d.Audience))
			}
		}
		c.Audience = audience
	}
	var raw json.RawMessage
	if c.Enabled != nil || c.Audience != nil {
		raw, _ = json.Marshal(c)
	}
	if err := r.o.Store.Put(ctx, map[string]json.RawMessage{key: raw}, by, r.o.Now().UTC()); err != nil {
		return AdminSurface{}, err
	}
	chosen[key] = c
	if r.o.Bus != nil {
		r.o.Bus.Publish("modules", "updated", map[string]string{}, events.Audience{Admins: true})
		r.o.Bus.Publish("surface", "updated", map[string]string{"module": module, "name": name}, events.Audience{Everyone: true})
	}
	return r.admin(ctx, d, chosen, locale), nil
}
