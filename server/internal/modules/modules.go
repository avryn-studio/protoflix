// Package modules is the catalogue of optional features that the administrator
// enables, configures and disables (ADR 0022). A module is compiled into the
// binary, or installed as a separate confined program (ADR 0024, package store).
//
// Settings live in the settings table under "module.<id>.<key>"; secrets
// are sealed with the server key (secretbox), written but never returned.
package modules

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/events"
	"protoflix/server/internal/platform/id"
)

// SettingType of a setting.
type SettingType string

// Setting types.
const (
	Bool   SettingType = "bool"
	Int    SettingType = "int"
	Text   SettingType = "text"
	Choice SettingType = "choice"
	Secret SettingType = "secret"
)

// ChoiceOption is one value of a choice setting.
type ChoiceOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// Setting describes one setting of a module.
type Setting struct {
	Key      string
	Label    string
	Help     string
	Type     SettingType
	Default  any
	Min, Max *int
	Choices  []ChoiceOption
	Required bool // the module needs it to work (needs_setup otherwise)
}

// Use is a declared capability (shown before activation).
type Use struct {
	Host string `json:"host,omitempty"`
	Port string `json:"port,omitempty"`
	Why  string `json:"why"`
	// Receives is what a described module may send there, checked against its
	// graph: "viewing" (what tells about a person's viewing) and "secret:<key>".
	Receives []string `json:"receives,omitempty"`
}

// Manifest declares a module.
type Manifest struct {
	ID          string
	Name        string
	Description string
	Category    string // acquisition, live_tv, metadata, music
	Support     string // validated, experimental
	Requires    []string
	Network     []Use
	Listens     []Use
	Processes   []string
	Storage     []string
	Settings    []Setting
	// Core marks a function every server has (updates, metadata sources): it is
	// switched and set where it is used, not in the catalogue of optional
	// modules, with the same guarantees (off until the administrator says yes,
	// hosts shown first, secrets sealed). Its settings keep their keys.
	Core bool
	// On makes a core module on until the administrator turns it off: looking
	// for updates is (owner's decision of 2026-12-10, ADR 0024). Only an
	// explicit « off » is kept, so a server that never chose starts looking.
	On bool
	// Text is its words in other languages than French, by language ("en"):
	// shown to an administrator who reads that language (View.In).
	Text map[string]ManifestText
}

// ManifestText is a manifest's words in one language. What it leaves out stays in
// French, the reference.
type ManifestText struct {
	Name        string                 `json:"name,omitempty"`
	Description string                 `json:"description,omitempty"`
	Settings    map[string]SettingText `json:"settings,omitempty"`
	// Network is each declared use, by its host as declared.
	Network map[string]UseText `json:"network,omitempty"`
	// Storage replaces the storage lines, when it has as many.
	Storage []string `json:"storage,omitempty"`
}

// SettingText is one setting's words; Choices by value.
type SettingText struct {
	Label   string            `json:"label,omitempty"`
	Help    string            `json:"help,omitempty"`
	Choices map[string]string `json:"choices,omitempty"`
}

// UseText is a use's words: the host as said (when the declared one is a
// description, not a name) and why it is reached.
type UseText struct {
	Host string `json:"host,omitempty"`
	Why  string `json:"why,omitempty"`
}

// Module is a built-in feature.
type Module interface {
	Manifest() Manifest
	// Configure applies the current configuration (enabled or not, with
	// its settings, secrets in clear). It runs at startup and after every
	// change; it must not block on the network.
	Configure(ctx context.Context, enabled bool, settings map[string]any)
	// Check verifies a working configuration (e.g. that an API key is
	// accepted). It runs when the module is enabled or reconfigured. A
	// nil error means healthy.
	Check(ctx context.Context) error
	// Unavailable explains a missing prerequisite ("" when none).
	Unavailable() string
}

// Purger is a module with data of its own to erase. Settings are the
// catalogue's job. A purge never touches media already in a library.
type Purger interface {
	Purge(ctx context.Context) error
}

// Notice is something an administrator must know about a module, beyond its
// state: said by code, for each client to word.
type Notice struct {
	Code   string `json:"code"`
	Detail string `json:"detail,omitempty"`
}

// Noticer is a module with notices.
type Noticer interface {
	Notices() []Notice
}

// Installation says where an installed module comes from (ADR 0024).
type Installation struct {
	Version    string `json:"version"`
	Source     string `json:"source"`
	SourceName string `json:"source_name"`
	Official   bool   `json:"official"`
	// PreviousVersion can be gone back to, with its data.
	PreviousVersion string `json:"previous_version,omitempty"`
}

// Installed is a module that was installed rather than built in. A purge removes
// it altogether: its program goes with its data.
type Installed interface {
	Installation() Installation
}

// Store persists module settings.
type Store interface {
	// Settings returns every setting under prefix, raw JSON.
	Settings(ctx context.Context, prefix string) (map[string]json.RawMessage, error)
	// Put writes settings in one transaction; a nil value deletes.
	Put(ctx context.Context, values map[string]json.RawMessage, by *id.ID, now time.Time) error
}

// Sealer encrypts secrets (secretbox.Box).
type Sealer interface {
	Seal(plaintext, ad []byte) ([]byte, error)
	Open(sealed, ad []byte) ([]byte, error)
}

// Error is a module error with an API code.
type Error struct {
	Code   string
	Status int
	Msg    string
}

func (e *Error) Error() string { return e.Msg }

// ErrorCode is the API error code.
func (e *Error) ErrorCode() string { return e.Code }

// HTTPStatus is the HTTP status.
func (e *Error) HTTPStatus() int { return e.Status }

// Errors.
var (
	ErrNotFound   = &Error{"not_found", 404, "module not found"}
	ErrDependency = &Error{"module_dependency", 409, "a required module is not enabled"}
	ErrEnabled    = &Error{"module_enabled", 409, "disable this module before erasing its data"}
	ErrConfirm    = &Error{"confirmation_required", 428, "erasing a module's data must be confirmed"}
)

func invalid(format string, a ...any) error {
	return &Error{"validation_failed", 422, fmt.Sprintf(format, a...)}
}

// Service manages modules.
type Service struct {
	store  Store
	sealer Sealer
	bus    *events.Bus

	mu     sync.Mutex
	mods   []Module          // replaced, never changed in place: see all()
	health map[string]string // module → last check error ("" healthy)
	setup  map[string]bool   // module → its last check asked for set-up, not an error
}

// SetupNeeded is returned by Check when the module works once its own
// set-up is done (an account to link, a device to pair): the module shows
// as needs_setup, with the message as detail, rather than in error.
type SetupNeeded string

func (e SetupNeeded) Error() string { return string(e) }

// NewService returns a service over the built-in modules.
func NewService(store Store, sealer Sealer, bus *events.Bus, mods ...Module) *Service {
	return &Service{store: store, sealer: sealer, bus: bus, mods: mods, health: map[string]string{}, setup: map[string]bool{}}
}

// all returns the modules as they are now. Installing one replaces the slice.
func (s *Service) all() []Module {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.mods
}

func (s *Service) find(moduleID string) Module {
	for _, m := range s.all() {
		if m.Manifest().ID == moduleID {
			return m
		}
	}
	return nil
}

// Has reports whether a module has this id.
func (s *Service) Has(moduleID string) bool { return s.find(moduleID) != nil }

// Swap puts m in the catalogue, in place of the module with its id if there is
// one, and applies its configuration. The module it replaces must already have
// stopped. It returns what the check of an enabled module found: an update that
// does not work is gone back on by the caller.
func (s *Service) Swap(ctx context.Context, m Module) error {
	man := m.Manifest()
	s.mu.Lock()
	next := make([]Module, 0, len(s.mods)+1)
	for _, o := range s.mods {
		if o.Manifest().ID != man.ID {
			next = append(next, o)
		}
	}
	s.mods = append(next, m)
	delete(s.health, man.ID)
	delete(s.setup, man.ID)
	s.mu.Unlock()
	on, vals, _, err := s.config(ctx, m)
	if err != nil {
		return err
	}
	m.Configure(ctx, on, vals)
	if !on {
		s.publish(ctx)
		return nil
	}
	if u := m.Unavailable(); u != "" {
		s.publish(ctx)
		return errors.New(u)
	}
	if s.missing(m, vals) != "" {
		s.publish(ctx)
		return nil
	}
	return s.check(ctx, m)
}

func (s *Service) remove(moduleID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := make([]Module, 0, len(s.mods))
	for _, o := range s.mods {
		if o.Manifest().ID != moduleID {
			next = append(next, o)
		}
	}
	s.mods = next
	delete(s.health, moduleID)
	delete(s.setup, moduleID)
}

func key(moduleID, k string) string { return "module." + moduleID + "." + k }

func ad(k string) []byte { return []byte("settings.value:" + k) }

// config reads a module's state and settings (secrets opened).
func (s *Service) config(ctx context.Context, m Module) (bool, map[string]any, map[string]bool, error) {
	man := m.Manifest()
	raw, err := s.store.Settings(ctx, "module."+man.ID+".")
	if err != nil {
		return false, nil, nil, err
	}
	enabled := man.On
	if v, ok := raw[key(man.ID, "enabled")]; ok {
		_ = json.Unmarshal(v, &enabled)
	}
	vals, has := map[string]any{}, map[string]bool{}
	for _, st := range man.Settings {
		v, ok := raw[key(man.ID, st.Key)]
		if !ok {
			if st.Default != nil {
				vals[st.Key] = st.Default
			}
			continue
		}
		if st.Type == Secret {
			var sealed []byte
			if json.Unmarshal(v, &sealed) != nil {
				continue
			}
			plain, err := s.sealer.Open(sealed, ad(key(man.ID, st.Key)))
			if err != nil {
				continue // key changed or tampered: treated as unset
			}
			vals[st.Key], has[st.Key] = string(plain), true
			continue
		}
		var x any
		if json.Unmarshal(v, &x) == nil {
			vals[st.Key], has[st.Key] = x, true
		}
	}
	return enabled, vals, has, nil
}

// Start configures every module from the stored settings and checks the
// enabled ones in the background.
func (s *Service) Start(ctx context.Context) error {
	for _, m := range s.all() {
		enabled, vals, _, err := s.config(ctx, m)
		if err != nil {
			return err
		}
		m.Configure(ctx, enabled, vals)
		if enabled && m.Unavailable() == "" && s.missing(m, vals) == "" {
			go func() { _ = s.check(context.WithoutCancel(ctx), m) }()
		}
	}
	return nil
}

func (s *Service) check(ctx context.Context, m Module) error {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	msg := ""
	err := m.Check(ctx)
	if err != nil {
		msg = err.Error()
	}
	var sn SetupNeeded
	s.mu.Lock()
	s.health[m.Manifest().ID] = msg
	s.setup[m.Manifest().ID] = errors.As(err, &sn)
	s.mu.Unlock()
	s.publish(ctx)
	return err
}

// Recheck checks an enabled module again, in the background: for a module
// whose state changed outside its settings (an account linked on its own
// screen).
func (s *Service) Recheck(ctx context.Context, moduleID string) {
	m := s.find(moduleID)
	if m == nil {
		return
	}
	enabled, vals, _, err := s.config(ctx, m)
	if err != nil || !enabled || m.Unavailable() != "" || s.missing(m, vals) != "" {
		return
	}
	go func() { _ = s.check(context.WithoutCancel(ctx), m) }()
}

// missing names the first required setting without a value.
func (s *Service) missing(m Module, vals map[string]any) string {
	for _, st := range m.Manifest().Settings {
		if st.Required {
			if v, ok := vals[st.Key]; !ok || v == "" {
				return st.Label
			}
		}
	}
	return ""
}

// View is a module as shown to administrators (Module in the contract).
type View struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Description  string         `json:"description"`
	Category     string         `json:"category"`
	Support      string         `json:"support"`
	State        string         `json:"state"`
	StateDetail  *string        `json:"state_detail"`
	Requires     []string       `json:"requires"`
	RequiredBy   []string       `json:"required_by"`
	Capabilities map[string]any `json:"capabilities"`
	Settings     []SettingView  `json:"settings"`
	Notices      []Notice       `json:"notices,omitempty"`
	// Installation is set for a module installed rather than built in.
	Installation *Installation `json:"installation,omitempty"`

	text map[string]ManifestText // the manifest's other languages, for In
}

// In is the view in this language (a locale: "en-GB"), from its manifest's
// Text for that language; as it is otherwise. Nothing of v is changed.
func (v View) In(locale string) View {
	lang, _, _ := strings.Cut(strings.ToLower(locale), "-")
	tx, ok := v.text[lang]
	if !ok {
		return v
	}
	v.Name, v.Description = or(tx.Name, v.Name), or(tx.Description, v.Description)
	settings := slices.Clone(v.Settings)
	for i := range settings {
		st, ok := tx.Settings[settings[i].Key]
		if !ok {
			continue
		}
		settings[i].Label, settings[i].Help = or(st.Label, settings[i].Label), or(st.Help, settings[i].Help)
		if len(st.Choices) > 0 {
			choices := slices.Clone(settings[i].Choices)
			for j := range choices {
				choices[j].Label = or(st.Choices[choices[j].Value], choices[j].Label)
			}
			settings[i].Choices = choices
		}
	}
	v.Settings = settings
	caps := maps.Clone(v.Capabilities)
	if uses, ok := caps["network"].([]Use); ok && len(tx.Network) > 0 {
		uses = slices.Clone(uses)
		for i := range uses {
			if u, ok := tx.Network[uses[i].Host]; ok {
				uses[i].Host, uses[i].Why = or(u.Host, uses[i].Host), or(u.Why, uses[i].Why)
			}
		}
		caps["network"] = uses
	}
	if lines, ok := caps["storage"].([]string); ok && len(tx.Storage) == len(lines) && len(lines) > 0 {
		caps["storage"] = slices.Clone(tx.Storage)
	}
	v.Capabilities = caps
	return v
}

func or(s, otherwise string) string {
	if s != "" {
		return s
	}
	return otherwise
}

// SettingView is one setting; a secret only says whether it is set.
type SettingView struct {
	Key      string         `json:"key"`
	Label    string         `json:"label"`
	Help     string         `json:"help,omitempty"`
	Type     SettingType    `json:"type"`
	Value    any            `json:"value,omitempty"`
	HasValue *bool          `json:"has_value,omitempty"`
	Default  any            `json:"default,omitempty"`
	Min      *int           `json:"min,omitempty"`
	Max      *int           `json:"max,omitempty"`
	Choices  []ChoiceOption `json:"choices,omitempty"`
}

func (s *Service) view(ctx context.Context, m Module) (View, error) {
	man := m.Manifest()
	enabled, vals, has, err := s.config(ctx, m)
	if err != nil {
		return View{}, err
	}
	v := View{ID: man.ID, Name: man.Name, Description: man.Description, Category: man.Category, Support: man.Support,
		Requires: nonNil(man.Requires), RequiredBy: []string{}, Settings: []SettingView{},
		Capabilities: map[string]any{"network": nonNilUse(man.Network), "listens": nonNilUse(man.Listens),
			"processes": nonNil(man.Processes), "storage": nonNil(man.Storage)}, text: man.Text}
	if n, ok := m.(Noticer); ok {
		v.Notices = n.Notices()
	}
	if i, ok := m.(Installed); ok {
		in := i.Installation()
		v.Installation = &in
	}
	for _, other := range s.all() {
		if slices.Contains(other.Manifest().Requires, man.ID) {
			if on, _, _, err := s.config(ctx, other); err == nil && on {
				v.RequiredBy = append(v.RequiredBy, other.Manifest().ID)
			}
		}
	}
	detail := func(d string) { v.StateDetail = &d }
	s.mu.Lock()
	health, checked := s.health[man.ID]
	setup := s.setup[man.ID]
	s.mu.Unlock()
	switch {
	case m.Unavailable() != "":
		v.State = "unavailable"
		detail(m.Unavailable())
	case !enabled:
		v.State = "disabled"
	case s.missing(m, vals) != "":
		v.State = "needs_setup"
		detail("Réglage requis : " + s.missing(m, vals))
	case checked && health != "" && setup:
		v.State = "needs_setup"
		detail(health)
	case checked && health != "":
		v.State = "error"
		detail(health)
	default:
		v.State = "enabled"
	}
	for _, st := range man.Settings {
		sv := SettingView{Key: st.Key, Label: st.Label, Help: st.Help, Type: st.Type, Default: st.Default, Min: st.Min,
			Max: st.Max, Choices: st.Choices}
		if st.Type == Secret {
			h := has[st.Key]
			sv.HasValue, sv.Default = &h, nil
		} else {
			sv.Value = vals[st.Key]
		}
		v.Settings = append(v.Settings, sv)
	}
	return v, nil
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func nonNilUse(s []Use) []Use {
	if s == nil {
		return []Use{}
	}
	return s
}

// IsCore reports whether moduleID is a function of the server rather than a
// module of the catalogue.
func (s *Service) IsCore(moduleID string) bool {
	m := s.find(moduleID)
	return m != nil && m.Manifest().Core
}

// List returns the catalogue of optional modules, by id: functions of the
// server (Manifest.Core) are not in it.
func (s *Service) List(ctx context.Context) ([]View, error) {
	mods := s.all()
	out := make([]View, 0, len(mods))
	for _, m := range mods {
		if m.Manifest().Core {
			continue
		}
		v, err := s.view(ctx, m)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out, nil
}

// Feature is a function of the server as shown to administrators
// (ServerFeature in the contract): a module's view without what only the
// catalogue has.
type Feature struct {
	ID           string         `json:"id"`
	Name         string         `json:"name"`
	Description  string         `json:"description"`
	State        string         `json:"state"`
	StateDetail  *string        `json:"state_detail"`
	Capabilities map[string]any `json:"capabilities"`
	Settings     []SettingView  `json:"settings"`
	Notices      []Notice       `json:"notices,omitempty"`
}

// Feature returns a function of the server; ErrNotFound for anything else.
func (s *Service) Feature(ctx context.Context, moduleID string) (Feature, error) {
	if !s.IsCore(moduleID) {
		return Feature{}, ErrNotFound
	}
	v, err := s.Get(ctx, moduleID)
	if err != nil {
		return Feature{}, err
	}
	return v.Feature(), nil
}

// Feature drops what only the catalogue shows.
func (v View) Feature() Feature {
	return Feature{ID: v.ID, Name: v.Name, Description: v.Description, State: v.State, StateDetail: v.StateDetail,
		Capabilities: v.Capabilities, Settings: v.Settings, Notices: v.Notices}
}

// Get returns one module.
func (s *Service) Get(ctx context.Context, moduleID string) (View, error) {
	m := s.find(moduleID)
	if m == nil {
		return View{}, ErrNotFound
	}
	return s.view(ctx, m)
}

// Active lists enabled, usable modules (for client navigation).
func (s *Service) Active(ctx context.Context) ([]string, error) {
	views, err := s.List(ctx)
	if err != nil {
		return nil, err
	}
	out := []string{}
	for _, v := range views {
		if v.State == "enabled" {
			out = append(out, v.ID)
		}
	}
	return out, nil
}

// Update enables, disables or configures a module. settings values are
// JSON; null deletes a value (and clears a secret).
func (s *Service) Update(ctx context.Context, moduleID string, enabled *bool, settings map[string]json.RawMessage, by *id.ID) (View, error) {
	m := s.find(moduleID)
	if m == nil {
		return View{}, ErrNotFound
	}
	man := m.Manifest()
	writes := map[string]json.RawMessage{}
	for k, raw := range settings {
		idx := slices.IndexFunc(man.Settings, func(st Setting) bool { return st.Key == k })
		if idx < 0 {
			return View{}, invalid("unknown setting %q", k)
		}
		st := man.Settings[idx]
		if len(raw) == 0 || string(raw) == "null" {
			writes[key(man.ID, k)] = nil
			continue
		}
		v, err := validate(st, raw)
		if err != nil {
			return View{}, err
		}
		if st.Type == Secret {
			sealed, err := s.sealer.Seal([]byte(v.(string)), ad(key(man.ID, k)))
			if err != nil {
				return View{}, err
			}
			v = sealed
		}
		b, _ := json.Marshal(v)
		writes[key(man.ID, k)] = b
	}
	if enabled != nil {
		if *enabled {
			if u := m.Unavailable(); u != "" {
				return View{}, &Error{"module_unavailable", 409, u}
			}
			for _, dep := range man.Requires {
				d := s.find(dep)
				if d == nil {
					return View{}, ErrDependency
				}
				if on, _, _, err := s.config(ctx, d); err != nil || !on {
					return View{}, ErrDependency
				}
			}
		}
		b, _ := json.Marshal(*enabled)
		writes[key(man.ID, "enabled")] = b
	}
	if err := s.store.Put(ctx, writes, by, time.Now().UTC()); err != nil {
		return View{}, err
	}
	on, vals, _, err := s.config(ctx, m)
	if err != nil {
		return View{}, err
	}
	m.Configure(ctx, on, vals)
	s.mu.Lock()
	delete(s.health, man.ID)
	s.mu.Unlock()
	if on && s.missing(m, vals) == "" {
		_ = s.check(ctx, m) // synchronous: the answer shows a refused key at once
	} else {
		s.publish(ctx)
	}
	return s.view(ctx, m)
}

func validate(st Setting, raw json.RawMessage) (any, error) {
	switch st.Type {
	case Bool:
		var b bool
		if json.Unmarshal(raw, &b) != nil {
			return nil, invalid("%s: a boolean is expected", st.Key)
		}
		return b, nil
	case Int:
		var n int
		if json.Unmarshal(raw, &n) != nil || (st.Min != nil && n < *st.Min) || (st.Max != nil && n > *st.Max) {
			return nil, invalid("%s: an integer within bounds is expected", st.Key)
		}
		return n, nil
	case Choice:
		var c string
		if json.Unmarshal(raw, &c) != nil || !slices.ContainsFunc(st.Choices, func(o ChoiceOption) bool { return o.Value == c }) {
			return nil, invalid("%s: not one of the choices", st.Key)
		}
		return c, nil
	default: // text, secret
		var t string
		if json.Unmarshal(raw, &t) != nil || len(t) > 4096 {
			return nil, invalid("%s: a text of at most 4096 bytes is expected", st.Key)
		}
		t = strings.TrimSpace(t)
		if t == "" {
			return nil, invalid("%s: empty value (use null to remove it)", st.Key)
		}
		return t, nil
	}
}

func (s *Service) publish(ctx context.Context) {
	if s.bus == nil {
		return
	}
	s.bus.Publish("modules", "updated", map[string]string{}, events.Audience{Admins: true})
}

// Purge erases a disabled module's data and settings, secrets included. confirm
// must repeat the module's id. record runs once the request is accepted and
// before anything is erased: a purge that cannot be recorded does not happen.
func (s *Service) Purge(ctx context.Context, moduleID, confirm string, by *id.ID, record func(context.Context) error) error {
	m := s.find(moduleID)
	if m == nil {
		return ErrNotFound
	}
	if confirm != moduleID {
		return ErrConfirm
	}
	man := m.Manifest()
	on, _, _, err := s.config(ctx, m)
	if err != nil {
		return err
	}
	_, installed := m.(Installed)
	// An installed module that cannot run shows no switch to turn off.
	if on && !(installed && m.Unavailable() != "") {
		return ErrEnabled
	}
	if record != nil {
		if err := record(ctx); err != nil {
			return err
		}
	}
	if p, ok := m.(Purger); ok {
		if err := p.Purge(ctx); err != nil {
			return err
		}
	}
	// Last: if a step above fails, the admin can ask again.
	// By exact key: module.livetv. is also the start of module.livetv.freebox.
	// The key of its pseudonyms (internal/modules/subject) goes too: a module put
	// back cannot link anyone to what it knew.
	writes := map[string]json.RawMessage{key(man.ID, "enabled"): nil, key(man.ID, "_subject"): nil, key(man.ID, "_forget"): nil}
	if man.On {
		// On by default: erased, it would turn itself back on; the « off » it was erased in stays.
		writes[key(man.ID, "enabled")] = json.RawMessage("false")
	}
	for _, st := range man.Settings {
		writes[key(man.ID, st.Key)] = nil
	}
	// Where its surfaces show (ADR 0030, surfaces.SettingsPrefix): no module
	// id has a "/", so this is its own and no other's.
	shown, err := s.store.Settings(ctx, "surface."+man.ID+"/")
	if err != nil {
		return err
	}
	for k := range shown {
		writes[k] = nil
	}
	if installed {
		// What it stored may no longer be in its manifest, or it may no longer
		// have one.
		if err := s.storedKeys(ctx, man.ID, writes); err != nil {
			return err
		}
	}
	if err := s.store.Put(ctx, writes, by, time.Now().UTC()); err != nil {
		return err
	}
	if installed {
		s.remove(man.ID)
		s.publish(ctx)
		return nil
	}
	_, vals, _, err := s.config(ctx, m)
	if err != nil {
		return err
	}
	m.Configure(ctx, false, vals)
	s.mu.Lock()
	delete(s.health, man.ID)
	delete(s.setup, man.ID)
	s.mu.Unlock()
	s.publish(ctx)
	return nil
}

// storedKeys adds to writes, as deletions, every setting of this module. A
// setting's key has no dot: x.a.b is another module than x.a.
func (s *Service) storedKeys(ctx context.Context, moduleID string, writes map[string]json.RawMessage) error {
	prefix := "module." + moduleID + "."
	stored, err := s.store.Settings(ctx, prefix)
	if err != nil {
		return err
	}
	for k := range stored {
		if !strings.Contains(strings.TrimPrefix(k, prefix), ".") {
			writes[k] = nil
		}
	}
	return nil
}

// ClearSettings erases what an earlier module with this id left, whichever way it
// went: a new installation inherits no switch and no secret.
func (s *Service) ClearSettings(ctx context.Context, moduleID string) error {
	writes := map[string]json.RawMessage{}
	if err := s.storedKeys(ctx, moduleID, writes); err != nil {
		return err
	}
	if len(writes) == 0 {
		return nil
	}
	return s.store.Put(ctx, writes, nil, time.Now().UTC())
}

// Enabled reports whether a module is enabled and usable (jobs check it).
func (s *Service) Enabled(ctx context.Context, moduleID string) bool {
	v, err := s.Get(ctx, moduleID)
	return err == nil && v.State == "enabled"
}

// ErrDisabled is returned by module features while the module is off.
var ErrDisabled = &Error{"module_disabled", 403, "this module is disabled"}

// Is reports whether err is a module error with code.
func Is(err error, code string) bool {
	var e *Error
	return errors.As(err, &e) && e.Code == code
}
