package ai

import (
	"context"
	"errors"
	"log/slog"
	"strconv"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	ma "protoflix/server/internal/mediaanalysis"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/subtitles"
	"protoflix/server/internal/transcoding"
)

// Catalog is what the service asks of the catalogue.
type Catalog interface {
	SubtitleTargets(ctx context.Context, p identity.Principal, itemID id.ID) ([]catalog.SubtitleTarget, error)
}

// Engine reads the films (ffmpeg.Engine).
type Engine interface {
	SubtitleCues(ctx context.Context, root, rel string, stream int, length time.Duration) ([]transcoding.Cue, error)
	SubtitlePictures(ctx context.Context, root, rel string, stream, width, height int, length time.Duration, add func(n int, frame []byte)) ([]transcoding.Cue, error)
	BottomPictures(ctx context.Context, root, rel string, video, width, height, perSecond int, share float64, length time.Duration, add func(frame []byte)) error
}

// Step is a job of the service: it looks for the lines, or translates them.
type Step string

// Steps.
const (
	Prepare   Step = "prepare"
	Translate Step = "translate"
)

// Queue runs the steps in the background.
type Queue interface {
	Enqueue(ctx context.Context, step Step, work Work) (job string, err error)
	// Live says a job is still to end.
	Live(ctx context.Context, job string) bool
}

// Work names a file to work on, and the translation it is for: a job left over
// from one that was forgotten does nothing.
type Work struct {
	FileID id.ID  `json:"file_id"`
	Run    string `json:"run"`
	// For the job's label and its subject.
	Title     string `json:"-"`
	LibraryID id.ID  `json:"-"`
	ItemID    id.ID  `json:"-"`
}

// Options of a Service.
type Options struct {
	Store  *subtitles.Store
	Engine Engine // nil: no FFmpeg
	Queue  Queue
	Log    *slog.Logger
}

// Service prepares and makes translations.
type Service struct {
	o       Options
	catalog Catalog

	mu    sync.RWMutex
	conf  config
	on    bool
	model Model

	files sync.Mutex // the states on disk
}

// New returns a service.
func New(o Options) *Service {
	if o.Log == nil {
		o.Log = slog.New(slog.DiscardHandler)
	}
	return &Service{o: o, conf: config{provider: ProviderClaude, model: defaultClaude}}
}

// SetCatalog gives the catalogue, once it exists.
func (s *Service) SetCatalog(c Catalog) { s.catalog = c }

func (s *Service) setup() (config, Model, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.conf, s.model, s.on
}

// Errors, with what the API answers.
var (
	errOff      = &subtitles.Error{Code: "ai_off", Status: 409, Msg: "subtitle translation is off, or not set up"}
	errAdmin    = &subtitles.Error{Code: "forbidden", Status: 403, Msg: "translating subtitles is for administrators: it may cost money"}
	errLanguage = &subtitles.Error{Code: "validation_failed", Status: 422, Msg: "unknown language"}
	errSource   = &subtitles.Error{Code: "validation_failed", Status: 422, Msg: "source: burned, or track with track_id or from"}
	errNoSource = &subtitles.Error{Code: "ai_no_source", Status: 409, Msg: "nothing here has that source"}
	errRunning  = &subtitles.Error{Code: "ai_running", Status: 409, Msg: "a translation of this is already running"}
	errNothing  = &subtitles.Error{Code: "ai_not_ready", Status: 409, Msg: "nothing is ready to be translated"}
	errChanged  = &subtitles.Error{Code: "ai_changed", Status: 409, Msg: "the provider or the model changed since the estimate: look at it again"}
	errEngine   = &subtitles.Error{Code: "ai_no_engine", Status: 409, Msg: "ffmpeg is missing on this server"}
)

// ErrorCode is the API error code of a provider's failure.
func (f *Fault) ErrorCode() string { return f.Code }

// HTTPStatus: the fault is the provider's or the set-up's, not the server's.
func (f *Fault) HTTPStatus() int {
	switch f.Code {
	case FaultUnreachable, FaultBusy, FaultAnswer:
		return 502
	}
	return 409
}

func asFault(err error) error {
	var f *Fault
	switch {
	case errors.As(err, &f):
		return f
	case errors.Is(err, errDeclined):
		return &Fault{Code: FaultRequest}
	case errors.Is(err, errShort):
		return &Fault{Code: FaultAnswer}
	}
	return err
}

// ready gives the model, or why there is none.
func (s *Service) ready() (config, Model, error) {
	c, m, on := s.setup()
	if !on || m == nil {
		return c, nil, errOff
	}
	return c, m, nil
}

/* ---------- What a client sees ---------- */

// Setup is where lines would go, as shown before anything is.
type Setup struct {
	// Ready: switched on, with a key and a model.
	Ready    bool   `json:"ready"`
	Provider string `json:"provider"`
	Model    string `json:"model"`
	Host     string `json:"host"`
	// Home: the model runs in the house, nothing leaves it.
	Home bool `json:"home"`
	// Destination names all this for an agreement (start).
	Destination string `json:"destination"`
	PriceDate   string `json:"price_date"`
}

// Setup tells the set-up in force.
func (s *Service) Setup() Setup {
	c, m, on := s.setup()
	out := Setup{Ready: on && m != nil, Provider: c.provider, Model: c.model, Home: c.home(), Destination: c.destination(), PriceDate: PriceDate}
	if c.provider != ProviderOther || c.base != nil {
		out.Host = c.host()
	}
	return out
}

// Source kinds.
const (
	SourceBurned  = "burned"
	SourceText    = "text"
	SourcePicture = "picture"
)

// Source is something that can be translated.
type Source struct {
	Kind     string `json:"kind"` // burned, text, picture
	TrackID  string `json:"track_id,omitempty"`
	Language string `json:"language,omitempty"`
	Label    string `json:"label,omitempty"`
	Forced   bool   `json:"forced,omitempty"`
}

// Job is a translation of one file, at any step.
type Job struct {
	Source   string `json:"source"`
	From     string `json:"from,omitempty"`
	Language string `json:"language"`
	// Status: preparing, ready, translating, done, failed.
	Status string `json:"status"`
	// Code says why it failed, or what it waits for.
	Code string `json:"code,omitempty"`
	// Lines found, and how many are dealt with: one the model said is none is.
	Lines    int `json:"lines"`
	Done     int `json:"done"`
	Unsolved int `json:"unsolved,omitempty"`
	// Estimate before, Used after.
	Estimate Usage `json:"estimate"`
	Used     Usage `json:"used"`
	// Dollars; absent when the model's price is not known here.
	EstimateUSD *float64 `json:"estimate_usd,omitempty"`
	UsedUSD     *float64 `json:"used_usd,omitempty"`
	UpdatedAt   string   `json:"updated_at"`
}

// Title is a film or an episode, with what can be translated in it.
type Title struct {
	ItemID  string   `json:"item_id"`
	Title   string   `json:"title"`
	Season  *int     `json:"season,omitempty"`
	Episode *int     `json:"episode,omitempty"`
	Sources []Source `json:"sources"`
	// Tracks already made, each removed as a saved one is.
	Tracks []Source `json:"tracks"`
	Job    *Job     `json:"job,omitempty"`
}

// View is the answer for a film, an episode, a season or a series.
type View struct {
	Setup Setup   `json:"setup"`
	Items []Title `json:"items"`
}

// View lists what an item holds.
func (s *Service) View(ctx context.Context, p identity.Principal, itemID id.ID) (View, error) {
	ts, err := s.targets(ctx, p, itemID)
	if err != nil {
		return View{}, err
	}
	return s.view(ctx, ts), nil
}

func (s *Service) targets(ctx context.Context, p identity.Principal, itemID id.ID) ([]catalog.SubtitleTarget, error) {
	if !p.IsAdmin() {
		return nil, errAdmin
	}
	return s.catalog.SubtitleTargets(ctx, p, itemID)
}

func (s *Service) view(ctx context.Context, ts []catalog.SubtitleTarget) View {
	c, _, _ := s.setup()
	out := View{Setup: s.Setup(), Items: []Title{}}
	for _, t := range ts {
		row := Title{ItemID: id.Encode(id.Item, t.Playable.ItemID), Title: t.Title, Season: t.Season, Episode: t.Episode, Sources: []Source{}, Tracks: []Source{}}
		for _, src := range sourcesOf(t) {
			row.Sources = append(row.Sources, src.Source)
		}
		for _, sc := range t.Playable.Sidecars {
			if sc.Translated {
				row.Tracks = append(row.Tracks, Source{Kind: SourceText, TrackID: catalog.TrackID(sc.Stream), Language: sc.Stream.Language,
					Label: sc.Stream.Title, Forced: sc.Stream.Forced})
			}
		}
		s.files.Lock()
		st, err := s.load(t.VersionFileID)
		s.files.Unlock()
		if err == nil && st.isOf(t) {
			j := st.view(c)
			if st.active() && !s.o.Queue.Live(ctx, st.Job) {
				j.Status, j.Code = statusFailed, "ai_stopped" // cancelled among the server's jobs
			}
			row.Job = &j
		}
		out.Items = append(out.Items, row)
	}
	return out
}

// isOf says the file is still the one the lines were found in.
func (st *state) isOf(t catalog.SubtitleTarget) bool {
	return st.Size == t.Playable.Size && st.MTime == t.Playable.MTime
}

func (st *state) view(c config) Job {
	j := Job{Source: st.Source, From: st.From, Language: st.To, Status: st.Status, Code: st.Code, Lines: st.Lines, Done: st.Done,
		Unsolved: st.Unsolved, Estimate: st.Estimate, Used: st.Used, UpdatedAt: st.Updated.UTC().Format(time.RFC3339)}
	if st.Status != statusDone && st.Lines > 0 {
		if usd, ok := c.cost(st.Estimate); ok {
			j.EstimateUSD = &usd
		}
	}
	if st.Used != (Usage{}) && st.Priced {
		usd := st.USD
		j.UsedUSD = &usd
	}
	return j
}

/* ---------- Asking ---------- */

// found is a source with where it is.
type found struct {
	Source
	root, rel string
	stream    int
}

// sourcesOf lists what can be translated in a file: the picture first, then its
// tracks, but not what a model already made.
func sourcesOf(t catalog.SubtitleTarget) []found {
	var out []found
	pl := t.Playable
	if pl.Arrival != nil {
		return nil // half a film: later
	}
	for _, st := range pl.Streams {
		if st.Kind == ma.Video {
			out = append(out, found{Source: Source{Kind: SourceBurned}, root: pl.SourceRoot, rel: pl.RelPath, stream: st.Index})
			break
		}
	}
	add := func(st ma.Stream, root, rel string, stream int) {
		kind := SourceText
		if st.SubtitleFormat == "bitmap" {
			kind = SourcePicture
		}
		out = append(out, found{Source: Source{Kind: kind, TrackID: catalog.TrackID(st), Language: st.Language, Label: st.Title, Forced: st.Forced},
			root: root, rel: rel, stream: stream})
	}
	for _, st := range pl.Streams {
		if st.Kind == ma.Subtitle {
			add(st, pl.SourceRoot, pl.RelPath, st.Index)
		}
	}
	for _, sc := range pl.Sidecars {
		if sc.Translated || sc.Stream.SubtitleFormat == "bitmap" {
			continue
		}
		root := sc.Root
		if root == "" {
			root = pl.SourceRoot
		}
		add(sc.Stream, root, sc.RelPath, 0)
	}
	return out
}

// Ask is a wish for a translation.
type Ask struct {
	Source   string `json:"source"` // burned, track
	TrackID  string `json:"track_id"`
	From     string `json:"from"` // a track in this language, in each episode
	Language string `json:"language"`
}

// pick finds the source an Ask means. By language, a whole track comes before
// one of forced lines, and text before pictures.
func (a Ask) pick(all []found) (found, bool) {
	best, rank := -1, 0
	for i, f := range all {
		r := 0
		switch {
		case a.Source == SourceBurned:
			if f.Kind == SourceBurned {
				r = 9
			}
		case f.Kind == SourceBurned:
		case a.TrackID != "":
			if f.TrackID == a.TrackID {
				r = 9
			}
		case f.Language == a.From:
			r = 1
			if f.Kind == SourceText {
				r += 2
			}
			if !f.Forced {
				r += 4
			}
		}
		if r > rank {
			best, rank = i, r
		}
	}
	if best < 0 {
		return found{}, false
	}
	return all[best], true
}

// Prepare looks for the lines of each title under an item, on this server: it
// sends nothing. What a title costs is known once it is over.
func (s *Service) Prepare(ctx context.Context, p identity.Principal, itemID id.ID, a Ask) (View, error) {
	ts, err := s.targets(ctx, p, itemID)
	if err != nil {
		return View{}, err
	}
	to := catalog.LanguageCode(a.Language)
	if _, ok := languageNames[to]; !ok {
		return View{}, errLanguage
	}
	if a.From != "" {
		if a.From = catalog.LanguageCode(a.From); a.From == "" {
			return View{}, errLanguage
		}
	}
	if a.Source != SourceBurned && (a.Source != "track" || (a.TrackID == "") == (a.From == "")) {
		return View{}, errSource
	}
	if s.o.Engine == nil {
		return View{}, errEngine
	}
	if _, _, err := s.ready(); err != nil {
		return View{}, err
	}
	asked, running := 0, 0
	for _, t := range ts {
		f, ok := a.pick(sourcesOf(t))
		if !ok {
			continue
		}
		did, err := s.prepare(ctx, t, f, to)
		if err != nil {
			return View{}, err
		}
		if did {
			asked++
		} else {
			running++
		}
	}
	switch {
	case asked == 0 && running > 0:
		return View{}, errRunning
	case asked == 0:
		return View{}, errNoSource
	}
	return s.view(ctx, ts), nil
}

// prepare queues the search in one file; false when it is already at work.
func (s *Service) prepare(ctx context.Context, t catalog.SubtitleTarget, f found, to string) (bool, error) {
	st := &state{Run: id.New().String(), Item: t.Playable.ItemID, File: t.VersionFileID, Library: t.LibraryID, Title: filmName(t), Label: labelOf(t),
		Root: f.root, RelPath: f.rel, Stream: f.stream, Size: t.Playable.Size, MTime: t.Playable.MTime, DurationMs: t.Playable.Duration.Milliseconds(),
		Source: f.Kind, From: f.Language, To: to, Forced: f.Kind == SourceBurned || f.Forced, Status: statusPreparing}
	for _, v := range t.Playable.Streams {
		if v.Kind == ma.Video {
			st.Wide, st.High = v.Width, v.Height
			break
		}
	}
	s.files.Lock()
	defer s.files.Unlock()
	if old, err := s.load(st.File); err == nil && old.active() && s.o.Queue.Live(ctx, old.Job) {
		return false, nil
	}
	if err := s.clear(st.File); err != nil {
		return false, err
	}
	return true, s.enqueue(ctx, st, Prepare)
}

// enqueue queues a step and writes the state, under the files' lock.
func (s *Service) enqueue(ctx context.Context, st *state, step Step) error {
	job, err := s.o.Queue.Enqueue(ctx, step, Work{FileID: st.File, Run: st.Run, Title: st.Label, LibraryID: st.Library, ItemID: st.Item})
	if err != nil {
		return err
	}
	st.Job = job
	return s.save(st)
}

// Start sends what was prepared under an item to the model. destination is the
// one shown with the estimate: the agreement is for it.
func (s *Service) Start(ctx context.Context, p identity.Principal, itemID id.ID, destination string) (View, error) {
	ts, err := s.targets(ctx, p, itemID)
	if err != nil {
		return View{}, err
	}
	c, _, err := s.ready()
	if err != nil {
		return View{}, err
	}
	if destination != c.destination() {
		return View{}, errChanged
	}
	n := 0
	for _, t := range ts {
		ok, err := s.start(ctx, t, c)
		if err != nil {
			return View{}, err
		}
		if ok {
			n++
		}
	}
	if n == 0 {
		return View{}, errNothing
	}
	return s.view(ctx, ts), nil
}

// start queues the translation of one file; false when it is not ready for it.
// One that failed or was stopped goes on from where it was.
func (s *Service) start(ctx context.Context, t catalog.SubtitleTarget, c config) (bool, error) {
	s.files.Lock()
	defer s.files.Unlock()
	st, err := s.load(t.VersionFileID)
	if err != nil || len(st.Entries) == 0 || !st.isOf(t) || st.Status == statusDone || st.Status == statusPreparing {
		return false, nil
	}
	if st.Status == statusTranslating && s.o.Queue.Live(ctx, st.Job) {
		return false, nil
	}
	st.Status, st.Code, st.Destination = statusTranslating, "", c.destination()
	return true, s.enqueue(ctx, st, Translate)
}

// Forget drops what was prepared or is under way under an item. A track already
// made stays: it is removed as the others are.
func (s *Service) Forget(ctx context.Context, p identity.Principal, itemID id.ID) error {
	ts, err := s.targets(ctx, p, itemID)
	if err != nil {
		return err
	}
	s.files.Lock()
	defer s.files.Unlock()
	for _, t := range ts {
		if err := s.clear(t.VersionFileID); err != nil {
			return err
		}
	}
	return nil
}

// filmName says what is translated, to the model.
func filmName(t catalog.SubtitleTarget) string {
	name := t.Title
	if t.SeriesTitle != "" {
		name = t.SeriesTitle + " " + code(t) + " " + t.Title
	}
	if t.Year != nil {
		name += " (" + strconv.Itoa(*t.Year) + ")"
	}
	return name
}

func labelOf(t catalog.SubtitleTarget) string {
	if t.SeriesTitle == "" {
		return t.Title
	}
	return t.SeriesTitle + " " + code(t)
}

// code is "S03E02".
func code(t catalog.SubtitleTarget) string {
	var b strings.Builder
	for _, x := range []struct {
		letter string
		n      *int
	}{{"S", t.Season}, {"E", t.Episode}} {
		if x.n != nil {
			b.WriteString(x.letter)
			if *x.n < 10 {
				b.WriteByte('0')
			}
			b.WriteString(strconv.Itoa(*x.n))
		}
	}
	return b.String()
}

// languageNames are the languages translated to, as the model is told of them.
var languageNames = map[string]string{
	"fre": "French", "eng": "English", "spa": "Spanish", "ger": "German", "ita": "Italian", "por": "Portuguese", "dut": "Dutch",
	"rus": "Russian", "jpn": "Japanese", "chi": "Chinese", "kor": "Korean", "ara": "Arabic", "pol": "Polish", "swe": "Swedish",
	"dan": "Danish", "nor": "Norwegian", "fin": "Finnish", "tur": "Turkish", "gre": "Greek", "heb": "Hebrew", "cze": "Czech",
	"hun": "Hungarian", "rum": "Romanian",
}
