package remote

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"time"

	"protoflix/server/internal/catalog"
	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// A pass lets a TV play one work as the person who sent it, without signing them in there: their
// resume point, history and preferences, while the TV stays on its own account (ADR 0044). The
// server signs it when that person sends the title, and gives it to the TV with the command:
//
//	base64url( TV (16) | the TV's account (16) | sender (16) | work (16) | expiry, Unix seconds (8) | HMAC-SHA-256 (16) )
//
// It opens the playback of that work (a film, or a series and its episodes) and nothing else, on
// that TV, while that TV's account is signed in on it and still accepts the sender.

// PassTTL: an evening of episodes; a title sent again gets a new one.
const PassTTL = 12 * time.Hour

const passBody = 4*16 + 8

var (
	// ErrPassOver: forged, expired, or given to another TV or account; the sender is no longer accepted.
	ErrPassOver = newErr(http.StatusForbidden, "pass_ended", "This title is no longer lent to this TV: send it again from the phone")
	// ErrNotForTV: above the age limit of the account signed in on the TV.
	ErrNotForTV = newErr(http.StatusForbidden, "not_for_this_tv", "The account signed in on this TV may not show this title")
)

// Accounts reads an account as it stands: its rights, and whether it is still active.
type Accounts interface {
	Principal(ctx context.Context, account id.ID) (identity.Principal, bool, error)
}

// Works finds the work an item belongs to; catalog.ErrNotFound when p does not see it.
type Works interface {
	WorkOf(ctx context.Context, p identity.Principal, item id.ID) (id.ID, error)
	// UpNext is the episode p goes on with in a series; nil when everything is seen.
	UpNext(ctx context.Context, p identity.Principal, series id.ID) (*id.ID, error)
}

type passes struct {
	key      []byte
	accounts Accounts
	works    Works
}

// LendTitles lets a person play on a TV with their own account. To be called before serving.
func (s *Service) LendTitles(secret []byte, accounts Accounts, works Works) {
	m := hmac.New(sha256.New, secret)
	m.Write([]byte("protoflix cast pass v1"))
	s.passes = &passes{key: m.Sum(nil), accounts: accounts, works: works}
}

func (ps *passes) mac(body []byte) []byte {
	m := hmac.New(sha256.New, ps.key)
	m.Write(body)
	return m.Sum(nil)[:16]
}

func (ps *passes) issue(tv, owner, sender, work id.ID, exp time.Time) string {
	b := make([]byte, 0, passBody+16)
	for _, v := range []id.ID{tv, owner, sender, work} {
		b = append(b, v.Bytes()...)
	}
	b = binary.BigEndian.AppendUint64(b, uint64(exp.Unix()))
	return base64.RawURLEncoding.EncodeToString(append(b, ps.mac(b)...))
}

// OnTV is sender as it may play on a TV signed in to owner: the sender's rights, under the age
// limit of the account the TV shows. What a child's TV hides stays hidden, whoever sends it.
func onTV(sender, owner identity.Principal) identity.Principal {
	if catalog.AgeLimitValue(string(owner.Policy.AgeLimit)) < catalog.AgeLimitValue(string(sender.Policy.AgeLimit)) {
		sender.Policy.AgeLimit = owner.Policy.AgeLimit
	}
	return sender
}

// lend decides how a title is played on a TV signed in to owner: with a pass when the sender asked
// for their own account, or when only they see the title; otherwise without, as the TV's account.
func (s *Service) lend(ctx context.Context, device, owner id.ID, sender identity.Principal, cmd Command) (string, error) {
	ps := s.passes
	if ps == nil || cmd.Type != "play" || owner == sender.AccountID {
		return "", nil
	}
	item, err := id.Decode(id.Item, cmd.ItemID)
	if err != nil {
		return "", ErrInvalid("play: item_id expected")
	}
	tvAs, ok, err := ps.accounts.Principal(ctx, owner)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", ErrUnreachable
	}
	if cmd.As != AsMe {
		if _, err := ps.works.WorkOf(ctx, tvAs, item); err == nil {
			return "", nil
		} else if !errors.Is(err, catalog.ErrNotFound) {
			return "", err
		}
	}
	work, err := ps.works.WorkOf(ctx, onTV(sender, tvAs), item)
	if errors.Is(err, catalog.ErrNotFound) {
		return "", ErrNotForTV
	}
	if err != nil {
		return "", err
	}
	return ps.issue(device, owner, sender.AccountID, work, s.now().Add(PassTTL)), nil
}

// goOn replaces the episode of a series sent without choosing one by the episode the TV's account
// is at: it plays there with that account, not the sender's. What that account does not see, or
// has seen whole, stays as sent.
func (s *Service) goOn(ctx context.Context, owner id.ID, cmd Command) (Command, error) {
	asked := cmd.UpNext
	cmd.UpNext = false // settled here: the TV plays what it is told
	ps := s.passes
	if ps == nil || !asked || cmd.Type != "play" || cmd.As == AsMe {
		return cmd, nil
	}
	item, err := id.Decode(id.Item, cmd.ItemID)
	if err != nil {
		return cmd, ErrInvalid("play: item_id expected")
	}
	tvAs, ok, err := ps.accounts.Principal(ctx, owner)
	if err != nil || !ok {
		return cmd, err
	}
	work, err := ps.works.WorkOf(ctx, tvAs, item)
	if errors.Is(err, catalog.ErrNotFound) {
		return cmd, nil
	}
	if err != nil {
		return cmd, err
	}
	next, err := ps.works.UpNext(ctx, tvAs, work)
	if err == nil && next != nil {
		cmd.ItemID, cmd.PositionMs = id.Encode(id.Item, *next), nil
	}
	return cmd, err
}

// Lent is what a pass opens: As plays Work, and nothing else.
type Lent struct {
	As   identity.Principal
	Work id.ID
}

// OpenPass reads the pass a TV shows with a request; tv is the TV's own session.
func (s *Service) OpenPass(ctx context.Context, tv identity.Principal, pass string) (Lent, error) {
	ps := s.passes
	b, err := base64.RawURLEncoding.DecodeString(pass)
	if ps == nil || err != nil || len(b) != passBody+16 || !hmac.Equal(b[passBody:], ps.mac(b[:passBody])) {
		return Lent{}, ErrPassOver
	}
	var ids [4]id.ID
	for i := range ids {
		if ids[i], err = id.FromBytes(b[i*16 : i*16+16]); err != nil {
			return Lent{}, ErrPassOver
		}
	}
	if int64(binary.BigEndian.Uint64(b[64:passBody])) < s.now().Unix() || ids[0] != tv.DeviceID || ids[1] != tv.AccountID {
		return Lent{}, ErrPassOver
	}
	granted, err := s.store.Granted(ctx, tv.DeviceID, tv.AccountID)
	if err != nil {
		return Lent{}, err
	}
	sender, ok, err := ps.accounts.Principal(ctx, ids[2])
	if err != nil {
		return Lent{}, err
	}
	if !ok || !slices.Contains(granted, ids[2]) {
		return Lent{}, ErrPassOver
	}
	as := onTV(sender, tv)
	as.SessionID, as.DeviceID, as.Network = tv.SessionID, tv.DeviceID, tv.Network
	if as.Network == identity.NetworkRemote && !as.Policy.RemoteAccess {
		return Lent{}, identity.ErrRemoteAccessDenied
	}
	return Lent{As: as, Work: ids[3]}, nil
}

// Covers says whether the pass opens an item: the work lent, a season or an episode of it.
func (s *Service) Covers(ctx context.Context, l Lent, item id.ID) (bool, error) {
	work, err := s.passes.works.WorkOf(ctx, l.As, item)
	if errors.Is(err, catalog.ErrNotFound) {
		return false, nil
	}
	return err == nil && work == l.Work, err
}

// able is what a TV says it knows, in its state; the server reads nothing else there. One that does
// not know passes would play the title as its own account without a word.
type able struct {
	Passes   bool `json:"passes"`
	Keyboard bool `json:"keyboard"`
	Front    bool `json:"front"`
	Hears    bool `json:"hears"`
	// Address, on the home network, of a TV that carries Google's remote service.
	Address string `json:"address"`
}

func abilities(state json.RawMessage) (a able) {
	if len(state) > 0 && json.Unmarshal(state, &a) != nil {
		return able{}
	}
	return a
}
