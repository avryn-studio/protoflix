// Package advice carries « Conseillé par un proche »: an account advises a film
// or a series to another account of the same server, with an optional note.
// The receiver sees it at the top of its home, and can set it aside.
//
// Two things hold everywhere here:
//   - the receiver never gets a title its rights or its age limit hide. They
//     are looked at each time it reads, so that new rights count at once;
//   - the sender never learns those rights, nor that its advice was set aside:
//     sending answers the same, and as fast, whatever becomes of it.
package advice

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/events"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

const (
	// NoteMax bounds the note, in characters.
	NoteMax = 280
	// SendsPerDay bounds what one account sends in 24 hours, repeats included.
	SendsPerDay = 30
	// OpenPerPair bounds the advice of one account waiting on another's home: past it, the oldest goes.
	OpenPerPair = 50
	// Keep is how long advice lasts after it was last sent.
	Keep = 180 * 24 * time.Hour
	// Shown bounds what the home gets.
	Shown = 20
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
	ErrNotFound  = &Error{"not_found", http.StatusNotFound, "No such advice"}
	ErrNoAccount = &Error{"not_found", http.StatusNotFound, "No such account to advise"}
	ErrNote      = &Error{"validation_failed", http.StatusUnprocessableEntity, "note: 280 characters at most"}
	ErrTooMany   = &Error{"rate_limited", http.StatusTooManyRequests, "30 titles advised a day at most"}
)

// Person is an account as the others see it: a name and a colour, nothing else.
type Person struct {
	ID    id.ID
	Name  string
	Color string
}

// Advice is one title advised, as kept.
type Advice struct {
	ID, From, To, Item id.ID
	Note               string
	SentAt             time.Time
}

// Received is advice waiting for its receiver, with who sent it.
type Received struct {
	Advice
	Sender Person
}

// Store keeps the advice.
type Store interface {
	// Send keeps a, or refreshes the one of the same sender, receiver and title. It returns the
	// advice's id, and fresh when there was none. ErrTooMany past SendsPerDay.
	Send(ctx context.Context, a Advice) (kept id.ID, fresh bool, err error)
	// Waiting lists what an account was sent since a moment and has not set aside, the latest first.
	Waiting(ctx context.Context, account id.ID, since time.Time) ([]Received, error)
	// Dismiss sets aside an account's advice; false when it has none with this id.
	Dismiss(ctx context.Context, account, advice id.ID, at time.Time) (bool, error)
}

// Accounts reads the accounts of this server.
type Accounts interface {
	// People lists the active accounts.
	People(ctx context.Context) ([]Person, error)
	// Principal gives an account's rights now; false when it is gone or disabled.
	Principal(ctx context.Context, account id.ID) (identity.Principal, bool, error)
}

// Titles is the catalogue under an account's rights.
type Titles interface {
	// Advisable refuses a title p does not see, or that is not to be advised.
	Advisable(ctx context.Context, p identity.Principal, item id.ID) error
	// Seen gives, among items, those p sees, by their id.
	Seen(ctx context.Context, p identity.Principal, items []id.ID) (map[id.ID]catalog.Summary, error)
}

// Options wire the service.
type Options struct {
	Store    Store
	Accounts Accounts
	Titles   Titles
	Bus      *events.Bus // nil: nothing pushed
	// Notify tells the receiver of new advice it can see (ADR 0034); nil: nothing told.
	Notify func(ctx context.Context, to, advice id.ID, from string) error
	Logger *slog.Logger
	Now    func() time.Time
}

// Service sends, lists and sets aside advice.
type Service struct {
	o       Options
	telling sync.WaitGroup
}

// New returns a service.
func New(o Options) *Service {
	if o.Logger == nil {
		o.Logger = slog.New(slog.DiscardHandler)
	}
	if o.Now == nil {
		o.Now = time.Now
	}
	return &Service{o: o}
}

// Wait returns once the receivers of the advice already sent were told.
func (s *Service) Wait() { s.telling.Wait() }

// PersonView is a person in the API (AdvicePerson in the contract).
type PersonView struct {
	ID    string `json:"id"`
	Name  string `json:"display_name"`
	Color string `json:"color"`
}

func (p Person) view() PersonView {
	return PersonView{ID: id.Encode(id.Account, p.ID), Name: p.Name, Color: p.Color}
}

// View is advice received, in the API (Advice in the contract).
type View struct {
	ID     string          `json:"id"`
	Item   catalog.Summary `json:"item"`
	From   PersonView      `json:"from"`
	Note   string          `json:"note"`
	SentAt time.Time       `json:"sent_at"`
}

// People lists whom p can advise: the other active accounts. It says nothing of what they may see.
// With an item, nobody when p cannot advise that one: its page then offers nothing.
func (s *Service) People(ctx context.Context, p identity.Principal, item *id.ID) ([]PersonView, error) {
	if item != nil {
		var refused *catalog.Error
		if err := s.o.Titles.Advisable(ctx, p, *item); errors.As(err, &refused) {
			return []PersonView{}, nil
		} else if err != nil {
			return nil, err
		}
	}
	list, err := s.o.Accounts.People(ctx)
	if err != nil {
		return nil, err
	}
	out := []PersonView{}
	for _, a := range list {
		if a.ID != p.AccountID {
			out = append(out, a.view())
		}
	}
	return out, nil
}

// Send advises a title p sees to another account. The answer never depends on what that account may see.
func (s *Service) Send(ctx context.Context, p identity.Principal, to, item id.ID, note string) error {
	note = cleanNote(note)
	if utf8.RuneCountInString(note) > NoteMax {
		return ErrNote
	}
	if to == p.AccountID {
		return ErrNoAccount
	}
	if err := s.o.Titles.Advisable(ctx, p, item); err != nil {
		return err
	}
	if _, ok, err := s.o.Accounts.Principal(ctx, to); err != nil {
		return err
	} else if !ok {
		return ErrNoAccount
	}
	now := s.o.Now().UTC()
	kept, fresh, err := s.o.Store.Send(ctx, Advice{ID: id.NewAt(now), From: p.AccountID, To: to, Item: item, Note: note, SentAt: now})
	if err != nil {
		return err
	}
	// Beside the request: how long it takes would tell the sender whether the title is seen there.
	s.telling.Go(func() {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		if err := s.tell(ctx, to, item, kept, fresh, p.DisplayName); err != nil {
			s.o.Logger.WarnContext(ctx, "advice: receiver not told", slog.Any("error", err))
		}
	})
	return nil
}

// tell lets the receiver know, only of a title it sees; notified once per advice, its open pages read again each time.
func (s *Service) tell(ctx context.Context, to, item, advice id.ID, fresh bool, from string) error {
	p, ok, err := s.o.Accounts.Principal(ctx, to)
	if err != nil || !ok {
		return err
	}
	seen, err := s.o.Titles.Seen(ctx, p, []id.ID{item})
	if err != nil {
		return err
	}
	if _, ok := seen[item]; !ok {
		return nil
	}
	s.changed(to)
	if !fresh || s.o.Notify == nil {
		return nil
	}
	return s.o.Notify(ctx, to, advice, from)
}

func (s *Service) changed(account id.ID) {
	if s.o.Bus != nil {
		s.o.Bus.Publish("advice", "changed", struct{}{}, events.Audience{Account: &account})
	}
}

// Received lists what p was advised and can see now, the latest first.
func (s *Service) Received(ctx context.Context, p identity.Principal) ([]View, error) {
	list, err := s.o.Store.Waiting(ctx, p.AccountID, s.o.Now().Add(-Keep))
	if err != nil {
		return nil, err
	}
	out := []View{}
	if len(list) == 0 {
		return out, nil
	}
	items := make([]id.ID, len(list))
	for i, r := range list {
		items[i] = r.Item
	}
	seen, err := s.o.Titles.Seen(ctx, p, items)
	if err != nil {
		return nil, err
	}
	for _, r := range list {
		sum, ok := seen[r.Item]
		if !ok {
			continue
		}
		out = append(out, View{ID: id.Encode(id.Advice, r.ID), Item: sum, From: r.Sender.view(), Note: r.Note, SentAt: r.SentAt})
		if len(out) == Shown {
			break
		}
	}
	return out, nil
}

// Dismiss sets aside advice p received; doing it again changes nothing.
func (s *Service) Dismiss(ctx context.Context, p identity.Principal, advice id.ID) error {
	ok, err := s.o.Store.Dismiss(ctx, p.AccountID, advice, s.o.Now().UTC())
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotFound
	}
	s.changed(p.AccountID) // its other screens
	return nil
}

// cleanNote keeps a note on one paragraph: control and direction characters out, spaces folded.
func cleanNote(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r):
			return ' '
		case unicode.IsControl(r), unicode.Is(unicode.Bidi_Control, r), r == utf8.RuneError:
			return -1
		}
		return r
	}, s)
	return strings.Join(strings.Fields(s), " ")
}
