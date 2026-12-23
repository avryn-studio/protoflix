// Package notify keeps what an administrator or an account should hear of
// without looking (ADR 0034): a guardian alert, a task that failed for good,
// a new version, a download that ended. The apps read them (GET
// /api/v1/me/notifications) and show them as the system's notifications; the
// push relay will carry them the moment they happen.
//
// A notification carries a kind and its parameters, never a sentence: each
// app writes the words in its own language, as it does for errors. Each one
// has a key, so that a restart, a second look or a repeated event never tells
// the same thing twice.
package notify

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"time"

	"protoflix/server/internal/downloads"
	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/notify/outside"
	"protoflix/server/internal/platform/id"
)

// Kinds, and the parameters each one carries.
const (
	GuardianAlert   = "guardian.alert"       // administrators: kind, severity (warning, critical)
	JobFailed       = "job.failed"           // administrators: label
	UpdateAvailable = "update.available"     // administrators: version
	DownloadDone    = "download.done"        // the download's owner: name
	DownloadFailed  = "download.failed"      // the download's owner: name, code
	LinkDead        = "federation.link_dead" // the link's account: name (the other server), since (RFC 3339)
	AdviceReceived  = "advice.received"      // who was advised a title: from (the account's name)
	WishArrived     = "wish.arrived"         // whose wish it was: name (the title they wished for), item (its id)
	// The « Demandes » module (ADR 0071): title, year and season (a number, absent for a film or a whole series) each time.
	RequestNew      = "request.new"      // administrators: from (the account's name) too
	RequestAccepted = "request.accepted" // who asked
	RequestRefused  = "request.refused"  // who asked
	TitleArrived    = "title.arrived"    // who waited for it, once it can open it: item too
	// DestinationSetAside: administrators: name (theirs), service, reason. Nothing goes to this
	// outside destination any more (package outside).
	DestinationSetAside = "destination.set_aside"
	// ErrorsRepeated: see errors.go.
)

// OutsideKinds are the kinds an administrator may send elsewhere.
var OutsideKinds = []string{GuardianAlert, JobFailed, ErrorsRepeated, UpdateAvailable, DownloadDone, DownloadFailed, RequestNew}

// Keep is how long a notification stays readable: an app that was off for a
// month learns of the rest by opening its pages.
const Keep = 30 * 24 * time.Hour

// Notification is one thing to hear of.
type Notification struct {
	ID      id.ID
	Account *id.ID // nil: every administrator
	Kind    string
	Params  map[string]string
	Key     string // the same event never twice
	At      time.Time
	// Outside is what may be told outside the house (Discord, a webhook…), chosen kind by kind:
	// never a path, nor anything of a private space. nil: nothing. Not kept.
	Outside map[string]string
}

// Store keeps notifications.
type Store interface {
	// Add keeps n, unless a notification with its key exists: then it reports false.
	Add(ctx context.Context, n Notification) (bool, error)
	// List returns, newest first, what the account hears of after the given one (Nil: from the newest).
	List(ctx context.Context, account id.ID, admin bool, after id.ID, limit int) ([]Notification, error)
	Purge(ctx context.Context, before time.Time) (int64, error)
}

// Alert is a guardian alert as the guardian lists them.
type Alert struct{ ID, Kind, Severity string }

// Options wire the service to what it follows.
type Options struct {
	Store Store
	Bus   *events.Bus
	// Guardian lists the open alerts; read again at each guardian.updated.
	Guardian func(ctx context.Context) ([]Alert, error)
	// Update returns the state of the updates and the version on offer.
	Update func() (state, version string)
	// Errors lists the groups of recent errors, read every minute for the
	// repeated-error alert.
	Errors func() []ErrorGroup
	// Targets keeps the phones registered for push; Pusher sends to them. Both
	// nil: no push, the apps' periodic check only.
	Targets Targets
	Pusher  *Pusher
	// Outside tells the administrator's own destinations; it must not wait. nil: none.
	Outside func(outside.Event)
	Logger  *slog.Logger
	Now     func() time.Time
}

// Service follows the server and keeps the notifications.
type Service struct {
	o       Options
	repeats repeats
}

// New returns a service; Run starts it.
func New(o Options) *Service {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{o: o}
}

// Add keeps a notification (its ID and time are set here). A key already
// used is no error: it was told already.
func (s *Service) Add(ctx context.Context, n Notification) error {
	if n.Key == "" || n.Kind == "" {
		return errors.New("notify: a notification needs a kind and a key")
	}
	n.At = s.o.Now().UTC()
	n.ID = id.NewAt(n.At)
	if n.Params == nil {
		n.Params = map[string]string{}
	}
	added, err := s.o.Store.Add(ctx, n)
	if err != nil || !added {
		return err
	}
	if s.o.Bus != nil {
		// The open pages read their list again.
		s.o.Bus.Publish("notifications", "changed", struct{}{}, events.Audience{Account: n.Account, Admins: n.Account == nil})
	}
	if s.o.Outside != nil && n.Outside != nil {
		s.o.Outside(outside.Event{ID: id.Encode(id.Notification, n.ID), Kind: n.Kind, Params: n.Outside, Account: n.Account, At: n.At})
	}
	if s.o.Pusher == nil {
		return nil
	}
	// Beside the request or the event that caused it, not inside: a slow relay delays nobody.
	go func() {
		push, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		s.o.Pusher.Push(push, n)
	}()
	return nil
}

// Errors of the registration.
var (
	ErrNoDevice = errors.New("notify: this session is tied to no device")
	ErrBadPush  = errors.New("notify: a handle and a 32-byte key are needed")
	ErrNoPush   = errors.New("notify: push is off on this server")
)

// Register ties the session's device to a relay handle and the key its
// notifications will be encrypted with. A new registration replaces the old.
func (s *Service) Register(ctx context.Context, p identity.Principal, handle string, key []byte) error {
	if s.o.Targets == nil {
		return ErrNoPush
	}
	if p.DeviceID == id.Nil {
		return ErrNoDevice
	}
	if len(handle) < 8 || len(handle) > 200 || len(key) != 32 {
		return ErrBadPush
	}
	return s.o.Targets.Put(ctx, Target{Device: p.DeviceID, Account: p.AccountID, Handle: handle, Key: key})
}

// Unregister stops push to the session's device.
func (s *Service) Unregister(ctx context.Context, p identity.Principal) error {
	if s.o.Targets == nil || p.DeviceID == id.Nil {
		return nil
	}
	return s.o.Targets.Remove(ctx, p.DeviceID)
}

// PushOn says whether this server sends through a relay.
func (s *Service) PushOn() bool { return s.o.Pusher != nil }

// View is a notification as the API gives it.
type View struct {
	ID     string            `json:"id"`
	Kind   string            `json:"kind"`
	Params map[string]string `json:"params"`
	At     time.Time         `json:"at"`
}

// ErrBadCursor refuses an `after` that is not a notification id.
var ErrBadCursor = errors.New("notify: after is not a notification id")

// List returns what p hears of, newest first, after the notification `after`
// ("" for the newest ones). An administrator signed in by quick code does not
// hear the administration's until the password is confirmed.
func (s *Service) List(ctx context.Context, p identity.Principal, after string, limit int) ([]View, error) {
	cursor := id.Nil
	if after != "" {
		c, err := id.Decode(id.Notification, after)
		if err != nil {
			return nil, ErrBadCursor
		}
		cursor = c
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	list, err := s.o.Store.List(ctx, p.AccountID, p.IsAdmin(), cursor, limit)
	if err != nil {
		return nil, err
	}
	out := make([]View, 0, len(list))
	for _, n := range list {
		out = append(out, View{ID: id.Encode(id.Notification, n.ID), Kind: n.Kind, Params: n.Params, At: n.At})
	}
	return out, nil
}

// Run follows the event bus until ctx ends, looks at the updates every ten
// minutes, and forgets what is older than Keep once a day.
func (s *Service) Run(ctx context.Context) {
	updates := time.NewTicker(10 * time.Minute)
	defer updates.Stop()
	purge := time.NewTicker(24 * time.Hour)
	defer purge.Stop()
	errs := time.NewTicker(time.Minute)
	defer errs.Stop()
	s.purge(ctx) // a machine turned off each night never runs a whole day
	s.checkUpdate(ctx)
	s.checkGuardian(ctx)
	for ctx.Err() == nil {
		var sub *events.Subscription
		if s.o.Bus != nil {
			sub, _, _ = s.o.Bus.Subscribe(0)
		}
		s.follow(ctx, sub, updates.C, purge.C, errs.C)
		if sub != nil {
			sub.Close()
		}
		// Dropped for falling behind: what was missed is read again from its source.
		s.checkGuardian(ctx)
		select {
		case <-ctx.Done():
		case <-time.After(time.Second):
		}
	}
}

func (s *Service) purge(ctx context.Context) {
	if n, err := s.o.Store.Purge(ctx, s.o.Now().Add(-Keep)); err != nil {
		s.o.Logger.WarnContext(ctx, "notify: purge failed", slog.Any("error", err))
	} else if n > 0 {
		s.o.Logger.InfoContext(ctx, "notify: old notifications forgotten", slog.Int64("count", n))
	}
}

func (s *Service) follow(ctx context.Context, sub *events.Subscription, updates, purge, errs <-chan time.Time) {
	var evs <-chan events.Event
	if sub != nil {
		evs = sub.C()
	}
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-evs:
			if !ok {
				return
			}
			s.handle(ctx, ev)
		case <-updates:
			s.checkUpdate(ctx)
		case <-errs:
			s.checkErrors(ctx)
		case <-purge:
			s.purge(ctx)
		}
	}
}

func (s *Service) handle(ctx context.Context, ev events.Event) {
	switch {
	case ev.Topic == "jobs" && ev.Type == "updated":
		j, ok := ev.Data.(jobs.View)
		// A download says it itself, to its owner; other work only once it gave up.
		if !ok || (j.State != jobs.StateFailed && j.State != jobs.StateDeadLetter) || j.Type == "downloads.fetch" {
			return
		}
		n := Notification{Kind: JobFailed, Params: map[string]string{"label": j.Label}, Key: "job:" + j.ID + ":" + strconv.Itoa(j.Attempts)}
		// Told to whom the event was: a job on someone's private space is theirs alone, not the
		// administrators' (audit V1, 7.5).
		if !ev.Audience.Admins {
			if ev.Audience.Account == nil {
				return
			}
			acc := *ev.Audience.Account
			n.Account = &acc
		} else {
			// Its label may hold a path or a title: outside, the kind of task is enough.
			n.Outside = map[string]string{"type": j.Type}
		}
		s.add(ctx, n)
	case ev.Topic == "downloads" && ev.Type == "updated":
		d, ok := ev.Data.(downloads.View)
		if !ok || ev.Audience.Account == nil {
			return
		}
		owner := *ev.Audience.Account
		// Into someone's private space (the administrators do not hear of it): nothing outside.
		told := func(p map[string]string) map[string]string {
			if !ev.Audience.Admins {
				return nil
			}
			return p
		}
		switch d.State {
		case downloads.Completed:
			s.add(ctx, Notification{Account: &owner, Kind: DownloadDone, Params: map[string]string{"name": d.Name}, Key: "download:" + d.ID + ":done",
				Outside: told(map[string]string{"name": d.Name})})
		case downloads.Failed:
			code, _ := d.Error["code"].(string)
			s.add(ctx, Notification{Account: &owner, Kind: DownloadFailed, Params: map[string]string{"name": d.Name, "code": code}, Key: "download:" + d.ID + ":failed",
				Outside: told(map[string]string{"name": d.Name, "code": code})})
		}
	case ev.Topic == "guardian" && ev.Type == "updated":
		s.checkGuardian(ctx)
	}
}

// checkGuardian tells each open alert that matters once: the guardian's event
// says only that something changed.
func (s *Service) checkGuardian(ctx context.Context) {
	if s.o.Guardian == nil {
		return
	}
	alerts, err := s.o.Guardian(ctx)
	if err != nil {
		s.o.Logger.WarnContext(ctx, "notify: guardian alerts unread", slog.Any("error", err))
		return
	}
	for _, a := range alerts {
		if a.Severity != "warning" && a.Severity != "critical" {
			continue
		}
		what := map[string]string{"kind": a.Kind, "severity": a.Severity}
		s.add(ctx, Notification{Kind: GuardianAlert, Params: what, Key: "guardian:" + a.ID, Outside: what})
	}
}

func (s *Service) checkUpdate(ctx context.Context) {
	if s.o.Update == nil {
		return
	}
	if state, version := s.o.Update(); state == "available" && version != "" {
		what := map[string]string{"version": version}
		s.add(ctx, Notification{Kind: UpdateAvailable, Params: what, Key: "update:" + version, Outside: what})
	}
}

func (s *Service) add(ctx context.Context, n Notification) {
	if err := s.Add(ctx, n); err != nil {
		s.o.Logger.WarnContext(ctx, "notify: not kept", slog.String("kind", n.Kind), slog.Any("error", err))
	}
}
