package remote

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/remote/androidtv"
)

// Driving the whole TV, not only ProtoFlix (ADR 0044, amendment of 2026-12-13): an app may not press keys in another,
// but these TVs carry Google's remote service, which takes them on the local network. The server is paired with it
// once; whoever may drive ProtoFlix on the TV then drives the rest, from a phone or the web.

const (
	// SystemReady, SystemAvailable: what Target.System says.
	SystemReady     = "paired"
	SystemAvailable = "available"
	pairingFor      = 2 * time.Minute
	linkIdle        = 3 * time.Minute
	// appLink opens ProtoFlix on the TV, nothing more (the app's manifest).
	appLink  = "protoflix://open"
	openWait = 12 * time.Second
)

var (
	ErrNotPaired   = newErr(http.StatusConflict, "tv_not_paired", "The phone can only drive ProtoFlix on this TV: pair it to drive the whole TV")
	ErrNoPairing   = newErr(http.StatusConflict, "tv_pairing_over", "The code is no longer shown on the TV; ask for another")
	ErrPairingCode = newErr(http.StatusUnprocessableEntity, "tv_pairing_code", "This is not the code shown on the TV")
	ErrNoField     = newErr(http.StatusConflict, "tv_no_text_field", "No text field is open on the TV")
	ErrNoService   = newErr(http.StatusBadGateway, "tv_service_unreachable", "This TV's remote service does not answer the server")
)

// SystemKey is a kept pairing; Credential is secret, the store seals it.
type SystemKey struct {
	Device     id.ID
	Address    string
	Credential []byte
}

// SystemStore keeps the pairings.
type SystemStore interface {
	SystemKeys(ctx context.Context) ([]SystemKey, error)
	SaveSystemKey(ctx context.Context, k SystemKey, at time.Time) error
	DropSystemKey(ctx context.Context, device id.ID) error
}

type systemLink interface {
	Key(name string) error
	Type(text string, submit bool) error
	OpenApp(link string) error
	Done() <-chan struct{}
	Close()
}

type systemPairing interface {
	Finish(code string) (androidtv.Credential, error)
	Close()
}

type system struct {
	store SystemStore
	open  func(ctx context.Context, host string, c androidtv.Credential, onTyping func(androidtv.Field)) (systemLink, error)
	pair  func(ctx context.Context, host, name string) (systemPairing, error)

	mu       sync.Mutex
	keys     map[id.ID]SystemKey
	fields   map[id.ID]androidtv.Field
	links    map[id.ID]*slot
	pairings map[id.ID]*pairingNow
}

// slot holds a TV's link; its lock keeps the keys in the order they came.
type slot struct {
	mu   sync.Mutex
	link systemLink
	idle *time.Timer
	// opened: when ProtoFlix was last opened through it (guarded by system.mu).
	opened time.Time
}

type pairingNow struct {
	p       systemPairing
	account id.ID
	address string
	expires time.Time
	timer   *time.Timer
}

// DriveSystem lets the paired TVs be driven beyond ProtoFlix.
func (s *Service) DriveSystem(ctx context.Context, store SystemStore) error {
	keys, err := store.SystemKeys(ctx)
	if err != nil {
		return err
	}
	y := &system{store: store, keys: map[id.ID]SystemKey{}, fields: map[id.ID]androidtv.Field{}, links: map[id.ID]*slot{}, pairings: map[id.ID]*pairingNow{},
		open: func(ctx context.Context, host string, c androidtv.Credential, onTyping func(androidtv.Field)) (systemLink, error) {
			return androidtv.Open(ctx, host, c, onTyping)
		},
		pair: func(ctx context.Context, host, name string) (systemPairing, error) {
			return androidtv.Pair(ctx, host, name)
		},
	}
	for _, k := range keys {
		y.keys[k.Device] = k
	}
	s.system = y
	return nil
}

// homeAddress reads the address a TV says it has: only one of a home network is ever called.
func homeAddress(a string) string {
	ip, err := netip.ParseAddr(a)
	if err != nil || !ip.Is4() || !ip.IsPrivate() {
		return ""
	}
	return ip.String()
}

// of says how far the whole TV can be driven, for Target.
func (y *system) of(device id.ID, address string) (state string, field androidtv.Field) {
	if y == nil {
		return "", field
	}
	y.mu.Lock()
	defer y.mu.Unlock()
	if _, ok := y.keys[device]; ok {
		return SystemReady, y.fields[device]
	}
	if homeAddress(address) != "" {
		return SystemAvailable, field
	}
	return "", field
}

// moved follows a TV whose address changed.
func (y *system) moved(ctx context.Context, device id.ID, address string) {
	address = homeAddress(address)
	if y == nil || address == "" {
		return
	}
	y.mu.Lock()
	k, ok := y.keys[device]
	if !ok || k.Address == address {
		y.mu.Unlock()
		return
	}
	k.Address = address
	y.keys[device] = k
	y.mu.Unlock()
	_ = y.store.SaveSystemKey(ctx, k, time.Now())
}

// mayDrive: the caller may drive this TV, announced or off; here, the address it last gave, and its account.
func (s *Service) mayDrive(ctx context.Context, p identity.Principal, device id.ID) (address string, owner bool, err error) {
	if device == p.DeviceID {
		return "", false, ErrSelf
	}
	s.mu.Lock()
	s.pruneLocked(s.now())
	if t := s.tvs[device]; t != nil {
		defer s.mu.Unlock()
		if t.account != p.AccountID && !t.granted[p.AccountID] {
			return "", false, ErrUnreachable
		}
		return abilities(t.state).Address, t.account == p.AccountID, nil
	}
	s.mu.Unlock()
	known, err := s.store.KnownTVs(ctx, p.AccountID, s.now().Add(-knownFor))
	if err != nil {
		return "", false, err
	}
	for _, k := range known {
		if k.Device == device {
			return "", k.SameAccount, nil
		}
	}
	return "", false, ErrUnreachable
}

// PairSystem makes the TV show a code.
func (s *Service) PairSystem(ctx context.Context, p identity.Principal, device id.ID) error {
	address, _, err := s.mayDrive(ctx, p, device)
	if err != nil {
		return err
	}
	if address = homeAddress(address); s.system == nil || address == "" {
		return ErrNoService
	}
	s.mu.Lock()
	ok := s.allowRateLocked(p.AccountID, s.now())
	s.mu.Unlock()
	if !ok {
		return ErrRateLimited
	}
	y := s.system
	y.endPairing(device)
	pairing, err := y.pair(ctx, address, "ProtoFlix")
	if err != nil {
		s.log.InfoContext(ctx, "pairing with a TV's remote service failed", slog.Any("error", err))
		return ErrNoService
	}
	now := &pairingNow{p: pairing, account: p.AccountID, address: address, expires: time.Now().Add(pairingFor)}
	now.timer = time.AfterFunc(pairingFor, pairing.Close)
	y.endPairing(device)
	y.mu.Lock()
	y.pairings[device] = now
	y.mu.Unlock()
	return nil
}

func (y *system) endPairing(device id.ID) {
	y.mu.Lock()
	old := y.pairings[device]
	delete(y.pairings, device)
	y.mu.Unlock()
	if old != nil {
		old.timer.Stop()
		old.p.Close()
	}
}

// FinishSystem gives the code read on the TV.
func (s *Service) FinishSystem(ctx context.Context, p identity.Principal, device id.ID, code string) error {
	if _, _, err := s.mayDrive(ctx, p, device); err != nil {
		return err
	}
	y := s.system
	if y == nil {
		return ErrNoService
	}
	// Taken out while it is tried: one code at a time, so it cannot be guessed at in a burst.
	y.mu.Lock()
	now := y.pairings[device]
	if now == nil || now.account != p.AccountID || time.Now().After(now.expires) {
		y.mu.Unlock()
		return ErrNoPairing
	}
	delete(y.pairings, device)
	y.mu.Unlock()
	now.timer.Stop()
	cred, err := now.p.Finish(code)
	if err != nil {
		now.p.Close()
		if errors.Is(err, androidtv.ErrCode) {
			return ErrPairingCode
		}
		return ErrNoService
	}
	sealed, err := cred.Encode()
	if err != nil {
		return err
	}
	k := SystemKey{Device: device, Address: now.address, Credential: sealed}
	if err := y.store.SaveSystemKey(ctx, k, s.now().UTC()); err != nil {
		return err
	}
	y.mu.Lock()
	y.keys[device] = k
	y.mu.Unlock()
	y.hangUp(device)
	s.told(device)
	return nil
}

// ForgetSystem ends the pairing with a TV, for the account signed in on it.
func (s *Service) ForgetSystem(ctx context.Context, p identity.Principal, device id.ID) error {
	owner := device == p.DeviceID // the TV itself
	if !owner {
		var err error
		if _, owner, err = s.mayDrive(ctx, p, device); err != nil {
			return err
		}
	}
	if !owner {
		return ErrUnreachable
	}
	return s.dropSystem(ctx, device)
}

func (s *Service) dropSystem(ctx context.Context, device id.ID) error {
	y := s.system
	if y == nil {
		return nil
	}
	if err := y.store.DropSystemKey(ctx, device); err != nil {
		return err
	}
	y.mu.Lock()
	delete(y.keys, device)
	delete(y.fields, device)
	y.mu.Unlock()
	y.hangUp(device)
	s.told(device)
	return nil
}

func (y *system) hangUp(device id.ID) {
	y.mu.Lock()
	l := y.links[device]
	y.mu.Unlock()
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.link != nil {
		l.link.Close()
		l.link = nil
	}
}

// told publishes a TV's state again: what can be driven changed.
func (s *Service) told(device id.ID) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if t := s.tvs[device]; t != nil {
		s.publishStateLocked(t, false)
	}
}

// sendSystem presses a key or types in whatever app is in front.
func (s *Service) sendSystem(ctx context.Context, p identity.Principal, device id.ID, cmd Command) (SendResult, error) {
	if _, _, err := s.mayDrive(ctx, p, device); err != nil {
		return SendResult{}, err
	}
	s.mu.Lock()
	ok := s.allowRateLocked(p.AccountID, s.now())
	asked := s.askingLocked(device)
	s.mu.Unlock()
	if !ok {
		return SendResult{}, ErrRateLimited
	}
	y := s.system
	if y == nil {
		return SendResult{}, ErrNotPaired
	}
	// Someone's request to drive this TV is on its screen: only its own remote answers it (audit V1, zone 6).
	if asked && cmd.Type != "listen" {
		return SendResult{Status: "sent", ID: token()}, nil
	}
	y.mu.Lock()
	k, paired := y.keys[device]
	l := y.links[device]
	if paired && l == nil {
		l = &slot{}
		y.links[device] = l
	}
	y.mu.Unlock()
	if !paired {
		return SendResult{}, ErrNotPaired
	}
	err := s.press(ctx, l, k, func(link systemLink) error {
		switch cmd.Type {
		case "key":
			return link.Key(cmd.Key)
		case "text":
			return link.Type(*cmd.Text, cmd.Submit)
		}
		return nil // listen: the link is open
	})
	if errors.Is(err, androidtv.ErrUnpaired) {
		s.log.InfoContext(ctx, "a TV no longer knows this server's remote: pairing forgotten")
		if err := s.dropSystem(ctx, device); err != nil {
			return SendResult{}, err
		}
		return SendResult{}, ErrNotPaired
	}
	if errors.Is(err, androidtv.ErrNoField) {
		return SendResult{}, ErrNoField
	}
	if err != nil {
		s.log.InfoContext(ctx, "a TV's remote service did not take a command", slog.Any("error", err))
		return SendResult{}, ErrNoService
	}
	return SendResult{Status: "sent", ID: token()}, nil
}

func (s *Service) askingLocked(device id.ID) bool {
	t := s.tvs[device]
	if t == nil || !abilities(t.state).Front {
		return false
	}
	for _, r := range s.requests {
		if r.device == device && s.now().Before(r.expires) {
			return true
		}
	}
	return false
}

func (s *Service) press(ctx context.Context, l *slot, k SystemKey, do func(systemLink) error) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.link != nil {
		select {
		case <-l.link.Done():
			l.link = nil
		default:
		}
	}
	if l.link == nil {
		var cred androidtv.Credential
		if err := json.Unmarshal(k.Credential, &cred); err != nil {
			return androidtv.ErrUnpaired
		}
		link, err := s.system.open(ctx, k.Address, cred, func(f androidtv.Field) { s.fieldOn(k.Device, f) })
		if err != nil {
			return err
		}
		l.link = link
		go func() {
			<-link.Done()
			s.fieldOn(k.Device, androidtv.Field{})
		}()
	}
	if l.idle != nil {
		l.idle.Stop()
	}
	link := l.link
	l.idle = time.AfterFunc(linkIdle, link.Close)
	return do(link)
}

// opens: this command needs ProtoFlix in front on the TV.
func opens(c Command) bool {
	return strings.HasPrefix(c.Type, "play") || (c.Type == "key" && c.Key == "home") || (c.Type == "text" && c.Submit)
}

// bringFront opens ProtoFlix on a paired TV where it is closed, the TV turned on if need be: Android does not let an
// app open itself from the background. Best effort: what is sent next says whether the TV is there.
func (s *Service) bringFront(ctx context.Context, p identity.Principal, device id.ID) {
	y := s.system
	if y == nil {
		return
	}
	if _, _, err := s.mayDrive(ctx, p, device); err != nil {
		return
	}
	y.mu.Lock()
	k, paired := y.keys[device]
	l := y.links[device]
	if paired && l == nil {
		l = &slot{}
		y.links[device] = l
	}
	y.mu.Unlock()
	if !paired || s.inFront(device) {
		return
	}
	// Two presses in a row open it once.
	y.mu.Lock()
	first := time.Since(l.opened) > openWait/2
	if first {
		l.opened = time.Now()
	}
	y.mu.Unlock()
	if first {
		if err := s.press(ctx, l, k, func(link systemLink) error { return link.OpenApp(appLink) }); err != nil {
			s.log.InfoContext(ctx, "ProtoFlix could not be opened on a TV", slog.Any("error", err))
			return
		}
	}
	ctx, cancel := context.WithTimeout(ctx, openWait)
	defer cancel()
	tick := time.NewTicker(100 * time.Millisecond)
	defer tick.Stop()
	for !s.inFront(device) {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

// inFront: ProtoFlix shows on this TV, or opens by itself, and hears what is sent to it.
func (s *Service) inFront(device id.ID) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	t := s.tvs[device]
	if t == nil {
		return false
	}
	a := abilities(t.state)
	return t.canLaunch || (a.Front && a.Hears)
}

func (s *Service) fieldOn(device id.ID, f androidtv.Field) {
	s.system.mu.Lock()
	changed := s.system.fields[device] != f
	s.system.fields[device] = f
	s.system.mu.Unlock()
	if changed {
		s.told(device)
	}
}
