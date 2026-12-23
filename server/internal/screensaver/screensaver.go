// Package screensaver is the TV screensaver (ADR 0043): a built-in module whose
// settings and connectors make one typed scene per account, drawn by the TV app.
// Contract: api/screensaver/scene.schema.json.
//
// Connectors are called only when a scene is asked for, and their answers
// cached: the weather 15 minutes, Home Assistant 30 seconds. A connector in
// error drops its card; the scene still answers.
package screensaver

import (
	"context"
	"fmt"
	"log/slog"
	"math/rand/v2"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/outbound"
)

// Limits of the contract.
const (
	maxBackdrops = 60
	maxCards     = 6
	poolTTL      = time.Hour // the backdrops keep their order this long: a refresh does not restart the slideshow
	tonightTTL   = 5 * time.Minute
	// refresh_s: Home Assistant's values are worth reading again every 30 s.
	refreshQuiet = 300
	refreshLive  = 30
)

// Error is an error with a stable API code.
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

// ErrOff: the module is off; the TV keeps the system's screensaver.
var ErrOff = &Error{"module_disabled", http.StatusNotFound, "the screensaver module is off"}

// Scene is what the screensaver shows for one account (the contract's root).
type Scene struct {
	Version   int        `json:"version"`
	RefreshS  int        `json:"refresh_s"`
	Settings  Settings   `json:"settings"`
	Backdrops []Backdrop `json:"backdrops"`
	Cards     []any      `json:"cards"`
}

// Settings are the clock's and the slideshow's.
type Settings struct {
	IdleMin int    `json:"idle_min"`
	Seconds bool   `json:"seconds"`
	SlideS  int    `json:"slide_s"`
	Night   *Night `json:"night,omitempty"`
}

// Night are the hours of the darker night mode, in the TV's time.
type Night struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// Backdrop is one background image.
type Backdrop struct {
	URL    string `json:"url"`
	Source string `json:"source"` // library, photo
	Title  string `json:"title,omitempty"`
	ItemID string `json:"item_id,omitempty"`
}

// Sources are what the scene is made from, within the caller's rights. Each
// may be nil: its part is then left out.
type Sources struct {
	// Library lists top-level works visible to p (rights, age limit, own
	// library left out), as catalog.Service.List does.
	Library func(ctx context.Context, p identity.Principal, q catalog.Query) (catalog.Page, error)
	// Continue is the account's « continue watching », latest first.
	Continue func(ctx context.Context, p identity.Principal, limit int) ([]catalog.ResumeEntry, error)
	// Photos lists the account's private photos, landscape ones preferred.
	Photos func(ctx context.Context, p identity.Principal, limit int) ([]Photo, error)
}

// Photo is a private photo of the caller.
type Photo struct {
	ID            string // pht_…
	Width, Height int
}

// Options configure the service.
type Options struct {
	Sources Sources
	Log     *slog.Logger
	Now     func() time.Time
	// Weather calls Open-Meteo; nil: a restricted client on its two hosts.
	Weather *outbound.Client
	// GeoURL and ForecastURL replace Open-Meteo's (tests).
	GeoURL, ForecastURL string
	// HAOptions adjusts the Home Assistant client (tests: AllowPrivate).
	HAOptions func(*outbound.Options)
}

// Service makes the scenes.
type Service struct {
	src     Sources
	log     *slog.Logger
	now     func() time.Time
	weather *weather
	ha      *homeAssistant

	mu      sync.Mutex
	cfg     config
	pools   map[id.ID]pool
	tonight map[id.ID]cached[*TonightCard]
}

type pool struct {
	background string
	rights     string // what the account might see then: a pool never outlives them
	at         time.Time
	items      []Backdrop
}

type cached[T any] struct {
	at time.Time
	v  T
}

// New returns the service, off until its module says otherwise.
func New(o Options) *Service {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	s := &Service{src: o.Sources, log: o.Log, now: o.Now, pools: map[id.ID]pool{}, tonight: map[id.ID]cached[*TonightCard]{}}
	s.weather = newWeather(o)
	s.ha = newHomeAssistant(o)
	return s
}

func (s *Service) configure(on bool, c config) {
	c.on = on
	s.mu.Lock()
	old := s.cfg
	s.cfg = c
	if old.background != c.background || !on {
		clear(s.pools)
	}
	if !on || !c.tonight {
		clear(s.tonight)
	}
	s.mu.Unlock()
	s.ha.reconfigure(c)
	if !on || !c.weather {
		s.weather.forget()
	}
}

func (s *Service) current() config {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cfg
}

// SetSources plugs in the catalogue and the private space, made after the
// modules at startup.
func (s *Service) SetSources(src Sources) {
	s.mu.Lock()
	s.src = src
	s.mu.Unlock()
}

func (s *Service) sources() Sources {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.src
}

// On reports whether the module is on.
func (s *Service) On() bool { return s.current().on }

// Scene makes the scene for p. lang ("fr", "en") words Home Assistant's values.
func (s *Service) Scene(ctx context.Context, p identity.Principal, lang string) (Scene, error) {
	c := s.current()
	if !c.on {
		return Scene{}, ErrOff
	}
	sc := Scene{Version: 1, RefreshS: refreshQuiet, Settings: Settings{IdleMin: c.idleMin, Seconds: c.seconds, SlideS: c.slideS, Night: c.night},
		Backdrops: s.backdrops(ctx, p, c), Cards: []any{}}
	if c.weather && c.city != "" {
		if w, err := s.weather.card(ctx, c.city); err != nil {
			s.log.WarnContext(ctx, "screensaver: weather", slog.Any("error", err))
		} else {
			sc.Cards = append(sc.Cards, w)
		}
	}
	if c.ha && c.haURL != nil && c.haToken != "" && len(c.entities) > 0 {
		sc.RefreshS = refreshLive
		cards, err := s.ha.cards(ctx, c, lang)
		if err != nil {
			s.log.WarnContext(ctx, "screensaver: home assistant", slog.Any("error", err))
		}
		sc.Cards = append(sc.Cards, cards...)
	}
	if c.tonight {
		if t := s.tonightCard(ctx, p); t != nil {
			// Last of the stack, and always kept when there are too many cards.
			if len(sc.Cards) >= maxCards {
				sc.Cards = sc.Cards[:maxCards-1]
			}
			sc.Cards = append(sc.Cards, t)
		}
	}
	if len(sc.Cards) > maxCards {
		sc.Cards = sc.Cards[:maxCards]
	}
	return sc, nil
}

// backdrops returns the account's pool, made again each hour.
func (s *Service) backdrops(ctx context.Context, p identity.Principal, c config) []Backdrop {
	now, rights := s.now(), fmt.Sprintf("%s %+v", p.Role, p.Policy)
	s.mu.Lock()
	pl, ok := s.pools[p.AccountID]
	s.mu.Unlock()
	ttl := poolTTL
	if ok && len(pl.items) == 0 {
		ttl = tonightTTL // nothing yet (a library being matched): look again sooner
	}
	if ok && pl.background == c.background && pl.rights == rights && now.Sub(pl.at) < ttl {
		return pl.items
	}
	var films, photos []Backdrop
	if c.background != BackgroundPhotos {
		films = s.libraryBackdrops(ctx, p)
	}
	if c.background != BackgroundLibrary {
		photos = s.photoBackdrops(ctx, p)
	}
	items := mix(films, photos)
	if len(items) > maxBackdrops {
		items = items[:maxBackdrops]
	}
	if len(items) == 0 && c.background == BackgroundPhotos {
		items = s.libraryBackdrops(ctx, p) // no photo yet: better the films than nothing
	}
	s.mu.Lock()
	s.pools[p.AccountID] = pool{background: c.background, rights: rights, at: now, items: items}
	s.mu.Unlock()
	return items
}

// libraryBackdrops takes the backdrops of up to 600 works, latest added first,
// and shuffles them: images without text first, a work at most once.
func (s *Service) libraryBackdrops(ctx context.Context, p identity.Principal) []Backdrop {
	src := s.sources()
	if src.Library == nil {
		return []Backdrop{}
	}
	var clean, worded []Backdrop
	cursor := ""
	for range 3 {
		page, err := src.Library(ctx, p, catalog.Query{Sort: catalog.SortAdded, Limit: 200, Cursor: cursor})
		if err != nil {
			s.log.WarnContext(ctx, "screensaver: backdrops", slog.Any("error", err))
			break
		}
		for _, it := range page.Items {
			art, ok := backdropOf(it.Artwork)
			if !ok {
				continue
			}
			b := Backdrop{URL: art.URL, Source: "library", Title: clip(it.Title, 120), ItemID: it.ID}
			if art.HasText {
				worded = append(worded, b)
			} else {
				clean = append(clean, b)
			}
		}
		if page.NextCursor == nil {
			break
		}
		cursor = *page.NextCursor
	}
	rand.Shuffle(len(clean), func(i, j int) { clean[i], clean[j] = clean[j], clean[i] })
	rand.Shuffle(len(worded), func(i, j int) { worded[i], worded[j] = worded[j], worded[i] })
	out := append(clean, worded...)
	if len(out) > maxBackdrops {
		out = out[:maxBackdrops]
	}
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// backdropOf picks a work's backdrop: one without text if there is one.
func backdropOf(art []catalog.ArtworkView) (catalog.ArtworkView, bool) {
	var found *catalog.ArtworkView
	for i, a := range art {
		if a.Kind != "backdrop" || len(a.URL) > 300 {
			continue
		}
		if !a.HasText {
			return a, true
		}
		if found == nil {
			found = &art[i]
		}
	}
	if found != nil {
		return *found, true
	}
	return catalog.ArtworkView{}, false
}

func (s *Service) photoBackdrops(ctx context.Context, p identity.Principal) []Backdrop {
	src := s.sources()
	if src.Photos == nil {
		return nil
	}
	list, err := src.Photos(ctx, p, 200)
	if err != nil {
		s.log.WarnContext(ctx, "screensaver: photos", slog.Any("error", err))
		return nil
	}
	// A portrait photo would be cut to a band on a TV: landscape ones first.
	wide := slices.DeleteFunc(slices.Clone(list), func(ph Photo) bool { return ph.Width > 0 && ph.Height > ph.Width })
	if len(wide) == 0 {
		wide = list
	}
	out := make([]Backdrop, 0, len(wide))
	for _, ph := range wide {
		out = append(out, Backdrop{URL: "/api/v1/me/library/photos/" + ph.ID + "/file", Source: "photo"})
	}
	rand.Shuffle(len(out), func(i, j int) { out[i], out[j] = out[j], out[i] })
	return out
}

// mix alternates two lists, the rest of the longer one at the end.
func mix(a, b []Backdrop) []Backdrop {
	out := make([]Backdrop, 0, len(a)+len(b))
	for i := 0; i < max(len(a), len(b)); i++ {
		if i < len(a) {
			out = append(out, a[i])
		}
		if i < len(b) {
			out = append(out, b[i])
		}
	}
	return out
}

// TonightCard is « Ce soir sur ProtoFlix ».
type TonightCard struct {
	Kind string `json:"kind"`
	Next *Pick  `json:"next,omitempty"`
	New  []Pick `json:"new,omitempty"`
}

// Pick is a work or an episode to watch.
type Pick struct {
	ItemID   string `json:"item_id"`
	Title    string `json:"title"`
	Subtitle string `json:"subtitle,omitempty"`
	Image    string `json:"image,omitempty"`
}

func (s *Service) tonightCard(ctx context.Context, p identity.Principal) *TonightCard {
	src := s.sources()
	now := s.now()
	s.mu.Lock()
	ch, ok := s.tonight[p.AccountID]
	s.mu.Unlock()
	if ok && now.Sub(ch.at) < tonightTTL {
		return ch.v
	}
	card := &TonightCard{Kind: "tonight"}
	if src.Continue != nil {
		// Never from the private space: the screensaver is for the whole room (audit V1, 7.5).
		if list, err := src.Continue(ctx, p, 10); err != nil {
			s.log.WarnContext(ctx, "screensaver: next up", slog.Any("error", err))
		} else if i := slices.IndexFunc(list, func(e catalog.ResumeEntry) bool { return !e.Private }); i >= 0 {
			card.Next = nextPick(list[i])
		}
	}
	if src.Library != nil {
		if page, err := src.Library(ctx, p, catalog.Query{Sort: catalog.SortAdded, Limit: 4}); err != nil {
			s.log.WarnContext(ctx, "screensaver: recently added", slog.Any("error", err))
		} else {
			for _, it := range page.Items {
				if len(card.New) == 3 {
					break
				}
				if card.Next != nil && it.ID == card.Next.ItemID {
					continue
				}
				pk := Pick{ItemID: it.ID, Title: clip(it.Title, 120), Image: imageOf(it.Artwork, "backdrop", "poster")}
				if it.Year != nil {
					pk.Subtitle = strconv.Itoa(*it.Year)
				}
				card.New = append(card.New, pk)
			}
		}
	}
	if card.Next == nil && len(card.New) == 0 {
		card = nil
	}
	s.mu.Lock()
	s.tonight[p.AccountID] = cached[*TonightCard]{at: now, v: card}
	s.mu.Unlock()
	return card
}

func nextPick(e catalog.ResumeEntry) *Pick {
	pk := &Pick{ItemID: e.Item.ID, Title: clip(e.Item.Title, 120), Image: imageOf(e.Item.Artwork, "still", "thumb", "backdrop", "poster")}
	if e.ParentTitle != "" { // an episode: the series' name, then which one
		pk.Title = clip(e.ParentTitle, 120)
		var b strings.Builder
		if e.SeasonNumber != nil && e.Item.IndexNumber != nil {
			b.WriteString("S" + pad2(*e.SeasonNumber) + "E" + pad2(*e.Item.IndexNumber))
		}
		if e.Item.Title != "" {
			if b.Len() > 0 {
				b.WriteString(" · ")
			}
			b.WriteString(e.Item.Title)
		}
		pk.Subtitle = clip(b.String(), 80)
	} else if e.Item.Year != nil {
		pk.Subtitle = strconv.Itoa(*e.Item.Year)
	}
	return pk
}

// imageOf returns the first image of the first kind found, text-free first.
func imageOf(art []catalog.ArtworkView, kinds ...string) string {
	for _, k := range kinds {
		for _, wantText := range []bool{false, true} {
			for _, a := range art {
				if a.Kind == k && a.HasText == wantText && len(a.URL) <= 300 {
					return a.URL
				}
			}
		}
	}
	return ""
}

func pad2(n int) string {
	if n >= 0 && n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}
