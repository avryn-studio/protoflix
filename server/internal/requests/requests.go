// Package requests is the « Demandes » module (ADR 0071): an account asks for a
// film or a series the server does not have, an administrator accepts or
// refuses, and whoever asked hears of the answer and of the arrival.
//
// What holds everywhere here:
//   - several accounts asking for the same title share one request, and none
//     learns of the others: an account is given the id of its own part (ask),
//     never the request's, whose time would tell of an earlier one;
//   - a title above an account's age limit, or whose age is unknown to a
//     limited account, does not exist for it;
//   - a title has arrived for an account when that account can open it. Private
//     spaces never count (catalog.Service.Held);
//   - nothing downloads by itself: accepting is a word, not an action.
package requests

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/metadata"
	"protoflix/server/internal/platform/id"
)

const (
	// NoteMax bounds the asker's note and the administrator's word, in characters.
	NoteMax = 280
	// AsksPerDay bounds what one account asks in 24 hours, withdrawn included.
	AsksPerDay = 30
	// WaitingDefault is how many requests of one account may wait for an answer, unless set otherwise.
	WaitingDefault = 10
	// AgainAfter is how long an account waits before asking again for a title it was refused.
	AgainAfter = 30 * 24 * time.Hour
	// Keep is how long a closed request stays in the lists.
	Keep = 180 * 24 * time.Hour
	// ListMax bounds a list.
	ListMax = 500
)

// State of a request.
type State string

// States. Arrived is how the API shows a request, or one account's part in it, once the title is there.
const (
	Pending  State = "pending"
	Accepted State = "accepted"
	Refused  State = "refused"
	Arrived  State = "arrived"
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
	ErrOff         = &Error{"module_disabled", http.StatusForbidden, "Requests are off: an administrator turns them on under Modules"}
	ErrForbidden   = &Error{"forbidden", http.StatusForbidden, "Not allowed"}
	ErrNotFound    = &Error{"not_found", http.StatusNotFound, "No such title or request"}
	ErrNote        = &Error{"validation_failed", http.StatusUnprocessableEntity, "280 characters at most"}
	ErrQuery       = &Error{"validation_failed", http.StatusUnprocessableEntity, "q: 1 to 200 characters"}
	ErrSeason      = &Error{"validation_failed", http.StatusUnprocessableEntity, "season: a season of this series expected"}
	ErrState       = &Error{"validation_failed", http.StatusUnprocessableEntity, "state: accepted or refused, a reason only with a refusal"}
	ErrHere        = &Error{"request_already_here", http.StatusConflict, "This title is already on the server"}
	ErrLimit       = &Error{"request_limit_reached", http.StatusConflict, "Too many of your requests are waiting for an answer"}
	ErrRefused     = &Error{"request_refused", http.StatusConflict, "This title was refused to you less than 30 days ago"}
	ErrClosed      = &Error{"request_closed", http.StatusConflict, "This title has arrived: the request is closed"}
	ErrOpenAgain   = &Error{"request_open_elsewhere", http.StatusConflict, "Another request is open for this title"}
	ErrTooMany     = &Error{"rate_limited", http.StatusTooManyRequests, "30 requests a day at most"}
	ErrTooFast     = &Error{"rate_limited", http.StatusTooManyRequests, "Too many searches, try again in a minute"}
	ErrNoSource    = &Error{"metadata_source_off", http.StatusConflict, "No source of films and series is set up on this server"}
	ErrSourceFails = &Error{"provider_unavailable", http.StatusBadGateway, "The source of films and series does not answer"}
)

// Request is a title asked for.
type Request struct {
	ID         id.ID
	Ref        catalog.WorkRef
	Title      string
	Year       int // 0: unknown
	PosterPath string
	AgeMin     *int
	State      State // Pending, Accepted or Refused
	Reason     string
	CreatedAt  time.Time
	DecidedAt  *time.Time
	ArrivedAt  *time.Time
}

// Ask is one account's part in a request.
type Ask struct {
	ID        id.ID
	Account   id.ID
	Note      string
	AskedAt   time.Time
	ArrivedAt *time.Time
	// Name and Color of the account, in the administrators' list.
	Name, Color string
}

// Mine is a request with the part of the account that reads it.
type Mine struct {
	Request
	Ask Ask
}

// Asked is a request with everyone who asks for it.
type Asked struct {
	Request
	Askers []Ask
}

// Limits of what an account asks; 0: none.
type Limits struct{ Waiting, PerDay int }

// Outcome says what became of an ask: the request joined or opened, and whether the administrators are to
// hear of it (nobody was asking for this title).
type Outcome struct {
	Mine
	News bool
	// Told: others who asked, for whom an administrator's own ask was an answer.
	Told []Ask
}

// Store keeps the requests.
type Store interface {
	// Ask joins the open request of a.Request.Ref, or opens it. accept: the asker is an administrator.
	// Asked already, it changes nothing. ErrLimit, ErrTooMany, ErrRefused.
	Ask(ctx context.Context, r Request, a Ask, accept bool, l Limits) (Outcome, error)
	// Withdraw takes an account out of a request, or a request out of its list; false when it has none with this id.
	Withdraw(ctx context.Context, account, ask id.ID, at time.Time) (bool, error)
	// Of lists an account's, the latest first.
	Of(ctx context.Context, account id.ID, limit int) ([]Mine, error)
	// All lists those someone still asks for, the latest first.
	All(ctx context.Context, limit int) ([]Asked, error)
	// Decide answers a request; changed is false when it already had this answer. ErrNotFound, ErrClosed, ErrOpenAgain.
	Decide(ctx context.Context, request id.ID, s State, reason string, at time.Time) (r Asked, changed bool, err error)
	// Waiting lists the open requests with those who wait for the title.
	Waiting(ctx context.Context) ([]Asked, error)
	// Arrived notes that an asker can open the title.
	Arrived(ctx context.Context, ask id.ID, at time.Time) error
	// Close closes the requests whose askers all have their title, and forgets those closed before a moment.
	Close(ctx context.Context, at, forget time.Time) (int, error)
	// Poster is the image of a requested work, "" when none is kept.
	Poster(ctx context.Context, ref catalog.WorkRef) (string, error)
	Purge(ctx context.Context) error
}

// Accounts reads the accounts of this server.
type Accounts interface {
	// Principal gives an account's rights now; false when it is gone or disabled.
	Principal(ctx context.Context, account id.ID) (identity.Principal, bool, error)
}

// Titles is the catalogue under an account's rights.
type Titles interface {
	Held(ctx context.Context, p identity.Principal, refs []catalog.WorkRef) (map[catalog.WorkRef]id.ID, error)
}

// News is what someone should hear of.
type News struct {
	Kind    NewsKind
	Account id.ID // not for NewRequest: every administrator
	Request Request
	From    string // NewRequest: who asks
	Item    id.ID  // TitleArrived
	Key     string
}

// NewsKind is a kind of News.
type NewsKind int

// Kinds of news.
const (
	NewRequest NewsKind = iota
	Answered
	TitleArrived
)

// Options wire the service.
type Options struct {
	Store    Store
	Accounts Accounts
	Titles   Titles
	// Source is where titles are looked for, nil while none is set up.
	Source func() metadata.Provider
	Bus    *events.Bus
	// Tell keeps a notification (ADR 0034); nil: nothing told.
	Tell func(ctx context.Context, n News) error
	// Look asks for the arrivals to be looked at soon; nil: nothing.
	Look   func()
	Logger *slog.Logger
	Now    func() time.Time
}

// Service is the module's.
type Service struct {
	mu sync.RWMutex // o, completed after the modules started
	o  Options

	on      atomic.Bool
	waiting atomic.Int64
	titles  titleCache
	rates   rates
}

// New returns a service, off until the module is turned on. Complete gives it the rest.
func New(o Options) *Service {
	s := &Service{}
	s.waiting.Store(WaitingDefault)
	s.Complete(o)
	return s
}

// Complete replaces what the service works with: the catalogue is built after the modules.
func (s *Service) Complete(o Options) {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	s.mu.Lock()
	s.o = o
	s.mu.Unlock()
}

func (s *Service) opts() Options {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.o
}

// check says whether p may use the module now.
func (s *Service) check(p identity.Principal) (Options, error) {
	o := s.opts()
	if !s.on.Load() || o.Store == nil || o.Titles == nil || o.Accounts == nil {
		return o, ErrOff
	}
	if p.Peer != "" {
		return o, ErrForbidden
	}
	return o, nil
}

func (s *Service) admin(p identity.Principal) (Options, error) {
	if !p.IsAdmin() {
		return Options{}, ErrForbidden
	}
	return s.check(p)
}

// allowed says whether an account's age limit lets a title through; unknown, it does not for a limited one.
func allowed(p identity.Principal, age *int) bool {
	limit := catalog.AgeLimitValue(string(p.Policy.AgeLimit))
	return limit >= 99 || (age != nil && int64(*age) <= limit)
}

// Input is what an account sends to ask for a title.
type Input struct {
	TitleID string `json:"title_id"`
	Season  *int   `json:"season"`
	Note    string `json:"note"`
}

// Ask asks for a title for p, or joins those who do.
func (s *Service) Ask(ctx context.Context, p identity.Principal, in Input) (View, error) {
	o, err := s.check(p)
	if err != nil {
		return View{}, err
	}
	note, err := cleanNote(in.Note)
	if err != nil {
		return View{}, err
	}
	t, err := s.title(ctx, o, p, in.TitleID)
	if err != nil {
		return View{}, err
	}
	ref := t.Ref
	if in.Season != nil {
		if ref.Season = *in.Season; !t.hasSeason(ref.Season) {
			return View{}, ErrSeason
		}
	}
	held, err := o.Titles.Held(ctx, p, []catalog.WorkRef{ref})
	if err != nil {
		return View{}, err
	}
	if _, ok := held[ref]; ok {
		return View{}, ErrHere
	}
	now := o.Now().UTC()
	limits := Limits{Waiting: int(s.waiting.Load()), PerDay: AsksPerDay}
	if p.Role == identity.RoleAdmin {
		limits = Limits{}
	}
	out, err := o.Store.Ask(ctx, Request{ID: id.NewAt(now), Ref: ref, Title: t.Title, Year: t.Year, PosterPath: t.PosterPath, AgeMin: t.AgeMin, State: Pending, CreatedAt: now},
		Ask{ID: id.NewAt(now), Account: p.AccountID, Note: note, AskedAt: now}, p.IsAdmin(), limits)
	if err != nil {
		return View{}, err
	}
	if out.News {
		s.tell(ctx, o, News{Kind: NewRequest, Request: out.Request, From: p.DisplayName, Key: "request:" + id.Encode(id.Ask, out.Ask.ID)})
	}
	s.answered(ctx, o, out.Request, out.Told, p.AccountID)
	s.changed(o, p.AccountID)
	return s.view(p, out.Mine, nil), nil
}

// Withdraw takes p's part out of a request; answered or arrived, it leaves p's list.
func (s *Service) Withdraw(ctx context.Context, p identity.Principal, ask id.ID) error {
	o, err := s.check(p)
	if err != nil {
		return err
	}
	ok, err := o.Store.Withdraw(ctx, p.AccountID, ask, o.Now().UTC())
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	s.changed(o, p.AccountID)
	s.look(o) // the others may all have their title
	return nil
}

// List is what p asked for, with how much more it may ask.
type List struct {
	Items []View `json:"items"`
	// Waiting for an answer, of at most WaitingMax; null: no limit.
	Waiting    int  `json:"waiting"`
	WaitingMax *int `json:"waiting_max"`
}

// Mine lists what p asked for, the latest first.
func (s *Service) Mine(ctx context.Context, p identity.Principal) (List, error) {
	o, err := s.check(p)
	if err != nil {
		return List{}, err
	}
	all, err := o.Store.Of(ctx, p.AccountID, ListMax)
	if err != nil {
		return List{}, err
	}
	out := List{Items: []View{}}
	if p.Role != identity.RoleAdmin {
		n := int(s.waiting.Load())
		out.WaitingMax = &n
	}
	var refs []catalog.WorkRef
	for _, m := range all {
		if m.State == Pending && m.Ask.ArrivedAt == nil {
			out.Waiting++ // those a lowered age limit hides still count: they do take a place
		}
		refs = append(refs, m.Ref)
	}
	held, err := o.Titles.Held(ctx, p, refs)
	if err != nil {
		return List{}, err
	}
	for _, m := range all {
		if allowed(p, m.AgeMin) {
			out.Items = append(out.Items, s.view(p, m, held))
		}
	}
	return out, nil
}

// All lists, for an administrator, what is asked for and by whom.
func (s *Service) All(ctx context.Context, p identity.Principal) ([]AdminView, error) {
	o, err := s.admin(p)
	if err != nil {
		return nil, err
	}
	all, err := o.Store.All(ctx, ListMax)
	if err != nil {
		return nil, err
	}
	return s.adminViews(ctx, o, p, all)
}

// Decide accepts or refuses a request, and tells those who asked.
func (s *Service) Decide(ctx context.Context, p identity.Principal, request id.ID, state State, reason string) (AdminView, error) {
	o, err := s.admin(p)
	if err != nil {
		return AdminView{}, err
	}
	if reason, err = cleanNote(reason); err != nil {
		return AdminView{}, err
	}
	if (state != Accepted && state != Refused) || (state == Accepted && reason != "") {
		return AdminView{}, ErrState
	}
	r, changed, err := o.Store.Decide(ctx, request, state, reason, o.Now().UTC())
	if err != nil {
		return AdminView{}, err
	}
	if changed {
		s.answered(ctx, o, r.Request, r.Askers, p.AccountID)
		s.look(o) // accepted, it may be there already
	}
	accounts := make([]id.ID, len(r.Askers))
	for i, a := range r.Askers {
		accounts[i] = a.Account
	}
	s.changed(o, accounts...)
	views, err := s.adminViews(ctx, o, p, []Asked{r})
	if err != nil {
		return AdminView{}, err
	}
	return views[0], nil
}

// answered tells the askers of an answer, but not the one who gave it.
func (s *Service) answered(ctx context.Context, o Options, r Request, askers []Ask, by id.ID) {
	if r.DecidedAt == nil {
		return
	}
	for _, a := range askers {
		if a.Account != by && a.ArrivedAt == nil {
			s.tell(ctx, o, News{Kind: Answered, Account: a.Account, Request: r,
				Key: "answer:" + id.Encode(id.Ask, a.ID) + ":" + strconv.FormatInt(r.DecidedAt.UnixMilli(), 10)})
		}
	}
	if len(askers) > 0 {
		var accounts []id.ID
		for _, a := range askers {
			accounts = append(accounts, a.Account)
		}
		s.changed(o, accounts...)
	}
}

// LookForArrivals notes which awaited titles their askers can open now, and
// tells them. The arrival watcher calls it.
func (s *Service) LookForArrivals(ctx context.Context) {
	o := s.opts()
	if !s.on.Load() || o.Store == nil || o.Titles == nil || o.Accounts == nil {
		return
	}
	if err := s.arrivals(ctx, o); err != nil && ctx.Err() == nil {
		o.Logger.WarnContext(ctx, "requests: arrivals not looked at", slog.Any("error", err))
	}
}

func (s *Service) arrivals(ctx context.Context, o Options) error {
	open, err := o.Store.Waiting(ctx)
	if err != nil {
		return err
	}
	type wait struct {
		r Request
		a Ask
	}
	by := map[id.ID][]wait{}
	for _, r := range open {
		for _, a := range r.Askers {
			if a.ArrivedAt == nil {
				by[a.Account] = append(by[a.Account], wait{r.Request, a})
			}
		}
	}
	now := o.Now().UTC()
	for account, list := range by {
		p, ok, err := o.Accounts.Principal(ctx, account)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		refs := make([]catalog.WorkRef, len(list))
		for i, w := range list {
			refs[i] = w.r.Ref
		}
		held, err := o.Titles.Held(ctx, p, refs)
		if err != nil {
			return err
		}
		told := false
		for _, w := range list {
			item, ok := held[w.r.Ref]
			if !ok {
				continue
			}
			// Told first, once a day at most by its key: stopped in between, it is told rather than lost.
			if !s.tell(ctx, o, News{Kind: TitleArrived, Account: account, Request: w.r, Item: item, Key: ArrivedKey(account, w.r.Ref, now)}) {
				continue // at the next look
			}
			if err := o.Store.Arrived(ctx, w.a.ID, now); err != nil {
				return err
			}
			told = true
		}
		if told {
			s.changed(o, account)
		}
	}
	closed, err := o.Store.Close(ctx, now, now.Add(-Keep))
	if err == nil && closed > 0 {
		s.changed(o)
	}
	return err
}

// ArrivedKey is the key of the notification of a title's arrival: the same for
// all that waits for one, so that an account hears of it once.
func ArrivedKey(account id.ID, ref catalog.WorkRef, at time.Time) string {
	k := "arrived:" + id.Encode(id.Account, account) + ":" + TitleID(ref)
	if ref.Season >= 0 {
		k += "-s" + strconv.Itoa(ref.Season)
	}
	return k + ":" + at.UTC().Format(time.DateOnly)
}

func (s *Service) tell(ctx context.Context, o Options, n News) bool {
	if o.Tell == nil {
		return true
	}
	if err := o.Tell(context.WithoutCancel(ctx), n); err != nil {
		o.Logger.WarnContext(ctx, "requests: someone was not told", slog.Any("error", err))
		return false
	}
	return true
}

func (s *Service) look(o Options) {
	if o.Look != nil {
		o.Look()
	}
}

// changed has the open pages of these accounts, and the administrators', read again. It says nothing itself.
func (s *Service) changed(o Options, accounts ...id.ID) {
	if o.Bus == nil {
		return
	}
	o.Bus.Publish("requests", "changed", struct{}{}, events.Audience{Admins: true})
	for _, a := range accounts {
		o.Bus.Publish("requests", "changed", struct{}{}, events.Audience{Account: &a})
	}
}

// cleanNote keeps a note on one paragraph: control and direction characters out, spaces folded.
func cleanNote(s string) (string, error) {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Bidi_Control, r), r == utf8.RuneError:
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) > NoteMax {
		return "", ErrNote
	}
	return s, nil
}

// ---------- what the API shows ----------

// View is a request as the account that made it sees it (TitleRequest in the contract).
type View struct {
	ID        string     `json:"id"`
	TitleID   string     `json:"title_id"`
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	Year      *int       `json:"year"`
	Season    *int       `json:"season"`
	PosterURL *string    `json:"poster_url"`
	State     State      `json:"state"`
	Reason    string     `json:"reason"`
	Note      string     `json:"note"`
	AskedAt   time.Time  `json:"asked_at"`
	DecidedAt *time.Time `json:"decided_at"`
	ArrivedAt *time.Time `json:"arrived_at"`
	ItemID    *string    `json:"item_id"`
}

func (s *Service) view(_ identity.Principal, m Mine, held map[catalog.WorkRef]id.ID) View {
	v := View{ID: id.Encode(id.Ask, m.Ask.ID), TitleID: TitleID(m.Ref), Kind: string(m.Ref.Kind), Title: m.Title, Year: ptrIf(m.Year), Season: seasonOf(m.Ref),
		PosterURL: posterURL(m.Ref, m.PosterPath), State: m.State, Reason: m.Reason, Note: m.Ask.Note, AskedAt: m.Ask.AskedAt, ArrivedAt: m.Ask.ArrivedAt}
	// Answered before this account joined: shown as answered from the start, not as an earlier date.
	if at := m.DecidedAt; at != nil {
		if at.Before(m.Ask.AskedAt) {
			at = &m.Ask.AskedAt
		}
		v.DecidedAt = at
	}
	if v.ArrivedAt != nil {
		v.State = Arrived
	}
	if item, ok := held[m.Ref]; ok {
		i := id.Encode(id.Item, item)
		v.ItemID = &i
	}
	return v
}

// AskerView is someone who asks, for the administrators (TitleRequestAsker in the contract).
type AskerView struct {
	AccountID string     `json:"account_id"`
	Name      string     `json:"display_name"`
	Color     string     `json:"color"`
	Note      string     `json:"note"`
	AskedAt   time.Time  `json:"asked_at"`
	ArrivedAt *time.Time `json:"arrived_at"`
	// CanOpen: this account can open the title now.
	CanOpen bool `json:"can_open"`
}

// AdminView is a request as the administrators see it (AdminTitleRequest in the contract).
type AdminView struct {
	ID        string     `json:"id"`
	TitleID   string     `json:"title_id"`
	Kind      string     `json:"kind"`
	Title     string     `json:"title"`
	Year      *int       `json:"year"`
	Season    *int       `json:"season"`
	PosterURL *string    `json:"poster_url"`
	State     State      `json:"state"`
	Reason    string     `json:"reason"`
	CreatedAt time.Time  `json:"created_at"`
	DecidedAt *time.Time `json:"decided_at"`
	ArrivedAt *time.Time `json:"arrived_at"`
	// ItemID: the title is on the server, where this administrator can open it.
	ItemID *string     `json:"item_id"`
	Askers []AskerView `json:"askers"`
}

func (s *Service) adminViews(ctx context.Context, o Options, p identity.Principal, all []Asked) ([]AdminView, error) {
	var refs []catalog.WorkRef
	by := map[id.ID][]catalog.WorkRef{}
	for _, r := range all {
		refs = append(refs, r.Ref)
		for _, a := range r.Askers {
			by[a.Account] = append(by[a.Account], r.Ref)
		}
	}
	mine, err := o.Titles.Held(ctx, p, refs)
	if err != nil {
		return nil, err
	}
	theirs := map[id.ID]map[catalog.WorkRef]id.ID{}
	for account, refs := range by {
		who, ok, err := o.Accounts.Principal(ctx, account)
		if err != nil {
			return nil, err
		}
		if !ok {
			continue
		}
		if theirs[account], err = o.Titles.Held(ctx, who, refs); err != nil {
			return nil, err
		}
	}
	out := make([]AdminView, 0, len(all))
	for _, r := range all {
		v := AdminView{ID: id.Encode(id.Request, r.ID), TitleID: TitleID(r.Ref), Kind: string(r.Ref.Kind), Title: r.Title, Year: ptrIf(r.Year), Season: seasonOf(r.Ref),
			PosterURL: posterURL(r.Ref, r.PosterPath), State: r.State, Reason: r.Reason, CreatedAt: r.CreatedAt, DecidedAt: r.DecidedAt, ArrivedAt: r.ArrivedAt, Askers: []AskerView{}}
		if r.ArrivedAt != nil {
			v.State = Arrived
		}
		if item, ok := mine[r.Ref]; ok {
			i := id.Encode(id.Item, item)
			v.ItemID = &i
		}
		for _, a := range r.Askers {
			_, can := theirs[a.Account][r.Ref]
			v.Askers = append(v.Askers, AskerView{AccountID: id.Encode(id.Account, a.Account), Name: a.Name, Color: a.Color, Note: a.Note,
				AskedAt: a.AskedAt, ArrivedAt: a.ArrivedAt, CanOpen: can})
		}
		slices.SortStableFunc(v.Askers, func(a, b AskerView) int { return a.AskedAt.Compare(b.AskedAt) })
		out = append(out, v)
	}
	return out, nil
}

func ptrIf(n int) *int {
	if n == 0 {
		return nil
	}
	return &n
}

func seasonOf(ref catalog.WorkRef) *int {
	if ref.Season < 0 {
		return nil
	}
	return &ref.Season
}
