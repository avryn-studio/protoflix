// Package outside tells the notifications elsewhere than in ProtoFlix (ADR
// 0034): Discord, Telegram, ntfy, and a signed webhook (Home Assistant). The
// administrator adds the destinations and chooses what each one hears.
//
// Nothing here may slow the server: Tell hands an event over and returns, each
// destination has its own queue, and a service that does not answer is tried
// again a few times, then set aside until the administrator sees to it.
//
// What leaves is chosen by the caller (Event.Params), never the notification
// itself: a path, a private library or a protected account's titles stay here.
package outside

import (
	"context"
	"errors"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// Kind is a service.
type Kind string

// Kinds.
const (
	Discord  Kind = "discord"
	Telegram Kind = "telegram"
	Ntfy     Kind = "ntfy"
	Webhook  Kind = "webhook"
)

// Limits.
const (
	maxDestinations = 20
	maxName         = 64
	// maxQueued bounds what waits for one destination: beyond, the oldest goes.
	maxQueued = 50
	// maxWaiting bounds what waits to be given to the destinations.
	maxWaiting = 256
)

// Event is one thing to tell, with only what may leave the house.
type Event struct {
	ID     string // the notification's id: the same for every try and every destination
	Kind   string
	Params map[string]string
	// Account whose doing it is: a protected one's titles are not told (Options.Protected).
	Account *id.ID
	At      time.Time
}

// Secret is what a destination needs to be reached. Sealed at rest, never
// given back by the API, never logged.
type Secret struct {
	URL   string `json:"url,omitempty"`
	Token string `json:"token,omitempty"`
	Chat  string `json:"chat,omitempty"`
	Key   string `json:"key,omitempty"` // what a webhook is signed with
}

// Destination is a place the administrator chose.
type Destination struct {
	ID         id.ID
	Kind       Kind
	Name       string
	Events     []string
	Local      bool // on the home's network, and only there
	Enabled    bool
	Secret     Secret
	Unreadable bool // the server's key changed: the address must be given again
	Revision   int64
	ErrorCode  string // not empty: set aside
	ErrorAt    *time.Time
	LastSentAt *time.Time
	CreatedAt  time.Time
}

// Store keeps the destinations. Get returns ErrNotFound for an unknown one.
type Store interface {
	List(ctx context.Context) ([]Destination, error)
	Get(ctx context.Context, destination id.ID) (Destination, error)
	Create(ctx context.Context, d Destination) error
	// Update replaces d if its revision is still d.Revision, and grows it; false otherwise.
	Update(ctx context.Context, d Destination) (bool, error)
	Delete(ctx context.Context, destination id.ID) error
	// SetAside keeps why nothing goes there any more, if the destination is still at revision.
	SetAside(ctx context.Context, destination id.ID, revision int64, code string, at time.Time) (bool, error)
	// Sent keeps when something last arrived, and clears the error.
	Sent(ctx context.Context, destination id.ID, revision int64, at time.Time) error
}

// Error is a refusal the administrator can act on.
type Error struct {
	Code   string
	Msg    string
	Status int
}

func (e *Error) Error() string     { return e.Msg }
func (e *Error) ErrorCode() string { return e.Code }
func (e *Error) HTTPStatus() int   { return e.Status }

func invalid(code, msg string) *Error {
	return &Error{Code: code, Msg: msg, Status: http.StatusUnprocessableEntity}
}

// Refusals.
var (
	ErrNotFound     = &Error{Code: "not_found", Msg: "no such destination", Status: http.StatusNotFound}
	errForbidden    = &Error{Code: "forbidden", Msg: "administrators only", Status: http.StatusForbidden}
	errChanged      = &Error{Code: "destination_changed", Msg: "this destination was changed meanwhile", Status: http.StatusConflict}
	errTooMany      = &Error{Code: "destination_limit", Msg: "at most 20 destinations", Status: http.StatusConflict}
	errBadKind      = invalid("destination_kind_invalid", "kind: discord, telegram, ntfy or webhook")
	errBadName      = invalid("destination_name_invalid", "name: 1 to 64 characters")
	errBadEvents    = invalid("destination_events_invalid", "events: at least one, among the known ones")
	errBadURL       = invalid("destination_url_invalid", "this address is not one of this service")
	errNeedsHTTPS   = invalid("destination_url_needs_https", "http is for an address of the home's network only")
	errBadToken     = invalid("destination_token_invalid", "this token does not look like one")
	errBadChat      = invalid("destination_chat_invalid", "chat: a number, or @ and the channel's name")
	errLocalRefused = invalid("destination_local_refused", "this service is on the Internet, not on the home's network")
)

// Options wire the service.
type Options struct {
	Store Store
	// Events are the kinds that may be chosen.
	Events []string
	// Locale is the server's language, for the sentences.
	Locale func(ctx context.Context) string
	// Protected says an account whose titles are not told outside. Unsure: protected.
	Protected func(ctx context.Context, account id.ID) (bool, error)
	// OnSetAside is told once when a destination is set aside.
	OnSetAside func(ctx context.Context, d Destination)
	// Retries are the pauses before each new try (default 10 s, 1, 5 and 30 min).
	Retries []time.Duration
	// Pause spaces two messages to one destination (default 1 s).
	Pause time.Duration
	// Timeout bounds one try (default 10 s).
	Timeout time.Duration
	Logger  *slog.Logger
	Now     func() time.Time
	// RoundTripper replaces the network (tests only: no message to the real services).
	RoundTripper http.RoundTripper
}

// Service keeps the destinations and sends to them.
type Service struct {
	o  Options
	in chan Event

	mu    sync.Mutex
	lanes map[id.ID]*lane
}

// lane is what waits for one destination.
type lane struct {
	queue []Event
	wake  chan struct{} // the destination changed: try now, from the start
}

// New returns a service; Run sends.
func New(o Options) *Service {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Retries == nil {
		o.Retries = []time.Duration{10 * time.Second, time.Minute, 5 * time.Minute, 30 * time.Minute}
	}
	if o.Pause <= 0 {
		o.Pause = time.Second
	}
	if o.Timeout <= 0 {
		o.Timeout = 10 * time.Second
	}
	return &Service{o: o, in: make(chan Event, maxWaiting), lanes: map[id.ID]*lane{}}
}

// Tell hands an event over. It never waits: too many at once, and this one is
// dropped (it stays readable in ProtoFlix).
func (s *Service) Tell(e Event) {
	e.Params = maps.Clone(e.Params)
	select {
	case s.in <- e:
	default:
		s.o.Logger.Warn("notify outside: too many events at once, one not sent", slog.String("kind", e.Kind))
	}
}

// Run gives each event to the destinations that want it, until ctx ends.
func (s *Service) Run(ctx context.Context) {
	var lanes sync.WaitGroup
	defer lanes.Wait()
	for {
		select {
		case <-ctx.Done():
			return
		case e := <-s.in:
			s.share(ctx, &lanes, e)
		}
	}
}

func (s *Service) share(ctx context.Context, lanes *sync.WaitGroup, e Event) {
	all, err := s.o.Store.List(ctx)
	if err != nil {
		s.o.Logger.WarnContext(ctx, "notify outside: destinations unread", slog.Any("error", err))
		return
	}
	all = slices.DeleteFunc(all, func(d Destination) bool { return !d.takes(e.Kind) })
	if len(all) == 0 {
		return
	}
	if e.Account != nil {
		protected, err := true, error(nil)
		if s.o.Protected != nil {
			protected, err = s.o.Protected(ctx, *e.Account)
		}
		if protected || err != nil {
			delete(e.Params, "name")
		}
	}
	for _, d := range all {
		s.enqueue(ctx, lanes, d.ID, e)
	}
}

// takes: this destination hears of this kind, now.
func (d Destination) takes(kind string) bool {
	return d.Enabled && d.ErrorCode == "" && slices.Contains(d.Events, kind)
}

func (s *Service) enqueue(ctx context.Context, lanes *sync.WaitGroup, dest id.ID, e Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.lanes[dest]
	if l == nil {
		l = &lane{wake: make(chan struct{}, 1)}
		s.lanes[dest] = l
		lanes.Go(func() { s.drain(ctx, dest, l) })
	}
	if len(l.queue) >= maxQueued {
		l.queue = l.queue[1:]
		s.o.Logger.WarnContext(ctx, "notify outside: queue full, its oldest message dropped", slog.String("destination", id.Encode(id.NotifyDestination, dest)))
	}
	l.queue = append(l.queue, e)
}

// drain sends what waits for one destination, in order, then ends.
func (s *Service) drain(ctx context.Context, dest id.ID, l *lane) {
	for {
		s.mu.Lock()
		if len(l.queue) == 0 || ctx.Err() != nil {
			delete(s.lanes, dest)
			s.mu.Unlock()
			return
		}
		e := l.queue[0]
		l.queue = l.queue[1:]
		s.mu.Unlock()
		if !s.deliver(ctx, dest, l, e) {
			s.mu.Lock()
			delete(s.lanes, dest)
			s.mu.Unlock()
			return
		}
	}
}

// deliver sends one event, trying again a bounded number of times. False: the
// destination is gone, stopped or set aside, and what waits for it goes too.
func (s *Service) deliver(ctx context.Context, dest id.ID, l *lane, e Event) bool {
	log := s.o.Logger.With(slog.String("destination", id.Encode(id.NotifyDestination, dest)), slog.String("kind", e.Kind))
	for try := 0; ; try++ {
		// Read again each time: it may have been corrected, stopped or removed.
		d, err := s.o.Store.Get(ctx, dest)
		if errors.Is(err, ErrNotFound) || ctx.Err() != nil {
			return false
		}
		if err != nil {
			log.WarnContext(ctx, "notify outside: destination unread", slog.Any("error", err))
			return true
		}
		if !d.Enabled || d.ErrorCode != "" {
			return false
		}
		if !d.takes(e.Kind) {
			return true
		}
		f := s.send(ctx, d, e)
		if f == nil {
			if err := s.o.Store.Sent(ctx, dest, d.Revision, s.o.Now()); err != nil && ctx.Err() == nil {
				log.WarnContext(ctx, "notify outside: sending time not kept", slog.Any("error", err))
			}
			return s.pause(ctx, s.o.Pause, nil) != stopped
		}
		if ctx.Err() != nil {
			return false
		}
		// The code alone: the cause could quote the address.
		log.WarnContext(ctx, "notify outside: not sent", slog.String("reason", f.code), slog.Int("try", try+1))
		if f.final || try >= len(s.o.Retries) {
			aside, err := s.o.Store.SetAside(ctx, dest, d.Revision, f.code, s.o.Now())
			if err != nil {
				log.WarnContext(ctx, "notify outside: destination not set aside", slog.Any("error", err))
				return false
			}
			if !aside { // corrected meanwhile: the new address has its own tries
				try = -1
				continue
			}
			if s.o.OnSetAside != nil {
				d.ErrorCode = f.code
				s.o.OnSetAside(ctx, d)
			}
			return false
		}
		switch s.pause(ctx, max(s.o.Retries[try], f.after), l.wake) {
		case stopped:
			return false
		case woken:
			try = -1
		}
	}
}

type pauseEnd int

const (
	elapsed pauseEnd = iota
	woken
	stopped
)

func (s *Service) pause(ctx context.Context, d time.Duration, wake <-chan struct{}) pauseEnd {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
		return elapsed
	case <-wake:
		return woken
	case <-ctx.Done():
		return stopped
	}
}

func (s *Service) wake(dest id.ID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l := s.lanes[dest]; l != nil {
		select {
		case l.wake <- struct{}{}:
		default:
		}
	}
}

// ---------- The administrator's side ----------

// View is a destination as the API gives it: neither its address nor its tokens.
type View struct {
	ID           string     `json:"id"`
	Kind         Kind       `json:"kind"`
	Name         string     `json:"name"`
	Events       []string   `json:"events"`
	LocalNetwork bool       `json:"local_network"`
	Enabled      bool       `json:"enabled"`
	HasToken     bool       `json:"has_token"`
	State        string     `json:"state"` // ok, set_aside
	Error        string     `json:"error"` // why it was set aside
	ErrorAt      *time.Time `json:"error_at"`
	LastSentAt   *time.Time `json:"last_sent_at"`
	CreatedAt    time.Time  `json:"created_at"`
}

func (d Destination) view() View {
	v := View{ID: id.Encode(id.NotifyDestination, d.ID), Kind: d.Kind, Name: d.Name, Events: d.Events, LocalNetwork: d.Local, Enabled: d.Enabled,
		HasToken: d.Secret.Token != "", State: "ok", Error: d.ErrorCode, ErrorAt: d.ErrorAt, LastSentAt: d.LastSentAt, CreatedAt: d.CreatedAt}
	if v.Events == nil {
		v.Events = []string{}
	}
	if d.ErrorCode != "" {
		v.State = "set_aside"
	}
	return v
}

// Input is what the administrator gives. When changing a destination, what is
// left out (nil) stays; Kind never changes.
type Input struct {
	Kind         Kind      `json:"kind"`
	Name         *string   `json:"name"`
	Events       *[]string `json:"events"`
	LocalNetwork *bool     `json:"local_network"`
	Enabled      *bool     `json:"enabled"`
	URL          *string   `json:"url"`
	Token        *string   `json:"token"`
	Chat         *string   `json:"chat"`
	// RenewSecret gives a webhook a new signing secret.
	RenewSecret bool `json:"renew_secret"`
}

// Events are the kinds that may be chosen.
func (s *Service) Events() []string { return slices.Clone(s.o.Events) }

// List returns the destinations, oldest first.
func (s *Service) List(ctx context.Context, p identity.Principal) ([]View, error) {
	if !p.IsAdmin() {
		return nil, errForbidden
	}
	all, err := s.o.Store.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(all))
	for _, d := range all {
		out = append(out, d.view())
	}
	return out, nil
}

// Create adds a destination. secret is what a webhook is signed with, given this once.
func (s *Service) Create(ctx context.Context, p identity.Principal, in Input) (v View, secret string, err error) {
	if !p.IsAdmin() {
		return View{}, "", errForbidden
	}
	all, err := s.o.Store.List(ctx)
	if err != nil {
		return View{}, "", err
	}
	if len(all) >= maxDestinations {
		return View{}, "", errTooMany
	}
	now := s.o.Now().UTC()
	d := Destination{ID: id.NewAt(now), Kind: in.Kind, Enabled: true, Revision: 1, CreatedAt: now}
	if secret, err = s.apply(&d, in); err != nil {
		return View{}, "", err
	}
	if err := s.o.Store.Create(ctx, d); err != nil {
		return View{}, "", err
	}
	return d.view(), secret, nil
}

// Update changes a destination. A new address, or turning it on again, gives
// one set aside another chance. secret is set when a webhook got a new one.
func (s *Service) Update(ctx context.Context, p identity.Principal, destination string, in Input) (v View, secret string, err error) {
	d, err := s.get(ctx, p, destination)
	if err != nil {
		return View{}, "", err
	}
	if in.Kind != "" && in.Kind != d.Kind {
		return View{}, "", errBadKind
	}
	before, on, local := d.Secret, d.Enabled, d.Local
	if secret, err = s.apply(&d, in); err != nil {
		return View{}, "", err
	}
	if d.Secret != before || d.Local != local || d.Enabled && !on {
		d.ErrorCode, d.ErrorAt = "", nil
	}
	ok, err := s.o.Store.Update(ctx, d)
	if err != nil {
		return View{}, "", err
	}
	if !ok {
		return View{}, "", errChanged
	}
	s.wake(d.ID)
	return d.view(), secret, nil
}

// Delete forgets a destination and what waits for it.
func (s *Service) Delete(ctx context.Context, p identity.Principal, destination string) error {
	d, err := s.get(ctx, p, destination)
	if err != nil {
		return err
	}
	if err := s.o.Store.Delete(ctx, d.ID); err != nil {
		return err
	}
	s.wake(d.ID)
	return nil
}

// TestKind is the kind of a trial message.
const TestKind = "test"

// Test sends a trial message now, once, and returns why it did not arrive (""
// when it did). One that arrives puts a destination set aside back to work.
func (s *Service) Test(ctx context.Context, p identity.Principal, destination string) (reason string, err error) {
	d, err := s.get(ctx, p, destination)
	if err != nil {
		return "", err
	}
	now := s.o.Now().UTC()
	if f := s.send(ctx, d, Event{ID: id.Encode(id.Notification, id.NewAt(now)), Kind: TestKind, At: now}); f != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return f.code, nil
	}
	if err := s.o.Store.Sent(ctx, d.ID, d.Revision, now); err != nil {
		return "", err
	}
	s.wake(d.ID)
	return "", nil
}

func (s *Service) get(ctx context.Context, p identity.Principal, destination string) (Destination, error) {
	if !p.IsAdmin() {
		return Destination{}, errForbidden
	}
	did, err := id.Decode(id.NotifyDestination, destination)
	if err != nil {
		return Destination{}, ErrNotFound
	}
	return s.o.Store.Get(ctx, did)
}

// apply puts what was given into d and checks the whole.
func (s *Service) apply(d *Destination, in Input) (secret string, err error) {
	if !slices.Contains([]Kind{Discord, Telegram, Ntfy, Webhook}, d.Kind) {
		return "", errBadKind
	}
	if in.Name != nil {
		d.Name = clean(*in.Name, maxName+1)
	}
	if n := utf8.RuneCountInString(d.Name); n == 0 || n > maxName {
		return "", errBadName
	}
	if in.Events != nil {
		d.Events = slices.Compact(slices.Sorted(slices.Values(*in.Events)))
	}
	if len(d.Events) == 0 || slices.ContainsFunc(d.Events, func(k string) bool { return !slices.Contains(s.o.Events, k) }) {
		return "", errBadEvents
	}
	if in.Enabled != nil {
		d.Enabled = *in.Enabled
	}
	if in.LocalNetwork != nil {
		d.Local = *in.LocalNetwork
	}
	old := d.Secret.URL
	for _, f := range []struct {
		to   *string
		from *string
	}{{&d.Secret.URL, in.URL}, {&d.Secret.Token, in.Token}, {&d.Secret.Chat, in.Chat}} {
		if f.from != nil {
			*f.to = strings.TrimSpace(*f.from)
		}
	}
	// A token is for the server it was given for: it never follows the address elsewhere by itself.
	if in.Token == nil && old != "" && !sameOrigin(old, d.Secret.URL) {
		d.Secret.Token = ""
	}
	if err := checkAddress(d); err != nil {
		return "", err
	}
	if d.Kind == Webhook && (d.Secret.Key == "" || in.RenewSecret) {
		d.Secret.Key = newKey()
		secret = d.Secret.Key
	}
	return secret, nil
}
