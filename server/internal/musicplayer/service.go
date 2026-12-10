package musicplayer

import (
	"context"
	"errors"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/downloads/ytmusicwire"
	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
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

// Errors of the player.
var (
	ErrNoQueue   = &Error{"not_found", http.StatusNotFound, "No music queue on this device"}
	ErrConflict  = &Error{"queue_conflict", http.StatusConflict, "The queue changed meanwhile: read it again"}
	ErrNotFound  = &Error{"not_found", http.StatusNotFound, "Nothing to play here"}
	ErrForbidden = &Error{"forbidden", http.StatusForbidden, "Not for this account"}
	ErrNoDevice  = &Error{"device_unreachable", http.StatusNotFound, "No such device of this account, or a TV you cannot drive"}
	errInvalid   = func(msg string) *Error { return &Error{"validation_failed", http.StatusUnprocessableEntity, msg} }
)

// Stored is a queue as kept, with its device.
type Stored struct {
	Account, Device id.ID
	Version         int64
	Queue           Queue
	PositionItem    string
	PositionMs      int64
	UpdatedAt       time.Time
	DeviceName      string
}

// Feedback is a "J'aime" or a "Pas ce titre".
type Feedback struct {
	Song Song
	Kind string
	At   time.Time
}

// Feedback kinds, as kept.
const (
	FeedbackLike    = "like"
	FeedbackNotThis = "not_this"
)

// Store keeps queues, settings, feedback and plays (sqlstore).
type Store interface {
	Queue(ctx context.Context, account, device id.ID) (Stored, bool, error)
	// SaveQueue writes a queue at a version; the position goes with it.
	SaveQueue(ctx context.Context, st Stored) error
	SavePosition(ctx context.Context, account, device id.ID, itemID string, ms int64, now time.Time) error
	// Queues lists an account's queues, the latest first.
	Queues(ctx context.Context, account id.ID) ([]Stored, error)
	// AccountDevice says whether a device has signed in to an account, and its name.
	AccountDevice(ctx context.Context, account, device id.ID) (string, bool, error)
	Settings(ctx context.Context, account id.ID) (AccountSettings, bool, error)
	SaveSettings(ctx context.Context, account id.ID, s AccountSettings, now time.Time) error
	SetFeedback(ctx context.Context, account id.ID, f Feedback) error
	DeleteFeedback(ctx context.Context, account id.ID, song, kind string) error
	Feedback(ctx context.Context, account id.ID, kind string, limit int) ([]Feedback, error)
	// FeedbackOf answers the kind of each song key that has one.
	FeedbackOf(ctx context.Context, account id.ID, songs []string) (map[string]string, error)
	AddPlays(ctx context.Context, account id.ID, plays []Play) error
	Plays(ctx context.Context, account id.ID, limit int) ([]Play, error)
	FirstPlay(ctx context.Context, account id.ID) (time.Time, bool, error)
}

// Drivable is the TV relay (remote.Service): a TV the caller may drive, and
// the account signed in on it.
type Drivable interface {
	Drivable(p identity.Principal, device id.ID) (account id.ID, name string, ok bool)
}

// Options build the player.
type Options struct {
	Store   Store
	Library Library
	YouTube YouTube // nil: the library alone
	Bus     *events.Bus
	TVs     Drivable // nil: no TV
	Logger  *slog.Logger
	Now     func() time.Time
	Rand    *rand.Rand
}

// Service is the player.
type Service struct {
	o Options

	mu    sync.Mutex
	locks map[[2]id.ID]*sync.Mutex
	rngMu sync.Mutex

	radioMu sync.Mutex
	radios  map[string]cachedRadio
}

type cachedRadio struct {
	at    time.Time
	value ytmusicwire.Radio
}

const radioLife = 30 * time.Minute

// New returns the player.
func New(o Options) *Service {
	if o.Logger == nil {
		o.Logger = slog.Default()
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Rand == nil {
		o.Rand = rand.New(rand.NewPCG(rand.Uint64(), rand.Uint64()))
	}
	return &Service{o: o, locks: map[[2]id.ID]*sync.Mutex{}, radios: map[string]cachedRadio{}}
}

func (s *Service) now() time.Time { return s.o.Now().UTC() }

// rng: math/rand's Rand is not safe for concurrent use.
func (s *Service) shuffle(fn func(r *rand.Rand)) {
	s.rngMu.Lock()
	defer s.rngMu.Unlock()
	fn(s.o.Rand)
}

func (s *Service) lock(account, device id.ID) func() {
	s.mu.Lock()
	m := s.locks[[2]id.ID{account, device}]
	if m == nil {
		m = &sync.Mutex{}
		s.locks[[2]id.ID{account, device}] = m
	}
	s.mu.Unlock()
	m.Lock()
	return m.Unlock
}

func allowed(p identity.Principal) error {
	if p.Peer != "" || p.DeviceID == (id.ID{}) || p.AccountID == (id.ID{}) {
		return ErrForbidden
	}
	return nil
}

func (s *Service) youtube(p identity.Principal) YouTube {
	if s.o.YouTube == nil || !s.o.YouTube.Allowed(p) {
		return nil
	}
	return s.o.YouTube
}

// ---------- settings ----------

// AccountSettings are an account's defaults (ADR 0057 §6).
type AccountSettings struct {
	Autoplay   bool   `json:"autoplay"`
	Shuffle    bool   `json:"shuffle"`
	Repeat     string `json:"repeat"`
	CrossfadeS int    `json:"crossfade_s"`
	Normalize  string `json:"normalize"`
	Gapless    bool   `json:"gapless"`
}

// DefaultSettings: autoplay and gapless on, the rest off.
func DefaultSettings() AccountSettings {
	return AccountSettings{Autoplay: true, Repeat: RepeatOff, Normalize: "auto", Gapless: true}
}

// Check validates settings.
func (a AccountSettings) Check() error {
	switch {
	case a.Repeat != RepeatOff && a.Repeat != RepeatAll:
		return errInvalid("repeat: off or all")
	case a.CrossfadeS < 0 || a.CrossfadeS > 12:
		return errInvalid("crossfade_s: 0 to 12")
	}
	switch a.Normalize {
	case "auto", "track", "album", "off":
	default:
		return errInvalid("normalize: auto, track, album or off")
	}
	return nil
}

// Settings reads an account's defaults.
func (s *Service) Settings(ctx context.Context, p identity.Principal) (AccountSettings, error) {
	if err := allowed(p); err != nil {
		return AccountSettings{}, err
	}
	set, ok, err := s.o.Store.Settings(ctx, p.AccountID)
	if err != nil || !ok {
		return DefaultSettings(), err
	}
	return set, nil
}

// SetSettings changes an account's defaults.
func (s *Service) SetSettings(ctx context.Context, p identity.Principal, set AccountSettings) (AccountSettings, error) {
	if err := allowed(p); err != nil {
		return AccountSettings{}, err
	}
	if err := set.Check(); err != nil {
		return AccountSettings{}, err
	}
	return set, s.o.Store.SaveSettings(ctx, p.AccountID, set, s.now())
}

// ---------- views ----------

// ItemView is an item as the clients see it.
type ItemView struct {
	ID          string               `json:"id"`
	Part        string               `json:"part"`
	Source      string               `json:"source"`
	TrackID     string               `json:"track_id,omitempty"`
	AlbumID     string               `json:"album_id,omitempty"`
	VideoID     string               `json:"video_id,omitempty"`
	Title       string               `json:"title"`
	Artist      string               `json:"artist"`
	Album       string               `json:"album,omitempty"`
	DurationMs  int64                `json:"duration_ms,omitempty"`
	CoverURL    string               `json:"cover_url,omitempty"`
	Format      *catalog.AudioFormat `json:"format,omitempty"`
	Reason      *Reason              `json:"reason,omitempty"`
	Liked       bool                 `json:"liked"`
	Unavailable string               `json:"unavailable,omitempty"`
	// For a song of YouTube: whether it is here to play, and where.
	Ready    *bool  `json:"ready,omitempty"`
	AudioURL string `json:"audio_url,omitempty"`
}

// Counts of a queue by part.
type Counts struct {
	Played  int `json:"played"`
	NextUp  int `json:"next_up"`
	Context int `json:"context"`
	Auto    int `json:"auto"`
}

// View is a queue as GET /music/queue gives it.
type View struct {
	DeviceID   string     `json:"device_id"`
	Version    int64      `json:"version"`
	Context    Context    `json:"context"`
	Settings   Settings   `json:"settings"`
	Previous   *ItemView  `json:"previous"`
	Current    *ItemView  `json:"current"`
	PositionMs int64      `json:"position_ms"`
	Upcoming   []ItemView `json:"upcoming"`
	WindowSize int        `json:"window_size"`
	Counts     Counts     `json:"counts"`
	Ended      bool       `json:"ended"`
	UpdatedAt  time.Time  `json:"updated_at"`
}

func (s *Service) itemView(it Item, liked map[string]string) ItemView {
	v := ItemView{ID: it.ID, Part: it.Part, Source: it.Source, TrackID: it.TrackID, AlbumID: it.AlbumID, VideoID: it.VideoID,
		Title: it.Title, Artist: it.Artist, Album: it.Album, DurationMs: it.DurationMs, CoverURL: it.CoverURL, Format: it.Format,
		Reason: it.Reason, Unavailable: it.Unavailable, Liked: liked[it.Key()] == FeedbackLike}
	if it.Source == SourceYouTube && it.VideoID != "" {
		ready := false
		if s.o.YouTube != nil {
			ready, _ = s.o.YouTube.State(it.VideoID)
		}
		v.Ready = &ready
		v.AudioURL = "/api/v1/music/youtube/passing/" + it.VideoID + "/audio"
	}
	return v
}

func (s *Service) view(ctx context.Context, st Stored, limit int) View {
	q := st.Queue
	if limit <= 0 {
		limit = 100
	}
	limit = min(limit, 500)
	v := View{DeviceID: id.Encode(id.Device, st.Device), Version: st.Version, Context: q.Context, Settings: q.Settings,
		WindowSize: Window, Ended: q.Ended, UpdatedAt: st.UpdatedAt, Upcoming: []ItemView{}}
	var shown []Item
	if q.Current > 0 {
		shown = append(shown, q.Items[q.Current-1])
	}
	if cur, ok := q.CurrentItem(); ok {
		shown = append(shown, cur)
	}
	end := min(len(q.Items), q.upcoming()+limit)
	if q.upcoming() < end {
		shown = append(shown, q.Items[q.upcoming():end]...)
	}
	keys := make([]string, 0, len(shown))
	for _, it := range shown {
		keys = append(keys, it.Key())
	}
	liked, err := s.o.Store.FeedbackOf(ctx, st.Account, keys)
	if err != nil {
		liked = map[string]string{}
	}
	if q.Current > 0 {
		pv := s.itemView(q.Items[q.Current-1], liked)
		v.Previous = &pv
	}
	if cur, ok := q.CurrentItem(); ok {
		cv := s.itemView(cur, liked)
		v.Current = &cv
		if st.PositionItem == cur.ID {
			v.PositionMs = st.PositionMs
		}
	}
	if q.upcoming() < end {
		for _, it := range q.Items[q.upcoming():end] {
			v.Upcoming = append(v.Upcoming, s.itemView(it, liked))
		}
	}
	for i, it := range q.Items {
		switch {
		case i < q.Current:
			v.Counts.Played++
		case i == q.Current:
		case it.Part == PartNextUp:
			v.Counts.NextUp++
		case it.Part == PartContext:
			v.Counts.Context++
		case it.Part == PartAuto:
			v.Counts.Auto++
		}
	}
	return v
}

// Get reads this device's queue.
func (s *Service) Get(ctx context.Context, p identity.Principal, limit int) (View, error) {
	if err := allowed(p); err != nil {
		return View{}, err
	}
	st, ok, err := s.o.Store.Queue(ctx, p.AccountID, p.DeviceID)
	if err != nil {
		return View{}, err
	}
	if !ok {
		return View{}, ErrNoQueue
	}
	return s.view(ctx, st, limit), nil
}

// ---------- changing a queue ----------

// change runs fn on this device's queue under its lock: ifMatch, when not 0,
// must be its version. fn says whether it changed it; then the version goes
// up, the queue is kept and the event published.
func (s *Service) change(ctx context.Context, p identity.Principal, ifMatch int64, reason string, fn func(st *Stored) (bool, error)) (View, error) {
	if err := allowed(p); err != nil {
		return View{}, err
	}
	unlock := s.lock(p.AccountID, p.DeviceID)
	defer unlock()
	st, ok, err := s.o.Store.Queue(ctx, p.AccountID, p.DeviceID)
	if err != nil {
		return View{}, err
	}
	if !ok {
		return View{}, ErrNoQueue
	}
	if ifMatch != 0 && ifMatch != st.Version {
		return s.view(ctx, st, 0), ErrConflict
	}
	changed, err := fn(&st)
	if err != nil {
		return View{}, err
	}
	if changed {
		if err := s.save(ctx, &st, reason); err != nil {
			return View{}, err
		}
	}
	return s.view(ctx, st, 0), nil
}

func (s *Service) save(ctx context.Context, st *Stored, reason string) error {
	st.Version++
	st.UpdatedAt = s.now()
	st.Queue.trim()
	if err := s.o.Store.SaveQueue(ctx, *st); err != nil {
		return err
	}
	s.publish(st.Account, st.Device, st.Version, reason)
	return nil
}

// QueueEvent is the music.queue / changed event: read the queue again.
type QueueEvent struct {
	DeviceID string `json:"device_id"`
	Version  int64  `json:"version"`
	Reason   string `json:"reason"`
}

// Event reasons.
const (
	EventStarted     = "started"
	EventAdvanced    = "advanced"
	EventEdited      = "edited"
	EventSettings    = "settings"
	EventTransferred = "transferred"
	EventMovedAway   = "moved_away"
)

func (s *Service) publish(account, device id.ID, version int64, reason string) {
	if s.o.Bus == nil {
		return
	}
	acc, dev := account, device
	s.o.Bus.Publish("music.queue", "changed", QueueEvent{DeviceID: id.Encode(id.Device, device), Version: version, Reason: reason},
		events.Audience{Account: &acc, Device: &dev})
}

// StartRequest launches music: what, from which song, mixed or not. Song
// describes a YouTube song launched alone, which has no page to read.
type StartRequest struct {
	Context ContextRef
	Start   string // a track or video of the context
	Shuffle *bool
}

// ContextRef names what to launch.
type ContextRef struct {
	Kind string    `json:"kind"`
	ID   string    `json:"id"`
	Song *SongMeta `json:"song,omitempty"`
}

// SongMeta describes a YouTube song: the clients have it from the shelf.
type SongMeta struct {
	VideoID    string `json:"video_id,omitempty"`
	TrackID    string `json:"track_id,omitempty"`
	Title      string `json:"title"`
	Artist     string `json:"artist"`
	Album      string `json:"album,omitempty"`
	DurationMs int64  `json:"duration_ms,omitempty"`
	Image      string `json:"image,omitempty"`
}

var (
	publicID = regexp.MustCompile(`^[a-z]{3}_[0-9A-Z]{26}$`)
	videoID  = regexp.MustCompile(`^[A-Za-z0-9_-]{6,20}$`)
	ytPage   = regexp.MustCompile(`^[A-Za-z0-9_-]{2,64}$`)
)

// Start replaces this device's queue.
func (s *Service) Start(ctx context.Context, p identity.Principal, in StartRequest) (View, error) {
	if err := allowed(p); err != nil {
		return View{}, err
	}
	set, err := s.Settings(ctx, p)
	if err != nil {
		return View{}, err
	}
	play := Settings{Autoplay: set.Autoplay, Shuffle: set.Shuffle, Repeat: set.Repeat}
	if in.Shuffle != nil {
		play.Shuffle = *in.Shuffle
	}
	c, songs, seed, err := s.resolve(ctx, p, in.Context)
	if err != nil {
		return View{}, err
	}
	if len(songs) == 0 {
		return View{}, ErrNotFound
	}
	start := 0
	if in.Start != "" {
		start = -1
		for i, sg := range songs {
			if sg.TrackID == in.Start || sg.VideoID == in.Start {
				start = i
				break
			}
		}
		if start < 0 {
			return View{}, errInvalid("start: a song of this context expected")
		}
	}
	var q Queue
	s.shuffle(func(r *rand.Rand) { q = newQueue(c, songs, start, play, seed, r) })
	if c.Kind == KindTrack || c.Kind == KindRadio {
		if _, ok := q.CurrentItem(); ok {
			q.Items[q.Current].Reason = &Reason{Code: ReasonSeed, Text: "Votre choix"}
		}
	}
	unlock := s.lock(p.AccountID, p.DeviceID)
	defer unlock()
	old, _, err := s.o.Store.Queue(ctx, p.AccountID, p.DeviceID)
	if err != nil {
		return View{}, err
	}
	st := Stored{Account: p.AccountID, Device: p.DeviceID, Version: old.Version, Queue: q}
	s.fill(ctx, p, &st.Queue)
	s.prepare(&st.Queue)
	if err := s.save(ctx, &st, EventStarted); err != nil {
		return View{}, err
	}
	return s.view(ctx, st, 0), nil
}

// Change sets the settings of this listening; autoplay, shuffle and repeat
// (but "one") become the account's too.
type Change struct {
	Autoplay *bool
	Shuffle  *bool
	Repeat   *string
}

// Change applies PATCH /music/queue.
func (s *Service) Change(ctx context.Context, p identity.Principal, ifMatch int64, c Change) (View, error) {
	if c.Repeat != nil && *c.Repeat != RepeatOff && *c.Repeat != RepeatAll && *c.Repeat != RepeatOne {
		return View{}, errInvalid("repeat: off, all or one")
	}
	v, err := s.change(ctx, p, ifMatch, EventSettings, func(st *Stored) (bool, error) {
		q := &st.Queue
		if c.Shuffle != nil && *c.Shuffle != q.Settings.Shuffle {
			s.shuffle(func(r *rand.Rand) { q.setShuffle(*c.Shuffle, r) })
		}
		if c.Autoplay != nil {
			q.Settings.Autoplay = *c.Autoplay
		}
		if c.Repeat != nil {
			q.Settings.Repeat = *c.Repeat
		}
		if !q.Settings.Autoplay || q.Settings.Repeat != RepeatOff {
			q.clear(PartAuto) // the radio only follows when nothing else does
		}
		s.fill(ctx, p, q)
		s.prepare(q)
		return true, nil
	})
	if err != nil {
		return v, err
	}
	if set, err := s.Settings(ctx, p); err == nil {
		if c.Autoplay != nil {
			set.Autoplay = *c.Autoplay
		}
		if c.Shuffle != nil {
			set.Shuffle = *c.Shuffle
		}
		if c.Repeat != nil && *c.Repeat != RepeatOne {
			set.Repeat = *c.Repeat
		}
		if err := s.o.Store.SaveSettings(ctx, p.AccountID, set, s.now()); err != nil {
			s.o.Logger.WarnContext(ctx, "music settings not kept", slog.Any("err", err))
		}
	}
	return v, nil
}

// Advance takes reports of what the client played, in order. It never refuses
// one: the queue is reconciled with each.
func (s *Service) Advance(ctx context.Context, p identity.Principal, reports []Report) (View, error) {
	if len(reports) == 0 || len(reports) > 500 {
		return View{}, errInvalid("reports: 1 to 500")
	}
	for _, r := range reports {
		switch r.Reason {
		case ReportEnded, ReportSkipped, ReportPrevious, ReportJump:
		default:
			return View{}, errInvalid("reason: ended, skipped, previous or jump")
		}
		if r.ItemID == "" && r.TrackID == "" && r.VideoID == "" {
			return View{}, errInvalid("item_id, track_id or video_id expected")
		}
		if r.TrackID != "" && !publicID.MatchString(r.TrackID) || r.VideoID != "" && !videoID.MatchString(r.VideoID) || r.PlayedMs < 0 {
			return View{}, errInvalid("track_id, video_id or played_ms: malformed")
		}
	}
	return s.change(ctx, p, 0, EventAdvanced, func(st *Stored) (bool, error) {
		q := &st.Queue
		now := s.now()
		var plays []Play
		for _, r := range reports {
			if pl := q.apply(r, now); pl != nil {
				plays = append(plays, Play{Song: pl.Song.Key(), Artist: pl.Song.Artist, PlayedMs: pl.Ms, Skipped: pl.Skipped, At: pl.At})
				q.tickAvoid()
			}
		}
		if len(plays) > 0 {
			if err := s.o.Store.AddPlays(ctx, p.AccountID, plays); err != nil {
				s.o.Logger.WarnContext(ctx, "music plays not kept", slog.Any("err", err))
			}
		}
		s.checkWindow(ctx, p, q)
		if q.Settings.Repeat == RepeatAll && q.remaining() == 0 {
			s.shuffle(func(r *rand.Rand) { q.repeatContext(r) })
		}
		s.fill(ctx, p, q)
		q.settle()
		s.prepare(q)
		return true, nil
	})
}

// Position keeps where the current song is: no new version, no event.
func (s *Service) Position(ctx context.Context, p identity.Principal, itemID string, ms int64) error {
	if err := allowed(p); err != nil {
		return err
	}
	if ms < 0 || itemID == "" || len(itemID) > 20 {
		return errInvalid("item_id and position_ms expected")
	}
	return s.o.Store.SavePosition(ctx, p.AccountID, p.DeviceID, itemID, ms, s.now())
}

// Add puts songs in "À suivre": "next" plays them right after the current
// song, "last" after what was added before.
func (s *Service) Add(ctx context.Context, p identity.Principal, ifMatch int64, mode string, metas []SongMeta) (View, error) {
	if mode != "next" && mode != "last" {
		return View{}, errInvalid("mode: next or last")
	}
	if len(metas) == 0 || len(metas) > 50 {
		return View{}, errInvalid("tracks: 1 to 50")
	}
	songs, err := s.songsOf(ctx, p, metas)
	if err != nil {
		return View{}, err
	}
	if len(songs) == 0 {
		return View{}, ErrNotFound
	}
	if err := allowed(p); err != nil {
		return View{}, err
	}
	// A device without a queue gets one, of these songs alone.
	unlock := s.lock(p.AccountID, p.DeviceID)
	_, ok, err := s.o.Store.Queue(ctx, p.AccountID, p.DeviceID)
	unlock()
	if err != nil {
		return View{}, err
	}
	if !ok {
		set, _ := s.Settings(ctx, p)
		st := Stored{Account: p.AccountID, Device: p.DeviceID,
			Queue: Queue{Context: Context{Kind: KindPlaylist, Title: "À suivre"}, Settings: Settings{Autoplay: set.Autoplay, Repeat: RepeatOff}, Current: -1, Ended: true}}
		st.Queue.addNextUp(songs, true)
		unlock := s.lock(p.AccountID, p.DeviceID)
		defer unlock()
		if err := s.save(ctx, &st, EventStarted); err != nil {
			return View{}, err
		}
		return s.view(ctx, st, 0), nil
	}
	return s.change(ctx, p, ifMatch, EventEdited, func(st *Stored) (bool, error) {
		if n := countPart(st.Queue, PartNextUp); n+len(songs) > maxNextUp {
			return false, errInvalid("À suivre: 500 songs at most")
		}
		st.Queue.addNextUp(songs, mode == "next")
		s.prepare(&st.Queue)
		return true, nil
	})
}

func countPart(q Queue, part string) int {
	n := 0
	for i := q.upcoming(); i < len(q.Items); i++ {
		if q.Items[i].Part == part {
			n++
		}
	}
	return n
}

// Remove takes an upcoming song away.
func (s *Service) Remove(ctx context.Context, p identity.Principal, ifMatch int64, itemID string) (View, error) {
	return s.change(ctx, p, ifMatch, EventEdited, func(st *Stored) (bool, error) {
		if !st.Queue.remove(itemID) {
			return false, &Error{"not_found", http.StatusNotFound, "No such song to come in the queue"}
		}
		s.fill(ctx, p, &st.Queue)
		s.prepare(&st.Queue)
		return true, nil
	})
}

// Order puts these upcoming songs first, in this order.
func (s *Service) Order(ctx context.Context, p identity.Principal, ifMatch int64, itemIDs []string) (View, error) {
	if len(itemIDs) > maxItems {
		return View{}, errInvalid("item_ids: too many")
	}
	return s.change(ctx, p, ifMatch, EventEdited, func(st *Stored) (bool, error) {
		if !st.Queue.order(itemIDs) {
			return false, errInvalid("item_ids: songs to come of this queue, once each")
		}
		s.prepare(&st.Queue)
		return true, nil
	})
}

// Clear empties what comes, or "À suivre" or the radio alone.
func (s *Service) Clear(ctx context.Context, p identity.Principal, ifMatch int64, part string) (View, error) {
	if part != "" && part != PartNextUp && part != PartAuto && part != PartContext {
		return View{}, errInvalid("part: next_up, context or auto")
	}
	return s.change(ctx, p, ifMatch, EventEdited, func(st *Stored) (bool, error) {
		st.Queue.clear(part)
		if part == PartAuto || part == "" {
			// Emptied by hand: the radio does not come back at once.
			return true, nil
		}
		s.fill(ctx, p, &st.Queue)
		s.prepare(&st.Queue)
		return true, nil
	})
}

// ---------- resume, and listening elsewhere ----------

// Summary is a queue of the account, for "Reprendre la musique".
type Summary struct {
	DeviceID   string    `json:"device_id"`
	DeviceName string    `json:"device_name"`
	Current    *ItemView `json:"current"`
	PositionMs int64     `json:"position_ms"`
	Context    Context   `json:"context"`
	Version    int64     `json:"version"`
	ThisDevice bool      `json:"this_device"`
	UpdatedAt  time.Time `json:"updated_at"`
}

// Queues lists the account's queues, the latest first.
func (s *Service) Queues(ctx context.Context, p identity.Principal) ([]Summary, error) {
	if err := allowed(p); err != nil {
		return nil, err
	}
	all, err := s.o.Store.Queues(ctx, p.AccountID)
	if err != nil {
		return nil, err
	}
	out := []Summary{}
	for _, st := range all {
		v := s.view(ctx, st, 1)
		out = append(out, Summary{DeviceID: v.DeviceID, DeviceName: st.DeviceName, Current: v.Current, PositionMs: v.PositionMs,
			Context: v.Context, Version: v.Version, ThisDevice: st.Device == p.DeviceID, UpdatedAt: st.UpdatedAt})
	}
	return out, nil
}

// Transfer copies a queue from another device of the account onto this one
// (from, "Reprendre la musique"), or this one's onto another device of the
// account or a TV it may drive (to, "Écouter sur…"), at the same song and
// position. The device left is told, to stop.
func (s *Service) Transfer(ctx context.Context, p identity.Principal, from, to id.ID) (View, error) {
	if err := allowed(p); err != nil {
		return View{}, err
	}
	if (from == id.ID{}) == (to == id.ID{}) {
		return View{}, errInvalid("from or to expected")
	}
	srcAcc, srcDev, dstAcc, dstDev := p.AccountID, from, p.AccountID, p.DeviceID
	if (to != id.ID{}) {
		srcDev, dstDev = p.DeviceID, to
		if to == p.DeviceID {
			return View{}, errInvalid("to: another device")
		}
		if acc, _, ok := s.tv(p, to); ok {
			dstAcc = acc
		} else if _, ok, err := s.o.Store.AccountDevice(ctx, p.AccountID, to); err != nil {
			return View{}, err
		} else if !ok {
			return View{}, ErrNoDevice
		}
	} else if from == p.DeviceID {
		return View{}, errInvalid("from: another device")
	}
	src, ok, err := s.o.Store.Queue(ctx, srcAcc, srcDev)
	if err != nil {
		return View{}, err
	}
	if !ok {
		return View{}, ErrNoQueue
	}
	unlock := s.lock(dstAcc, dstDev)
	defer unlock()
	old, _, err := s.o.Store.Queue(ctx, dstAcc, dstDev)
	if err != nil {
		return View{}, err
	}
	st := Stored{Account: dstAcc, Device: dstDev, Version: old.Version, Queue: src.Queue, PositionItem: src.PositionItem, PositionMs: src.PositionMs}
	if dstAcc != srcAcc {
		// Another account's TV: its own tastes and feedback from now on;
		// what this account refused stays out.
		st.Queue.Skipped = append(st.Queue.Skipped, s.refusedKeys(ctx, srcAcc)...)
	}
	if err := s.save(ctx, &st, EventTransferred); err != nil {
		return View{}, err
	}
	if (to != id.ID{}) {
		s.publish(src.Account, src.Device, src.Version, EventMovedAway)
	}
	if dstAcc != p.AccountID {
		return View{DeviceID: id.Encode(id.Device, dstDev), Version: st.Version, Context: st.Queue.Context, Settings: st.Queue.Settings, Upcoming: []ItemView{}}, nil
	}
	return s.view(ctx, st, 0), nil
}

func (s *Service) tv(p identity.Principal, device id.ID) (id.ID, string, bool) {
	if s.o.TVs == nil {
		return id.ID{}, "", false
	}
	return s.o.TVs.Drivable(p, device)
}

func (s *Service) refusedKeys(ctx context.Context, account id.ID) []string {
	fs, err := s.o.Store.Feedback(ctx, account, FeedbackNotThis, 1000)
	if err != nil {
		return nil
	}
	var out []string
	for _, f := range fs {
		out = append(out, f.Song.keys()...)
	}
	return out
}

// ---------- the window ----------

// checkWindow marks the songs of the window that can no longer play: a file
// gone or a right withdrawn, a song YouTube refused.
func (s *Service) checkWindow(ctx context.Context, p identity.Principal, q *Queue) {
	var ids []id.ID
	idx := map[id.ID][]int{}
	for i := max(q.Current, 0); i < len(q.Items) && i <= q.Current+Window; i++ {
		it := q.Items[i]
		if it.Unavailable != "" {
			continue
		}
		switch it.Source {
		case SourceLibrary:
			if t, err := id.Decode(id.Item, it.TrackID); err == nil {
				ids = append(ids, t)
				idx[t] = append(idx[t], i)
			}
		case SourceYouTube:
			if s.o.YouTube != nil {
				if _, failed := s.o.YouTube.State(it.VideoID); failed {
					q.Items[i].Unavailable = "refused"
				}
			}
		}
	}
	if len(ids) == 0 {
		return
	}
	got, err := s.o.Library.RadioTracksByID(ctx, p, ids)
	if err != nil {
		return
	}
	for t, is := range idx {
		r, ok := got[t]
		for _, i := range is {
			if !ok {
				q.Items[i].Unavailable = "gone"
			} else if !r.Track.Available {
				q.Items[i].Unavailable = "offline"
			}
		}
	}
	if cur, ok := q.CurrentItem(); ok && cur.Unavailable != "" {
		q.Current = q.nextPlayable(q.Current)
		if q.Current >= len(q.Items) {
			q.Current = len(q.Items)
		}
		q.settle()
	}
}

// prepare brings the next passing song, and it alone: the current one if it
// is not here yet, else the first of the window (ADR 0057 §3).
func (s *Service) prepare(q *Queue) {
	if s.o.YouTube == nil {
		return
	}
	for i := max(q.Current, 0); i < len(q.Items) && i <= q.Current+Window; i++ {
		it := q.Items[i]
		if it.Source != SourceYouTube || it.Unavailable != "" {
			continue
		}
		ready, failed := s.o.YouTube.State(it.VideoID)
		if failed {
			q.Items[i].Unavailable = "refused"
			continue
		}
		if !ready {
			s.o.YouTube.Prepare(it.VideoID)
		}
		if i > q.Current || !ready {
			return // one at a time
		}
	}
}

// fill adds the radio when it is wanted. A seed whose radio runs dry gives
// way to the songs played last, so that the radio does not stop.
func (s *Service) fill(ctx context.Context, p identity.Principal, q *Queue) {
	if !q.radioWanted() {
		return
	}
	if q.Context.Mix && s.goOnMix(ctx, p, q) {
		q.settle()
		return
	}
	var seeds []Song
	tried := map[string]bool{}
	addSeed := func(sg Song) {
		if sg.Title == "" && sg.TrackID == "" && sg.VideoID == "" || tried[sg.Key()] {
			return
		}
		tried[sg.Key()] = true
		seeds = append(seeds, sg)
	}
	addSeed(q.Seed)
	if cur, ok := q.CurrentItem(); ok {
		addSeed(cur.Song)
	}
	for i := len(q.Items) - 1; i >= 0 && len(seeds) < 4; i-- {
		if q.Items[i].Unavailable == "" {
			addSeed(q.Items[i].Song)
		}
	}
	added := 0
	for _, seed := range seeds {
		in := radioInput{seed: seed, seen: q.seen(), avoid: q.Avoid, lastArtist: q.lastArtist(), n: radioPack - added}
		for _, c := range s.draw(ctx, p, in) {
			r := c.reason
			q.Items = append(q.Items, q.newItem(PartAuto, c.song, &r))
			added++
		}
		if added >= radioPack/2 {
			break
		}
	}
	q.settle()
}

// goOnMix adds what a Mix of YouTube Music plays after its last song here,
// in the Mix's order; false when the module gives nothing (the radio then
// follows, as after any playlist).
func (s *Service) goOnMix(ctx context.Context, p identity.Principal, q *Queue) bool {
	yt := s.youtube(p)
	if yt == nil {
		return false
	}
	last := ""
	for i := len(q.Items) - 1; i >= 0 && last == ""; i-- {
		last = q.Items[i].Song.VideoID
	}
	if last == "" {
		return false
	}
	radio, err := yt.Radio(ctx, ytmusicwire.RadioRequest{Video: last, Mix: strings.TrimPrefix(q.Context.ID, "VL")})
	if err != nil || len(radio.Items) == 0 {
		return false
	}
	seen := q.seen()
	why := Reason{ReasonYouTubeRadio, "Suite du Mix"}
	if q.Context.Title != "" {
		why.Text = "Suite de « " + q.Context.Title + " »"
	}
	added := 0
	for _, sg := range s.recogniseEach(ctx, p, radio.Items) {
		if sg.Source == "" || seen[sg.Key()] {
			continue
		}
		seen[sg.Key()] = true
		r := why
		q.Items = append(q.Items, q.newItem(PartAuto, sg, &r))
		if added++; added >= radioPack {
			break
		}
	}
	return added > 0
}

// ---------- the radio ----------

// draw is the radio's choice of in.n songs after a seed.
func (s *Service) draw(ctx context.Context, p identity.Principal, in radioInput) []candidate {
	t := s.tastesOf(ctx, p)
	if in.refused == nil {
		in.refused = map[string]bool{}
		for _, k := range s.refusedKeys(ctx, p.AccountID) {
			in.refused[k] = true
		}
	}
	seedKey := artistOf(in.seed)
	var cands []candidate
	addRows := func(rows []catalog.RadioTrack, reason func(catalog.RadioTrack) (Reason, bool), score float64) {
		for _, r := range rows {
			if why, ok := reason(r); ok {
				cands = append(cands, candidate{song: songOfTrack(r), reason: why, score: score})
			}
		}
	}
	lib := s.o.Library
	if in.seed.Artist != "" {
		if rows, err := lib.RadioTracks(ctx, p, catalog.RadioQuery{Artists: []string{in.seed.Artist}, Limit: 20}); err == nil {
			addRows(rows, func(catalog.RadioTrack) (Reason, bool) {
				return Reason{ReasonSameArtist, "Même artiste"}, true
			}, 1.0)
		}
	}
	if next := t.after[seedKey]; len(next) > 0 {
		type kv struct {
			k string
			n int
		}
		var all []kv
		for k, n := range next {
			all = append(all, kv{k, n})
		}
		sort.Slice(all, func(i, j int) bool { return all[i].n > all[j].n || all[i].n == all[j].n && all[i].k < all[j].k })
		var names []string
		for i := 0; i < len(all) && i < 6; i++ {
			names = append(names, t.name[all[i].k])
		}
		if rows, err := lib.RadioTracks(ctx, p, catalog.RadioQuery{Artists: names, Limit: 30}); err == nil {
			addRows(rows, func(catalog.RadioTrack) (Reason, bool) {
				return Reason{ReasonListenedAfter, "Souvent écouté après " + in.seed.Artist}, true
			}, 1.2)
		}
	}
	if len(in.seed.Genres) > 0 {
		if rows, err := lib.RadioTracks(ctx, p, catalog.RadioQuery{Genres: in.seed.Genres, Limit: 30}); err == nil {
			addRows(rows, func(r catalog.RadioTrack) (Reason, bool) {
				if g := sharedGenre(in.seed.Genres, r.Genres); g != "" {
					return Reason{ReasonSameGenre, "Même genre : " + g}, true
				}
				return Reason{}, false
			}, 0.8)
		}
	}
	if tops := t.top(8, seedKey); len(tops) > 0 {
		names := make([]string, len(tops))
		for i, k := range tops {
			names[i] = t.name[k]
		}
		if rows, err := lib.RadioTracks(ctx, p, catalog.RadioQuery{Artists: names, Limit: 30}); err == nil {
			addRows(rows, func(r catalog.RadioTrack) (Reason, bool) {
				if len(in.seed.Genres) > 0 && sharedGenre(in.seed.Genres, r.Genres) == "" {
					return Reason{}, false // tastes, but not this mood
				}
				name := firstNonEmpty(t.name[catalog.ArtistKey(r.Track.Artist)], t.name[r.ArtistKey], r.Track.Artist)
				return Reason{ReasonTaste, "Parce que vous écoutez " + name}, true
			}, 0.7)
		}
	}
	if yt := s.youtube(p); yt != nil {
		radio := s.youTubeRadio(ctx, p, yt, in.seed)
		refs := make([]catalog.SongRef, len(radio.Items))
		for i, it := range radio.Items {
			refs[i] = catalog.SongRef{Video: it.ID, Artist: firstNonEmpty(it.Artist, it.Subtitle), Title: it.Title, Ms: int64(it.Seconds) * 1000}
		}
		here, _ := lib.TracksOfVideos(ctx, p, refs)
		why := Reason{ReasonYouTubeRadio, "Radio YouTube de " + firstNonEmpty(in.seed.Title, in.seed.Artist)}
		for i, it := range radio.Items {
			score := max(1.1-0.01*float64(i), 0.5)
			if r, ok := here[i]; ok {
				cands = append(cands, candidate{song: songOfTrack(r), reason: why, score: score})
			} else if videoID.MatchString(it.ID) {
				cands = append(cands, candidate{song: songOfYouTube(it), reason: why, score: score})
			}
		}
	}
	for i := range cands {
		cands[i].score *= t.weight(artistOf(cands[i].song))
		if cands[i].song.Source == SourceLibrary {
			cands[i].score *= libraryBonus
		}
	}
	var out []candidate
	s.shuffle(func(r *rand.Rand) { out = pick(cands, in, t, r) })
	return out
}

func sharedGenre(a, b []string) string {
	for _, x := range a {
		for _, y := range b {
			if strings.EqualFold(strings.TrimSpace(x), strings.TrimSpace(y)) {
				return strings.TrimSpace(x)
			}
		}
	}
	return ""
}

// youTubeRadio asks the module, kept 30 min by song. A module that fails or
// does not know the call gives nothing: the library alone plays.
func (s *Service) youTubeRadio(ctx context.Context, p identity.Principal, yt YouTube, seed Song) ytmusicwire.Radio {
	req := ytmusicwire.RadioRequest{Video: seed.VideoID, Guest: !p.IsAdmin()}
	if req.Video == "" {
		req.Artist, req.Title, req.Seconds = seed.Artist, seed.Title, int(seed.DurationMs/1000)
	}
	key := req.Video
	if key == "" {
		key = "n:" + titleKey(req.Artist, req.Title)
	}
	if req.Guest {
		key += "|guest"
	}
	now := s.now()
	s.radioMu.Lock()
	if c, ok := s.radios[key]; ok && now.Sub(c.at) < radioLife {
		s.radioMu.Unlock()
		return c.value
	}
	s.radioMu.Unlock()
	r, err := yt.Radio(ctx, req)
	if err != nil {
		s.o.Logger.DebugContext(ctx, "no YouTube radio", slog.Any("err", err))
		r = ytmusicwire.Radio{}
	}
	s.radioMu.Lock()
	if len(s.radios) > 300 {
		for k, c := range s.radios {
			if now.Sub(c.at) >= radioLife || len(s.radios) > 300 {
				delete(s.radios, k)
			}
		}
	}
	s.radios[key] = cachedRadio{at: now, value: r}
	s.radioMu.Unlock()
	return r
}

// tastesOf reads an account's tastes: its reports, and before the first of
// them its playback sessions; its "J'aime" and "Pas ce titre".
func (s *Service) tastesOf(ctx context.Context, p identity.Principal) *tastes {
	t := newTastes()
	plays, err := s.o.Store.Plays(ctx, p.AccountID, 3000)
	if err != nil {
		plays = nil
	}
	before := s.now()
	if first, ok, err := s.o.Store.FirstPlay(ctx, p.AccountID); err == nil && ok {
		before = first
	}
	if sessions, err := s.o.Library.TrackPlays(ctx, p, before, 2000); err == nil {
		for _, tp := range sessions {
			plays = append(plays, Play{Song: "t:" + id.Encode(id.Item, tp.TrackID), Artist: firstNonEmpty(tp.Artist, tp.AlbumArt),
				PlayedMs: tp.PlayedMs, Skipped: !tp.Completed && time.Duration(tp.PlayedMs)*time.Millisecond < earlySkip, At: tp.At})
		}
	}
	var likes, refused []Song
	if fs, err := s.o.Store.Feedback(ctx, p.AccountID, FeedbackLike, 1000); err == nil {
		for _, f := range fs {
			likes = append(likes, f.Song)
		}
	}
	if fs, err := s.o.Store.Feedback(ctx, p.AccountID, FeedbackNotThis, 1000); err == nil {
		for _, f := range fs {
			refused = append(refused, f.Song)
		}
	}
	t.build(plays, likes, refused)
	return t
}

// RadioView is GET /music/radio: the radio of a seed, nothing kept.
type RadioView struct {
	Seed  ItemView   `json:"seed"`
	Items []ItemView `json:"items"`
}

// Radio draws the radio of a seed: a track, an album, an artist of the
// library, or a YouTube video (with meta).
func (s *Service) Radio(ctx context.Context, p identity.Principal, seed ContextRef, limit int) (RadioView, error) {
	if err := allowed(p); err != nil {
		return RadioView{}, err
	}
	if limit <= 0 {
		limit = 30
	}
	limit = min(limit, 100)
	seed.Kind = KindRadio
	_, songs, sd, err := s.resolve(ctx, p, seed)
	if err != nil {
		return RadioView{}, err
	}
	if len(songs) == 0 {
		return RadioView{}, ErrNotFound
	}
	q := Queue{Items: []Item{{ID: "0", Song: sd}}, Current: 0}
	in := radioInput{seed: sd, seen: q.seen(), lastArtist: artistOf(sd), n: limit}
	out := RadioView{Seed: s.itemView(Item{ID: "seed", Part: PartContext, Song: sd}, nil), Items: []ItemView{}}
	for i, c := range s.draw(ctx, p, in) {
		r := c.reason
		out.Items = append(out.Items, s.itemView(Item{ID: strconv.Itoa(i + 1), Part: PartAuto, Song: c.song, Reason: &r}, nil))
	}
	return out, nil
}

// YouTubeRadio is YouTube Music's radio of a song, as the module gives it.
func (s *Service) YouTubeRadio(ctx context.Context, p identity.Principal, video, artist, title string, ms int64) (ytmusicwire.Radio, error) {
	if err := allowed(p); err != nil {
		return ytmusicwire.Radio{}, err
	}
	yt := s.youtube(p)
	if yt == nil {
		return ytmusicwire.Radio{}, ErrForbidden
	}
	if video != "" && !videoID.MatchString(video) || video == "" && (strings.TrimSpace(title) == "" || len(title) > 300 || len(artist) > 300) {
		return ytmusicwire.Radio{}, errInvalid("video, or artist and title, expected")
	}
	r := s.youTubeRadio(ctx, p, yt, Song{VideoID: video, Artist: artist, Title: title, DurationMs: ms})
	if r.Items == nil {
		r.Items = []ytmusicwire.Item{}
	}
	return r, nil
}

// ---------- feedback ----------

// FeedbackRequest is POST /music/feedback.
type FeedbackRequest struct {
	Action  string
	TrackID string
	VideoID string
	ItemID  string
	Song    *SongMeta
}

// Feedback actions.
const (
	ActionLike        = "like"
	ActionUnlike      = "unlike"
	ActionNotThis     = "not_this"
	ActionUndoNotThis = "undo_not_this"
)

// SendFeedback keeps a "J'aime" or a "Pas ce titre", on this server only.
// "Pas ce titre" also takes the song out of this device's queue.
func (s *Service) SendFeedback(ctx context.Context, p identity.Principal, in FeedbackRequest) error {
	if err := allowed(p); err != nil {
		return err
	}
	switch in.Action {
	case ActionLike, ActionUnlike, ActionNotThis, ActionUndoNotThis:
	default:
		return errInvalid("action: like, unlike, not_this or undo_not_this")
	}
	song, err := s.feedbackSong(ctx, p, in)
	if err != nil {
		return err
	}
	key := song.Key()
	now := s.now()
	switch in.Action {
	case ActionLike:
		if err := s.o.Store.SetFeedback(ctx, p.AccountID, Feedback{Song: song, Kind: FeedbackLike, At: now}); err != nil {
			return err
		}
		if song.Source == SourceYouTube {
			if yt := s.youtube(p); yt != nil {
				yt.Liked(ctx, p, song.VideoID)
			}
		}
	case ActionUnlike:
		return s.o.Store.DeleteFeedback(ctx, p.AccountID, key, FeedbackLike)
	case ActionUndoNotThis:
		return s.o.Store.DeleteFeedback(ctx, p.AccountID, key, FeedbackNotThis)
	case ActionNotThis:
		if err := s.o.Store.SetFeedback(ctx, p.AccountID, Feedback{Song: song, Kind: FeedbackNotThis, At: now}); err != nil {
			return err
		}
		_, err := s.change(ctx, p, 0, EventEdited, func(st *Stored) (bool, error) {
			q := &st.Queue
			keys := map[string]bool{}
			for _, k := range song.keys() {
				keys[k] = true
			}
			changed := false
			for i := len(q.Items) - 1; i > q.Current; i-- {
				for _, k := range q.Items[i].keys() {
					if keys[k] {
						q.Items = append(q.Items[:i], q.Items[i+1:]...)
						changed = true
						break
					}
				}
			}
			q.Skipped = append(q.Skipped, song.keys()...)
			if changed {
				s.fill(ctx, p, q)
				s.prepare(q)
			}
			return true, nil
		})
		if err != nil && !errors.Is(err, ErrNoQueue) {
			return err
		}
	}
	return nil
}

// feedbackSong finds the song a feedback is about: the queue's item, a
// track of the library, or a YouTube song described by the client.
func (s *Service) feedbackSong(ctx context.Context, p identity.Principal, in FeedbackRequest) (Song, error) {
	if in.ItemID != "" {
		st, ok, err := s.o.Store.Queue(ctx, p.AccountID, p.DeviceID)
		if err != nil {
			return Song{}, err
		}
		if ok {
			if i := st.Queue.index(in.ItemID); i >= 0 {
				return st.Queue.Items[i].Song, nil
			}
		}
		if in.TrackID == "" && in.VideoID == "" {
			return Song{}, &Error{"not_found", http.StatusNotFound, "No such song in the queue"}
		}
	}
	meta := SongMeta{TrackID: in.TrackID, VideoID: in.VideoID}
	if in.Song != nil {
		meta = *in.Song
		meta.TrackID, meta.VideoID = in.TrackID, in.VideoID
	}
	if meta.TrackID == "" && meta.VideoID == "" {
		return Song{}, errInvalid("item_id, track_id or video_id expected")
	}
	if meta.TrackID == "" && meta.Title == "" && (in.Action == ActionUnlike || in.Action == ActionUndoNotThis) {
		return Song{Source: SourceYouTube, VideoID: meta.VideoID}, nil // only its key matters
	}
	songs, err := s.songsOf(ctx, p, []SongMeta{meta})
	if err != nil {
		return Song{}, err
	}
	if len(songs) == 0 {
		return Song{}, ErrNotFound
	}
	return songs[0], nil
}

// LikedView is a liked song.
type LikedView struct {
	ItemView
	LikedAt time.Time `json:"liked_at"`
}

// Liked lists the account's "Titres aimés", the latest first. A track no
// longer visible is left out.
func (s *Service) Liked(ctx context.Context, p identity.Principal, limit int) ([]LikedView, error) {
	songs, at, err := s.likedSongs(ctx, p, limit)
	if err != nil {
		return nil, err
	}
	out := make([]LikedView, len(songs))
	liked := map[string]string{}
	for _, sg := range songs {
		liked[sg.Key()] = FeedbackLike
	}
	for i, sg := range songs {
		out[i] = LikedView{ItemView: s.itemView(Item{ID: strconv.Itoa(i + 1), Part: PartContext, Song: sg}, liked), LikedAt: at[i]}
	}
	return out, nil
}

func (s *Service) likedSongs(ctx context.Context, p identity.Principal, limit int) ([]Song, []time.Time, error) {
	if err := allowed(p); err != nil {
		return nil, nil, err
	}
	if limit <= 0 || limit > 5000 {
		limit = 5000
	}
	fs, err := s.o.Store.Feedback(ctx, p.AccountID, FeedbackLike, limit)
	if err != nil {
		return nil, nil, err
	}
	var ids []id.ID
	for _, f := range fs {
		if f.Song.Source == SourceLibrary {
			if t, err := id.Decode(id.Item, f.Song.TrackID); err == nil {
				ids = append(ids, t)
			}
		}
	}
	rows, err := s.o.Library.RadioTracksByID(ctx, p, ids)
	if err != nil {
		return nil, nil, err
	}
	yt := s.youtube(p) != nil
	var out []Song
	var at []time.Time
	for _, f := range fs {
		switch f.Song.Source {
		case SourceLibrary:
			t, err := id.Decode(id.Item, f.Song.TrackID)
			if r, ok := rows[t]; err == nil && ok {
				out = append(out, songOfTrack(r))
				at = append(at, f.At)
			}
		case SourceYouTube:
			if yt {
				out = append(out, f.Song)
				at = append(at, f.At)
			}
		}
	}
	return out, at, nil
}
