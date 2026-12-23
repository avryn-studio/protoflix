// Package remote lets a phone send a title to a TV and drive it (ADR 0044).
//
// Nothing goes from the phone to the TV directly: the TV announces itself
// and its state to the server, which relays them to the accounts allowed to
// drive it; a phone's commands are relayed to the TV through the event
// stream, to that device only. Presence and state live in memory; only the
// TV's "Accept" for another account is written down (remote_grants).
package remote

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"encoding/json"
	"log/slog"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/remote/androidtv"
)

const (
	// PresenceTTL: a TV that has not announced itself for this long is gone.
	// It announces itself every 30 s.
	PresenceTTL = 75 * time.Second
	// RequestTTL: how long the TV shows "X wants to drive this TV".
	RequestTTL = 60 * time.Second
	// MaxState bounds what a TV says of itself.
	MaxState = 16 << 10
	// maxTVs bounds the TVs held in memory.
	maxTVs = 512
	// Commands per second an account may send (arrows held down included).
	commandsPerSecond = 20
)

// Errors carry their API code and status (httpapi.CodedError).
type Error struct {
	Code   string
	Status int
	Msg    string
}

func (e *Error) Error() string                   { return e.Msg }
func (e *Error) ErrorCode() string               { return e.Code }
func (e *Error) HTTPStatus() int                 { return e.Status }
func newErr(status int, code, msg string) *Error { return &Error{Code: code, Status: status, Msg: msg} }

var (
	ErrUnreachable = newErr(http.StatusNotFound, "device_unreachable", "This TV is not reachable: ProtoFlix is not running on it, or it is off")
	ErrNoRequest   = newErr(http.StatusNotFound, "not_found", "No such request, or it has expired")
	ErrInvalid     = func(msg string) *Error { return newErr(http.StatusUnprocessableEntity, "validation_failed", msg) }
	ErrRateLimited = newErr(http.StatusTooManyRequests, "rate_limited", "Too many commands")
	ErrSelf        = newErr(http.StatusUnprocessableEntity, "validation_failed", "A device cannot drive itself")
	ErrTVTooOld    = newErr(http.StatusConflict, "tv_too_old", "ProtoFlix on this TV must be updated to play with your own account")
	ErrRefused     = newErr(http.StatusForbidden, "refused", "This TV refused; ask again later")
)

// RefusedFor: after a "Refuse", the same account cannot ask the same TV again for this long, so that
// nobody gets a grant by asking until someone presses OK out of habit (audit V1, 6.5).
const RefusedFor = time.Hour

// Grant is another account a TV has accepted.
type Grant struct {
	Account     id.ID
	AccountName string
	CreatedAt   time.Time
}

// Store keeps the TVs' "Accept" and reads device names. A grant is the TV account's (by): another
// account signed in on the same TV did not accept anyone (audit V1, 6.5).
type Store interface {
	Granted(ctx context.Context, device, by id.ID) ([]id.ID, error)
	Grant(ctx context.Context, device, account, by id.ID, at time.Time) error
	Revoke(ctx context.Context, device, account, by id.ID) (bool, error)
	Grants(ctx context.Context, device, by id.ID) ([]Grant, error)
	DeviceName(ctx context.Context, device id.ID) (string, error)
	// KnownTVs lists the TVs an account is signed in on, or is accepted on.
	KnownTVs(ctx context.Context, account id.ID, since time.Time) ([]KnownTV, error)
}

// KnownTV is a TV an account has the use of, on or off.
type KnownTV struct {
	Device      id.ID
	Name        string
	AccountName string
	SameAccount bool
	SeenAt      time.Time
}

// knownFor: a TV not seen for this long is no longer offered as "off".
const knownFor = 60 * 24 * time.Hour

// AsMe, in a play command's As: with the sender's own account, not the TV's.
const AsMe = "me"

// Command is what a phone asks a TV to do. Only the fields of its type are set.
type Command struct {
	Type       string   `json:"type"`
	ItemID     string   `json:"item_id,omitempty"`
	ParentID   string   `json:"parent_id,omitempty"`
	ChannelID  string   `json:"channel_id,omitempty"`
	ItemIDs    []string `json:"item_ids,omitempty"`
	Index      *int     `json:"index,omitempty"`
	PositionMs *int64   `json:"position_ms,omitempty"`
	DeltaMs    *int64   `json:"delta_ms,omitempty"`
	Track      string   `json:"track,omitempty"`
	Level      *int     `json:"level,omitempty"`
	Step       string   `json:"step,omitempty"`
	Key        string   `json:"key,omitempty"`
	// As, for play: "me" plays with the sender's account (resume point, history); empty or "tv",
	// with the account signed in on the TV.
	As string `json:"as,omitempty"`
	// UpNext, for play: a series sent without choosing an episode. The server sends the one the TV's
	// account is at; item_id, the sender's, is played when there is none.
	UpNext bool `json:"up_next,omitempty"`
	// Text, for text: the whole content of the field open on the TV, or what to search when none is;
	// Submit, its Enter. Passed on, never kept nor logged.
	Text   *string `json:"text,omitempty"`
	Submit bool    `json:"submit,omitempty"`
	// System, for key, text and listen: to the TV itself, whatever app is in front (system.go).
	System bool `json:"system,omitempty"`
}

// maxText bounds what a phone types on a TV, in characters.
const maxText = 500

var (
	publicID = regexp.MustCompile(`^[a-z]{3}_[0-9A-Z]{26}$`)
	trackID  = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,64}$`)
	keys     = map[string]bool{"up": true, "down": true, "left": true, "right": true, "ok": true, "back": true, "home": true, "menu": true}
	steps    = map[string]bool{"up": true, "down": true, "mute": true, "unmute": true}
	simple   = map[string]bool{"pause": true, "resume": true, "toggle": true, "stop": true, "next": true, "previous": true}
)

// Validate checks a command before it leaves for a TV.
func (c Command) Validate() error {
	switch c.Type {
	case "play":
		if !publicID.MatchString(c.ItemID) {
			return ErrInvalid("play: item_id expected")
		}
		if c.ParentID != "" && !publicID.MatchString(c.ParentID) {
			return ErrInvalid("play: invalid parent_id")
		}
		if c.As != "" && c.As != "tv" && c.As != AsMe {
			return ErrInvalid("play: as is tv or me")
		}
		if c.PositionMs != nil && *c.PositionMs < 0 {
			return ErrInvalid("position_ms: must be positive")
		}
	case "play_channel":
		if !publicID.MatchString(c.ChannelID) {
			return ErrInvalid("play_channel: channel_id expected")
		}
	case "play_music":
		if len(c.ItemIDs) == 0 || len(c.ItemIDs) > 500 {
			return ErrInvalid("play_music: 1 to 500 item_ids expected")
		}
		for _, s := range c.ItemIDs {
			if !publicID.MatchString(s) {
				return ErrInvalid("play_music: invalid item id")
			}
		}
		if c.Index != nil && (*c.Index < 0 || *c.Index >= len(c.ItemIDs)) {
			return ErrInvalid("play_music: index out of the queue")
		}
	case "seek":
		if (c.PositionMs == nil) == (c.DeltaMs == nil) {
			return ErrInvalid("seek: position_ms or delta_ms expected")
		}
		if c.PositionMs != nil && *c.PositionMs < 0 {
			return ErrInvalid("position_ms: must be positive")
		}
	case "audio", "subtitles":
		if !trackID.MatchString(c.Track) {
			return ErrInvalid(c.Type + ": track expected")
		}
	case "volume":
		if (c.Level == nil) == (c.Step == "") {
			return ErrInvalid("volume: level or step expected")
		}
		if c.Level != nil && (*c.Level < 0 || *c.Level > 100) {
			return ErrInvalid("volume: level from 0 to 100")
		}
		if c.Step != "" && !steps[c.Step] {
			return ErrInvalid("volume: step is up, down, mute or unmute")
		}
	case "listen":
		if !c.System {
			return ErrInvalid("listen: only with system")
		}
	case "key":
		if c.System {
			if _, ok := androidtv.Keys[c.Key]; !ok {
				return ErrInvalid("key: unknown key")
			}
			return nil
		}
		if !keys[c.Key] {
			return ErrInvalid("key: unknown key")
		}
	case "text":
		if c.Text == nil || utf8.RuneCountInString(*c.Text) > maxText || strings.ContainsFunc(*c.Text, unicode.IsControl) {
			return ErrInvalid("text: up to 500 characters on one line expected")
		}
	default:
		if !simple[c.Type] {
			return ErrInvalid("unknown command type")
		}
	}
	return nil
}

// From says who sends a command, as the TV shows it.
type From struct {
	AccountID   string `json:"account_id"`
	AccountName string `json:"account_name"`
	DeviceID    string `json:"device_id"`
	DeviceName  string `json:"device_name"`
}

// Delivered is the remote.command event a TV receives.
type Delivered struct {
	ID   string    `json:"id"`
	At   time.Time `json:"at"`
	From From      `json:"from"`
	Command
	// Pass, with play: the TV plays this title as the sender, showing it at each request (pass.go).
	Pass string `json:"pass,omitempty"`
}

// Request is the remote.request event: another account asks to drive the TV.
type Request struct {
	ID        string    `json:"id"`
	From      From      `json:"from"`
	ExpiresAt time.Time `json:"expires_at"`
}

// Answer is the remote.answer event the asking account receives.
type Answer struct {
	RequestID string `json:"request_id"`
	DeviceID  string `json:"device_id"`
	Accepted  bool   `json:"accepted"`
}

// Target is a TV as a phone sees it.
type Target struct {
	DeviceID    string `json:"device_id"`
	Name        string `json:"name"`
	AccountName string `json:"account_name"`
	SameAccount bool   `json:"same_account"`
	Allowed     bool   `json:"allowed"`
	CanLaunch   bool   `json:"can_launch"`
	// AsMe: this TV can play with the caller's own account (a play command's `as`).
	AsMe bool `json:"as_me,omitempty"`
	// UpNext: the server knows a play command's `up_next`, and this TV is signed in to another account.
	UpNext bool `json:"up_next,omitempty"`
	// Keyboard: this TV takes what a phone types (`text`), and so does this server.
	Keyboard bool `json:"keyboard,omitempty"`
	// System: "paired", the whole TV can be driven (`system` of a command); "available", after a pairing.
	System string `json:"system,omitempty"`
	// SystemTyping: in the app in front there, a field waits for text; known while the link is open.
	SystemTyping bool `json:"system_typing,omitempty"`
	// SystemSearch: no field there, but a text sent with `submit` opens the search of this app, by its name.
	SystemSearch string `json:"system_search,omitempty"`
	// Offline: known, but not announced now: off, or away from the server. Listed on request only.
	Offline bool            `json:"offline,omitempty"`
	State   json.RawMessage `json:"state,omitempty"`
	SeenAt  time.Time       `json:"seen_at"`
}

// StateEvent is the remote.state event: a TV's state changed, or it left (State null, Gone).
type StateEvent struct {
	Target
	Gone bool `json:"gone,omitempty"`
}

// Announce is what a TV says of itself, every 30 s and at each change.
type Announce struct {
	CanLaunch bool
	State     json.RawMessage
}

type tv struct {
	device      id.ID
	name        string
	account     id.ID
	accountName string
	canLaunch   bool
	state       json.RawMessage
	seenAt      time.Time
	granted     map[id.ID]bool
}

type pending struct {
	device  id.ID
	account id.ID
	sender  identity.Principal
	from    From
	cmd     Command
	expires time.Time
}

type rate struct {
	second int64
	n      int
}

// Service is the relay.
type Service struct {
	store Store
	bus   *events.Bus
	log   *slog.Logger
	now   func() time.Time
	// passes: nil until LendTitles; titles then play as the TV's account only.
	passes *passes
	// system: nil until DriveSystem; only ProtoFlix is then driven on a TV.
	system *system

	mu       sync.Mutex
	tvs      map[id.ID]*tv
	requests map[string]*pending
	rates    map[id.ID]*rate
	refused  map[[2]id.ID]time.Time // (TV, account) → until when its requests are refused
}

// New returns the relay.
func New(store Store, bus *events.Bus, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{store: store, bus: bus, log: log, now: time.Now,
		tvs: map[id.ID]*tv{}, requests: map[string]*pending{}, rates: map[id.ID]*rate{}, refused: map[[2]id.ID]time.Time{}}
}

// Announce records the calling device as a TV that can be driven, with its state.
func (s *Service) Announce(ctx context.Context, p identity.Principal, a Announce) error {
	if len(a.State) > MaxState {
		return ErrInvalid("state too large")
	}
	if len(a.State) > 0 && !json.Valid(a.State) {
		return ErrInvalid("state: JSON expected")
	}
	s.mu.Lock()
	t := s.tvs[p.DeviceID]
	fresh := t == nil || t.account != p.AccountID
	s.mu.Unlock()
	var name string
	var granted []id.ID
	if fresh {
		var err error
		if name, err = s.store.DeviceName(ctx, p.DeviceID); err != nil {
			return err
		}
		if granted, err = s.store.Granted(ctx, p.DeviceID, p.AccountID); err != nil {
			return err
		}
	}
	now := s.now().UTC()
	s.mu.Lock()
	t = s.tvs[p.DeviceID]
	if t == nil {
		s.pruneLocked(now)
		if len(s.tvs) >= maxTVs {
			s.mu.Unlock()
			return newErr(http.StatusServiceUnavailable, "unavailable", "Too many TVs announced")
		}
		t = &tv{device: p.DeviceID}
		s.tvs[p.DeviceID] = t
	}
	if fresh {
		t.name = name
		t.granted = map[id.ID]bool{}
		for _, g := range granted {
			t.granted[g] = true
		}
	}
	t.account, t.accountName = p.AccountID, p.DisplayName
	t.canLaunch = a.CanLaunch
	t.state = append(json.RawMessage(nil), a.State...)
	t.seenAt = now
	s.publishStateLocked(t, false)
	s.mu.Unlock()
	s.system.moved(ctx, p.DeviceID, abilities(a.State).Address)
	return nil
}

// Leave forgets the calling device as a TV (the app or its service stopped).
func (s *Service) Leave(p identity.Principal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t := s.tvs[p.DeviceID]; t != nil {
		delete(s.tvs, p.DeviceID)
		s.publishStateLocked(t, true)
	}
}

// publishStateLocked tells every account allowed to drive t.
func (s *Service) publishStateLocked(t *tv, gone bool) {
	if s.bus == nil {
		return
	}
	accounts := []id.ID{t.account}
	for a := range t.granted {
		if a != t.account {
			accounts = append(accounts, a)
		}
	}
	for _, a := range accounts {
		ev := StateEvent{Target: s.targetLocked(t, a), Gone: gone}
		if gone {
			ev.State = nil
		}
		acc := a
		s.bus.Publish("remote", "state", ev, events.Audience{Account: &acc})
	}
}

func (s *Service) targetLocked(t *tv, account id.ID) Target {
	same := t.account == account
	allowed := same || t.granted[account]
	out := Target{DeviceID: id.Encode(id.Device, t.device), Name: t.name, AccountName: t.accountName,
		SameAccount: same, Allowed: allowed, CanLaunch: t.canLaunch, SeenAt: t.seenAt, UpNext: !same && s.passes != nil}
	if allowed {
		out.State = t.state
		can := abilities(t.state)
		out.AsMe, out.Keyboard = !same && s.passes != nil && can.Passes, can.Keyboard
		state, field := s.system.of(t.device, can.Address)
		out.System, out.SystemTyping, out.SystemSearch = state, field.Open, field.Search
	}
	return out
}

func (s *Service) pruneLocked(now time.Time) {
	for k, t := range s.tvs {
		if now.Sub(t.seenAt) > PresenceTTL {
			delete(s.tvs, k)
		}
	}
	for k, r := range s.requests {
		if now.After(r.expires) {
			delete(s.requests, k)
		}
	}
	for k, until := range s.refused {
		if now.After(until) {
			delete(s.refused, k)
		}
	}
}

// Targets lists the TVs the caller can see: all those announced, the
// caller's own device excepted. The state of a TV is shown only to the
// accounts allowed to drive it.
func (s *Service) Targets(p identity.Principal) []Target {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(s.now())
	out := []Target{}
	for _, t := range s.tvs {
		if t.device == p.DeviceID {
			continue
		}
		out = append(out, s.targetLocked(t, p.AccountID))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Allowed != out[j].Allowed {
			return out[i].Allowed
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// Known lists the caller's TVs: those Targets gives, then those that are off.
func (s *Service) Known(ctx context.Context, p identity.Principal) ([]Target, error) {
	known, err := s.store.KnownTVs(ctx, p.AccountID, s.now().Add(-knownFor))
	if err != nil {
		return nil, err
	}
	out := s.Targets(p)
	here := map[string]bool{id.Encode(id.Device, p.DeviceID): true}
	// A TV reinstalled or signed in again is a new device: its old self stays known under the same name, forever off.
	// Only the last one seen is given, unless the old one is paired, hence still able to turn the TV on.
	type label struct {
		name, account string
		same          bool
	}
	last := map[label]time.Time{}
	for _, k := range known {
		l := label{k.Name, k.AccountName, k.SameAccount}
		if k.SeenAt.After(last[l]) {
			last[l] = k.SeenAt
		}
	}
	live := map[label]bool{}
	for _, t := range out {
		here[t.DeviceID] = true
		live[label{t.Name, t.AccountName, t.SameAccount}] = true
	}
	for _, k := range known {
		dev := id.Encode(id.Device, k.Device)
		if here[dev] {
			continue
		}
		l := label{k.Name, k.AccountName, k.SameAccount}
		if paired, _ := s.system.of(k.Device, ""); paired == "" && (live[l] || k.SeenAt.Before(last[l])) {
			continue
		}
		off := Target{DeviceID: dev, Name: k.Name, AccountName: k.AccountName, SameAccount: k.SameAccount,
			Allowed: true, Offline: true, SeenAt: k.SeenAt}
		state, field := s.system.of(k.Device, "") // turned on from the phone, or driven though ProtoFlix is closed
		off.System, off.SystemTyping, off.SystemSearch = state, field.Open, field.Search
		out = append(out, off)
	}
	return out, nil
}

// Drivable gives the account signed in on a TV the caller may drive, now
// announced: "Écouter sur…" sends the music there (ADR 0057).
func (s *Service) Drivable(p identity.Principal, device id.ID) (account id.ID, name string, ok bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(s.now())
	t := s.tvs[device]
	if t == nil || t.device == p.DeviceID || (t.account != p.AccountID && !t.granted[p.AccountID]) {
		return id.ID{}, "", false
	}
	return t.account, t.name, true
}

// SendResult: Sent, or Pending until the TV accepts the caller's account.
type SendResult struct {
	Status    string `json:"status"` // "sent" or "pending"
	ID        string `json:"id"`
	RequestID string `json:"request_id,omitempty"`
}

// Send relays a command to a TV, or asks the TV to accept the caller first.
func (s *Service) Send(ctx context.Context, p identity.Principal, device id.ID, cmd Command) (SendResult, error) {
	if err := cmd.Validate(); err != nil {
		return SendResult{}, err
	}
	if device == p.DeviceID {
		return SendResult{}, ErrSelf
	}
	if cmd.System {
		return s.sendSystem(ctx, p, device, cmd)
	}
	if opens(cmd) {
		s.bringFront(ctx, p, device)
	}
	name, err := s.store.DeviceName(ctx, p.DeviceID)
	if err != nil {
		return SendResult{}, err
	}
	from := From{AccountID: id.Encode(id.Account, p.AccountID), AccountName: p.DisplayName,
		DeviceID: id.Encode(id.Device, p.DeviceID), DeviceName: name}
	now := s.now().UTC()

	s.mu.Lock()
	if !s.allowRateLocked(p.AccountID, now) {
		s.mu.Unlock()
		return SendResult{}, ErrRateLimited
	}
	s.pruneLocked(now)
	t := s.tvs[device]
	if t == nil {
		s.mu.Unlock()
		return SendResult{}, ErrUnreachable
	}
	owner, lends := t.account, (t.account == p.AccountID || t.granted[p.AccountID]) && abilities(t.state).Passes
	s.mu.Unlock()
	asked := cmd // what a request holds: settled when the TV accepts
	if cmd, err = s.goOn(ctx, owner, cmd); err != nil {
		return SendResult{}, err
	}
	var pass string
	if lends { // reads the catalogue: never under the lock
		if pass, err = s.lend(ctx, device, owner, p, cmd); err != nil {
			return SendResult{}, err
		}
	} else if cmd.As == AsMe && owner != p.AccountID && s.granted(device, p.AccountID) {
		return SendResult{}, ErrTVTooOld
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if t = s.tvs[device]; t == nil || t.account != owner {
		return SendResult{}, ErrUnreachable // it left, or changed account, meanwhile
	}
	cmdID := token()
	if t.account == p.AccountID || t.granted[p.AccountID] {
		s.deliverLocked(device, Delivered{ID: cmdID, At: now, From: from, Command: cmd, Pass: pass})
		return SendResult{Status: "sent", ID: cmdID}, nil
	}
	if until, ok := s.refused[[2]id.ID{device, p.AccountID}]; ok && now.Before(until) {
		return SendResult{}, ErrRefused
	}
	// Another account: one request per account and TV, holding the last command.
	for rid, r := range s.requests {
		if r.device == device && r.account == p.AccountID {
			r.cmd, r.from, r.sender = asked, from, p
			return SendResult{Status: "pending", ID: cmdID, RequestID: rid}, nil
		}
	}
	rid := token()
	r := &pending{device: device, account: p.AccountID, sender: p, from: from, cmd: asked, expires: now.Add(RequestTTL)}
	s.requests[rid] = r
	if s.bus != nil {
		dev := device
		s.bus.Publish("remote", "request", Request{ID: rid, From: from, ExpiresAt: r.expires}, events.Audience{Device: &dev})
	}
	return SendResult{Status: "pending", ID: cmdID, RequestID: rid}, nil
}

// granted: the account signed in on the TV has accepted this one.
func (s *Service) granted(device, account id.ID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tvs[device]
	return t != nil && t.granted[account]
}

func (s *Service) deliverLocked(device id.ID, d Delivered) {
	if s.bus == nil {
		return
	}
	dev := device
	s.bus.Publish("remote", "command", d, events.Audience{Device: &dev})
}

func (s *Service) allowRateLocked(account id.ID, now time.Time) bool {
	sec := now.Unix()
	r := s.rates[account]
	if r == nil {
		if len(s.rates) > 4096 {
			s.rates = map[id.ID]*rate{}
		}
		r = &rate{}
		s.rates[account] = r
	}
	if r.second != sec {
		r.second, r.n = sec, 0
	}
	r.n++
	return r.n <= commandsPerSecond
}

// Answer is the TV's "Accept" or "Refuse" to a request; accepting keeps the
// grant and delivers the command held.
func (s *Service) Answer(ctx context.Context, p identity.Principal, requestID string, accept bool) error {
	now := s.now().UTC()
	s.mu.Lock()
	r := s.requests[requestID]
	if r == nil || r.device != p.DeviceID || now.After(r.expires) {
		s.mu.Unlock()
		return ErrNoRequest
	}
	delete(s.requests, requestID)
	t := s.tvs[p.DeviceID]
	lends := t != nil && t.account == p.AccountID && abilities(t.state).Passes
	s.mu.Unlock()

	var pass string
	var notLent error
	if accept {
		if err := s.store.Grant(ctx, p.DeviceID, r.account, p.AccountID, now); err != nil {
			return err
		}
		if next, err := s.goOn(ctx, p.AccountID, r.cmd); err == nil {
			r.cmd = next
		}
		if lends {
			pass, notLent = s.lend(ctx, p.DeviceID, p.AccountID, r.sender, r.cmd)
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if accept {
		if t := s.tvs[p.DeviceID]; t != nil && t.account == p.AccountID {
			t.granted[r.account] = true
			s.publishStateLocked(t, false)
		}
		// Accepted, but the title held is not for this TV: the account may drive it, nothing starts.
		if notLent == nil {
			s.deliverLocked(p.DeviceID, Delivered{ID: token(), At: now, From: r.from, Command: r.cmd, Pass: pass})
		} else {
			s.log.InfoContext(ctx, "remote: title held not played", slog.Any("error", notLent))
		}
	} else if len(s.refused) < 4096 {
		s.refused[[2]id.ID{p.DeviceID, r.account}] = now.Add(RefusedFor)
	}
	if s.bus != nil {
		acc := r.account
		s.bus.Publish("remote", "answer", Answer{RequestID: requestID, DeviceID: id.Encode(id.Device, p.DeviceID), Accepted: accept},
			events.Audience{Account: &acc})
	}
	return nil
}

// Welcome lifts the calling TV's refusals: its viewer is adding someone, who may ask again at once.
func (s *Service) Welcome(p identity.Principal) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for k := range s.refused {
		if k[0] == p.DeviceID {
			delete(s.refused, k)
		}
	}
}

// Grants lists the other accounts the calling TV has accepted.
func (s *Service) Grants(ctx context.Context, p identity.Principal) ([]Grant, error) {
	return s.store.Grants(ctx, p.DeviceID, p.AccountID)
}

// Revoke withdraws an account's grant on the calling TV.
func (s *Service) Revoke(ctx context.Context, p identity.Principal, account id.ID) error {
	found, err := s.store.Revoke(ctx, p.DeviceID, account, p.AccountID)
	if err != nil {
		return err
	}
	if !found {
		return newErr(http.StatusNotFound, "not_found", "This account is not allowed on this TV")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if t := s.tvs[p.DeviceID]; t != nil && t.granted[account] {
		delete(t.granted, account)
		// The account hears it is no longer allowed.
		if s.bus != nil {
			acc := account
			s.bus.Publish("remote", "state", StateEvent{Target: s.targetLocked(t, account)}, events.Audience{Account: &acc})
		}
	}
	return nil
}

var enc = base32.StdEncoding.WithPadding(base32.NoPadding)

func token() string {
	b := make([]byte, 10)
	_, _ = rand.Read(b)
	return enc.EncodeToString(b)
}
