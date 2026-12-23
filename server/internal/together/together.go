// Package together is synced playback (ADR 0064): several devices watch the
// same title at the same moment, and a pause, a seek or a resume holds for all.
//
// A room lives in memory only. The server keeps one state per room (what
// plays, playing or not, a position at an instant of its own clock) and
// pushes it to every member device through the event stream (together.state);
// each client sets itself on the expected position. Every member plays
// through its own playback session, with its own plan: the room only sets
// the instant.
package together

import (
	"context"
	"crypto/rand"
	"encoding/base32"
	"errors"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/modules"
	"protoflix/server/internal/platform/id"
)

// ModuleID is synced playback in the module catalogue.
const ModuleID = "playback.together"

const (
	// MemberTTL: a member silent this long leaves the room.
	MemberTTL = 20 * time.Second
	// ResumeLead: when nobody waits any more, playback starts again this much later, so that all start together.
	ResumeLead = 800 * time.Millisecond
	maxRooms   = 64
	maxMembers = 16
	codeLen    = 6
	// codeAlphabet leaves out 0, O, 1, I and L, which read alike.
	codeAlphabet     = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
	actionsPerSecond = 10
	joinsPerMinute   = 10
	maxDurationMs    = 48 * 3600 * 1000
)

// Error carries its API code and status (httpapi.CodedError).
type Error struct {
	Code   string
	Status int
	Msg    string
}

func (e *Error) Error() string     { return e.Msg }
func (e *Error) ErrorCode() string { return e.Code }
func (e *Error) HTTPStatus() int   { return e.Status }

var (
	ErrOff         = &Error{"module_disabled", http.StatusForbidden, "Synced playback is off: an administrator turns it on under Modules"}
	ErrNotFound    = &Error{"not_found", http.StatusNotFound, "No such room, or this device is not in it"}
	ErrFull        = &Error{"room_full", http.StatusConflict, "This room is full"}
	ErrTooMany     = &Error{"unavailable", http.StatusServiceUnavailable, "Too many rooms open on this server"}
	ErrRateLimited = &Error{"rate_limited", http.StatusTooManyRequests, "Too many requests"}
	ErrPeer        = &Error{"forbidden", http.StatusForbidden, "Not for another server"}
)

func invalid(msg string) *Error {
	return &Error{"validation_failed", http.StatusUnprocessableEntity, msg}
}

// Titles says whether an account sees a playable item, and where it sits.
type Titles interface {
	Visible(ctx context.Context, p identity.Principal, itemID id.ID) (Title, error)
}

// Title is a playable item as the catalogue places it: its name, the title
// its page is under (the series of an episode), an episode's season and number.
type Title struct {
	Name            string
	RootID          id.ID
	Season, Episode int
}

// Media is what plays in a room: the item played (a film or an episode), the
// title its page is under, and for an episode its season and number.
type Media struct {
	ItemID  string `json:"item_id"`
	TitleID string `json:"title_id"`
	Season  int    `json:"season,omitempty"`
	Episode int    `json:"episode,omitempty"`
	// Name is the played item's, as the server knows it.
	Name string `json:"name"`
}

// Member is one device of the room, as everyone sees it: a display name, nothing else.
type Member struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Creator    bool   `json:"creator"`
	Buffering  bool   `json:"buffering"`
	PositionMs int64  `json:"position_ms"`
	// You: this member is the device that reads the room.
	You bool `json:"you"`
}

// Room is the state every member receives.
type Room struct {
	ID      string `json:"id"`
	Code    string `json:"code"`
	Media   Media  `json:"media"`
	Playing bool   `json:"playing"`
	// PositionMs at AtMs (server clock, Unix ms); while playing the position runs from there.
	PositionMs int64 `json:"position_ms"`
	AtMs       int64 `json:"at_ms"`
	Version    int64 `json:"version"`
	// WaitingFor: the members the room waits for (paused by the server, not by a person).
	WaitingFor []string `json:"waiting_for"`
	Members    []Member `json:"members"`
	// LastBy: who made the last change ("" for the server itself).
	LastBy string `json:"last_by"`
}

// Reply is what every call answers: the room, and the server's clock.
type Reply struct {
	Room         Room  `json:"room"`
	ServerTimeMs int64 `json:"server_time_ms"`
}

// Action is a member's command.
type Action struct {
	Type       string `json:"type"` // play, pause, seek, item
	PositionMs *int64 `json:"position_ms,omitempty"`
	ItemID     string `json:"item_id,omitempty"`
	TitleID    string `json:"title_id,omitempty"`
	Season     int    `json:"season,omitempty"`
	Episode    int    `json:"episode,omitempty"`
	// Playing, on opening only: the opener's player plays, so the room starts playing at its position.
	Playing bool `json:"playing,omitempty"`
}

// Beat is a member's heartbeat.
type Beat struct {
	PositionMs int64 `json:"position_ms"`
	Buffering  bool  `json:"buffering"`
}

type member struct {
	key       string // public, for the list
	account   id.ID
	name      string
	creator   bool
	buffering bool
	position  int64
	seen      time.Time
	who       identity.Principal
	// blind: what plays now is not for this account; the room does not name it.
	blind bool
}

type room struct {
	id, code   string
	media      Media
	playing    bool
	position   int64
	at         time.Time
	version    int64
	waiting    bool // paused by the server for a member that waits
	lastBy     string
	members    map[id.ID]*member // by device
	order      []id.ID           // join order
	actionRate map[id.ID]*rate
}

type rate struct {
	window int64
	n      int
}

// Service holds the rooms.
type Service struct {
	on     atomic.Bool
	titles Titles
	bus    *events.Bus
	log    *slog.Logger
	now    func() time.Time

	mu     sync.Mutex
	rooms  map[string]*room
	byCode map[string]string
	joins  map[id.ID]*rate
}

// New returns the service, off until the module is turned on.
func New(titles Titles, bus *events.Bus, log *slog.Logger) *Service {
	if log == nil {
		log = slog.Default()
	}
	return &Service{titles: titles, bus: bus, log: log, now: time.Now,
		rooms: map[string]*room{}, byCode: map[string]string{}, joins: map[id.ID]*rate{}}
}

func (s *Service) check(p identity.Principal) error {
	if !s.on.Load() {
		return ErrOff
	}
	if p.Peer != "" {
		return ErrPeer
	}
	return nil
}

// media checks an item and its title against what p sees.
func (s *Service) media(ctx context.Context, p identity.Principal, itemID, titleID string, season, episode int) (Media, error) {
	item, err := id.Decode(id.Item, itemID)
	if err != nil {
		return Media{}, invalid("item_id: an item id expected")
	}
	if titleID == "" {
		titleID = itemID
	}
	title, err := id.Decode(id.Item, titleID)
	if err != nil {
		return Media{}, invalid("title_id: an item id expected")
	}
	if season < 0 || episode < 0 || season > 1000 || episode > 10000 {
		return Media{}, invalid("season, episode: out of range")
	}
	s.mu.Lock()
	titles := s.titles
	s.mu.Unlock()
	if titles == nil {
		return Media{}, ErrOff // the catalogue is not there yet: the server is starting
	}
	t, err := titles.Visible(ctx, p, item)
	if err != nil {
		return Media{}, err
	}
	// The catalogue places the item: what the app said of its title and episode is a hint, not trusted, so a
	// room opened from the TV or the phone names its episode as the web's does.
	_ = title
	if t.RootID != id.Nil {
		titleID = id.Encode(id.Item, t.RootID)
	}
	if t.Season > 0 || t.Episode > 0 {
		season, episode = t.Season, t.Episode
	}
	return Media{ItemID: itemID, TitleID: titleID, Season: season, Episode: episode, Name: t.Name}, nil
}

// SetTitles gives the catalogue, built after the modules.
func (s *Service) SetTitles(t Titles) {
	s.mu.Lock()
	s.titles = t
	s.mu.Unlock()
}

// Create opens a room on what p plays, at its position, playing or paused as p's player is.
func (s *Service) Create(ctx context.Context, p identity.Principal, a Action) (Reply, error) {
	if err := s.check(p); err != nil {
		return Reply{}, err
	}
	pos, err := position(a.PositionMs)
	if err != nil {
		return Reply{}, err
	}
	m, err := s.media(ctx, p, a.ItemID, a.TitleID, a.Season, a.Episode)
	if err != nil {
		return Reply{}, err
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	// A device is in one room at a time: opening another leaves the first.
	s.leaveAllLocked(p.DeviceID, now)
	if len(s.rooms) >= maxRooms {
		return Reply{}, ErrTooMany
	}
	r := &room{id: token(), code: s.freeCodeLocked(), media: m, playing: a.Playing, position: pos, at: now, version: 1,
		lastBy: p.DisplayName, members: map[id.ID]*member{}, actionRate: map[id.ID]*rate{}}
	r.members[p.DeviceID] = &member{key: token()[:8], account: p.AccountID, name: p.DisplayName, creator: true, position: pos, seen: now, who: p}
	r.order = []id.ID{p.DeviceID}
	s.rooms[r.id] = r
	s.byCode[r.code] = r.id
	s.log.Info("room opened", slog.String("room", r.id))
	return s.replyLocked(r, p.DeviceID, now), nil
}

// Join enters the room of a code, if p sees what plays there.
func (s *Service) Join(ctx context.Context, p identity.Principal, code string) (Reply, error) {
	if err := s.check(p); err != nil {
		return Reply{}, err
	}
	code = strings.ToUpper(strings.TrimSpace(code))
	now := s.now()
	s.mu.Lock()
	if !s.allowLocked(s.joins, p.AccountID, now.Unix()/60, joinsPerMinute) {
		s.mu.Unlock()
		return Reply{}, ErrRateLimited
	}
	s.pruneLocked(now)
	r := s.rooms[s.byCode[code]]
	if r == nil {
		s.mu.Unlock()
		return Reply{}, ErrNotFound
	}
	m := r.media
	s.mu.Unlock()

	// The room never opens what this account does not see: the same answer as a wrong code.
	if _, err := s.media(ctx, p, m.ItemID, m.TitleID, m.Season, m.Episode); err != nil {
		if errors.Is(err, ErrOff) {
			return Reply{}, err
		}
		return Reply{}, ErrNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if r = s.rooms[s.byCode[code]]; r == nil {
		return Reply{}, ErrNotFound
	}
	if _, in := r.members[p.DeviceID]; !in {
		if len(r.members) >= maxMembers {
			return Reply{}, ErrFull
		}
		s.leaveAllLocked(p.DeviceID, now)
		r.members[p.DeviceID] = &member{key: token()[:8], account: p.AccountID, name: p.DisplayName, position: r.expected(now), seen: now, who: p, blind: r.media.ItemID != m.ItemID}
		r.order = append(r.order, p.DeviceID)
		r.version++
		s.publishLocked(r, now)
	}
	r.members[p.DeviceID].seen = now
	return s.replyLocked(r, p.DeviceID, now), nil
}

// Get reads the room, for one of its members.
func (s *Service) Get(p identity.Principal, roomID string) (Reply, error) {
	if err := s.check(p); err != nil {
		return Reply{}, err
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	r, _ := s.memberLocked(roomID, p.DeviceID)
	if r == nil {
		return Reply{}, ErrNotFound
	}
	return s.replyLocked(r, p.DeviceID, now), nil
}

// Act applies a member's command and tells every member.
func (s *Service) Act(ctx context.Context, p identity.Principal, roomID string, a Action) (Reply, error) {
	if err := s.check(p); err != nil {
		return Reply{}, err
	}
	var m Media
	sees := map[id.ID]bool{} // the members who may see the next item
	switch a.Type {
	case "play", "pause":
		if a.PositionMs != nil {
			if _, err := position(a.PositionMs); err != nil {
				return Reply{}, err
			}
		}
	case "seek":
		if _, err := position(a.PositionMs); err != nil {
			return Reply{}, err
		}
	case "item":
		if a.PositionMs != nil {
			if _, err := position(a.PositionMs); err != nil {
				return Reply{}, err
			}
		}
		// Checked before the lock: the catalogue is read for this account.
		s.mu.Lock()
		r, _ := s.memberLocked(roomID, p.DeviceID)
		var others []identity.Principal
		if r != nil {
			for _, x := range r.members {
				others = append(others, x.who)
			}
		}
		s.mu.Unlock()
		if r == nil {
			return Reply{}, ErrNotFound
		}
		var err error
		if m, err = s.media(ctx, p, a.ItemID, a.TitleID, a.Season, a.Episode); err != nil {
			return Reply{}, err
		}
		for _, o := range others {
			if _, err := s.media(ctx, o, m.ItemID, m.TitleID, m.Season, m.Episode); err == nil {
				sees[o.DeviceID] = true
			}
		}
	default:
		return Reply{}, invalid("type: play, pause, seek or item")
	}

	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	r, me := s.memberLocked(roomID, p.DeviceID)
	if r == nil {
		return Reply{}, ErrNotFound
	}
	if !s.allowLocked(r.actionRate, p.DeviceID, now.Unix(), actionsPerSecond) {
		return Reply{}, ErrRateLimited
	}
	me.seen = now
	pos := r.expected(now)
	if a.PositionMs != nil {
		pos = *a.PositionMs
	}
	switch a.Type {
	case "play":
		r.playing, r.waiting = true, false
	case "pause":
		r.playing, r.waiting = false, false
	case "seek":
		// Playing or paused, as it was; a wait for someone ends with the seek: everyone loads anew.
		if r.waiting {
			r.playing, r.waiting = true, false
		}
	case "item":
		if m.ItemID == r.media.ItemID {
			break // already there: nothing changes (two members moved to the next episode at once)
		}
		r.media = m
		if a.PositionMs == nil {
			pos = 0
		}
		r.playing, r.waiting = true, false
		for dev, x := range r.members {
			x.buffering, x.blind = false, !sees[dev]
		}
	}
	r.position, r.at = pos, now
	r.version++
	r.lastBy = p.DisplayName
	s.publishLocked(r, now)
	return s.replyLocked(r, p.DeviceID, now), nil
}

// Heartbeat keeps a member in the room and says whether it waits for data;
// the room waits for it, and starts again when nobody waits.
func (s *Service) Heartbeat(p identity.Principal, roomID string, b Beat) (Reply, error) {
	if err := s.check(p); err != nil {
		return Reply{}, err
	}
	if b.PositionMs < 0 || b.PositionMs > maxDurationMs {
		return Reply{}, invalid("position_ms: out of range")
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneLocked(now)
	r, me := s.memberLocked(roomID, p.DeviceID)
	if r == nil {
		return Reply{}, ErrNotFound
	}
	changed := me.buffering != b.Buffering
	me.seen, me.position, me.buffering = now, b.PositionMs, b.Buffering
	if s.settleLocked(r, now) || changed {
		r.version++
		s.publishLocked(r, now)
	}
	return s.replyLocked(r, p.DeviceID, now), nil
}

// settleLocked pauses the room for a member that waits, and starts it again
// when nobody does. It says whether the state changed.
func (s *Service) settleLocked(r *room, now time.Time) bool {
	anyWaits := false
	for _, m := range r.members {
		if m.buffering {
			anyWaits = true
			break
		}
	}
	switch {
	case r.playing && anyWaits:
		r.position, r.at = r.expected(now), now
		r.playing, r.waiting = false, true
		r.lastBy = ""
		return true
	case r.waiting && !anyWaits:
		// Everyone starts from the same instant, a little ahead so that all hear it in time.
		r.at = now.Add(ResumeLead)
		r.playing, r.waiting = true, false
		r.lastBy = ""
		return true
	}
	return false
}

// Leave takes the calling device out of a room.
func (s *Service) Leave(p identity.Principal, roomID string) error {
	if err := s.check(p); err != nil {
		return err
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	r, _ := s.memberLocked(roomID, p.DeviceID)
	if r == nil {
		return ErrNotFound
	}
	s.removeLocked(r, p.DeviceID, now)
	return nil
}

// ---------- inside ----------

func position(p *int64) (int64, error) {
	if p == nil {
		return 0, invalid("position_ms expected")
	}
	if *p < 0 || *p > maxDurationMs {
		return 0, invalid("position_ms: out of range")
	}
	return *p, nil
}

// expected is the position the room is at, at t.
func (r *room) expected(t time.Time) int64 {
	if !r.playing {
		return r.position
	}
	d := t.Sub(r.at).Milliseconds()
	if d < 0 {
		// A resume announced ahead (ResumeLead): still at the position.
		return r.position
	}
	return r.position + d
}

func (s *Service) memberLocked(roomID string, device id.ID) (*room, *member) {
	r := s.rooms[roomID]
	if r == nil {
		return nil, nil
	}
	m := r.members[device]
	if m == nil {
		return nil, nil
	}
	return r, m
}

func (s *Service) leaveAllLocked(device id.ID, now time.Time) {
	for _, r := range s.rooms {
		if _, in := r.members[device]; in {
			s.removeLocked(r, device, now)
		}
	}
}

func (s *Service) removeLocked(r *room, device id.ID, now time.Time) {
	delete(r.members, device)
	delete(r.actionRate, device)
	for i, d := range r.order {
		if d == device {
			r.order = append(r.order[:i], r.order[i+1:]...)
			break
		}
	}
	if len(r.members) == 0 {
		s.closeLocked(r)
		return
	}
	// The room may no longer wait for anyone.
	s.settleLocked(r, now)
	r.version++
	s.publishLocked(r, now)
}

func (s *Service) closeLocked(r *room) {
	delete(s.rooms, r.id)
	delete(s.byCode, r.code)
	s.log.Info("room closed", slog.String("room", r.id))
}

// pruneLocked removes members gone silent, and rooms left empty.
func (s *Service) pruneLocked(now time.Time) {
	for _, r := range s.rooms {
		for dev, m := range r.members {
			if now.Sub(m.seen) > MemberTTL {
				s.removeLocked(r, dev, now)
				if s.rooms[r.id] == nil {
					break
				}
			}
		}
	}
	if len(s.joins) > 4096 {
		s.joins = map[id.ID]*rate{}
	}
}

func (s *Service) allowLocked(rates map[id.ID]*rate, key id.ID, window int64, max int) bool {
	r := rates[key]
	if r == nil {
		r = &rate{}
		rates[key] = r
	}
	if r.window != window {
		r.window, r.n = window, 0
	}
	r.n++
	return r.n <= max
}

func (s *Service) freeCodeLocked() string {
	for {
		b := make([]byte, codeLen)
		_, _ = rand.Read(b)
		for i := range b {
			b[i] = codeAlphabet[int(b[i])%len(codeAlphabet)]
		}
		if c := string(b); s.byCode[c] == "" {
			return c
		}
	}
}

func (s *Service) viewLocked(r *room, device id.ID, now time.Time) Room {
	v := Room{ID: r.id, Code: r.code, Media: r.media, Playing: r.playing, PositionMs: r.position,
		AtMs: r.at.UnixMilli(), Version: r.version, WaitingFor: []string{}, Members: []Member{}, LastBy: r.lastBy}
	if m := r.members[device]; m != nil && m.blind {
		v.Media.Name = ""
	}
	for _, dev := range r.order {
		m := r.members[dev]
		if m == nil {
			continue
		}
		v.Members = append(v.Members, Member{ID: m.key, Name: m.name, Creator: m.creator, Buffering: m.buffering,
			PositionMs: m.position, You: dev == device})
		if m.buffering && r.waiting {
			v.WaitingFor = append(v.WaitingFor, m.name)
		}
	}
	sort.Strings(v.WaitingFor)
	return v
}

func (s *Service) replyLocked(r *room, device id.ID, now time.Time) Reply {
	return Reply{Room: s.viewLocked(r, device, now), ServerTimeMs: now.UnixMilli()}
}

// publishLocked sends the room to each member device, each with its own "you".
func (s *Service) publishLocked(r *room, now time.Time) {
	if s.bus == nil {
		return
	}
	for dev := range r.members {
		d := dev
		s.bus.Publish("together", "state", s.replyLocked(r, d, now), events.Audience{Device: &d})
	}
}

var enc = base32.StdEncoding.WithPadding(base32.NoPadding)

func token() string {
	b := make([]byte, 15)
	_, _ = rand.Read(b)
	return strings.ToLower(enc.EncodeToString(b))
}

// ---------- the module ----------

// Module is synced playback in the catalogue.
type Module struct{ S *Service }

// Manifest declares the module.
func (m *Module) Manifest() modules.Manifest {
	return modules.Manifest{
		ID:   ModuleID,
		Name: "Lecture synchronisée",
		Description: "Regarder ensemble, chacun sur son appareil : un salon s’ouvre depuis le lecteur, les proches le rejoignent par un code, " +
			"et une pause, un saut ou une reprise valent pour tous. Le salon attend celui qui charge. Rien n’est gardé : les salons vivent en mémoire.",
		Category: "system",
		Support:  "experimental",
	}
}

// Configure turns the rooms on or off; off closes them all.
func (m *Module) Configure(_ context.Context, enabled bool, _ map[string]any) {
	m.S.on.Store(enabled)
	if !enabled {
		m.S.mu.Lock()
		m.S.rooms, m.S.byCode = map[string]*room{}, map[string]string{}
		m.S.mu.Unlock()
	}
}

// Check has nothing to verify.
func (m *Module) Check(context.Context) error { return nil }

// Unavailable has no prerequisite.
func (m *Module) Unavailable() string { return "" }
