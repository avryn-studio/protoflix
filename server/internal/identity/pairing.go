package identity

import (
	"context"
	"crypto/rand"
	"errors"
	"strings"
	"sync"
	"time"

	"protoflix/server/internal/platform/id"
)

/*
 * Signing in a TV without typing on it. The set asks for a short code and shows it; someone already
 * signed in elsewhere enters it, which binds the set to that account; the set, polling with a secret
 * only it holds, then receives its session. The code alone opens nothing: it can only give an account
 * away to the device showing it, and whoever enters it has to be signed in. Kept in memory: a pairing
 * lives minutes, and a server restart only asks for a new code.
 */

const (
	pairingTTL = 10 * time.Minute
	// PairingPollEvery is how often a device should ask.
	PairingPollEvery = 3 * time.Second
	// 31 letters and digits, the ones that cannot be misread, eight times: 8.5e11 codes.
	pairingAlphabet       = "ABCDEFGHJKMNPQRSTUVWXYZ23456789"
	pairingCodeLen        = 8
	maxPairings           = 1024
	maxPairingsPerAddress = 8
	// maxRemotePairings: devices asking from outside the home share half the room. Asking needs no
	// account, so strangers with many IPv6 /64 could otherwise fill it, and the television in the
	// living room could no longer get a code (audit V1, 1.6).
	maxRemotePairings = maxPairings / 2
)

// Pairing is what a device shows and keeps.
type Pairing struct {
	Code      string
	PollToken string
	ExpiresAt time.Time
}

type pendingPairing struct {
	code     string
	pollHash string
	device   DeviceInfo
	address  string
	remote   bool
	expires  time.Time
	approved id.ID
	by       voucher
}

type pairingBook struct {
	mu     sync.Mutex
	byCode map[string]*pendingPairing
	byPoll map[string]*pendingPairing
}

func (b *pairingBook) prune(now time.Time) {
	for code, p := range b.byCode {
		if now.After(p.expires) {
			delete(b.byCode, code)
			delete(b.byPoll, p.pollHash)
		}
	}
}

func (b *pairingBook) remove(p *pendingPairing) {
	delete(b.byCode, p.code)
	delete(b.byPoll, p.pollHash)
}

func newPairingCode() string {
	out := make([]byte, 0, pairingCodeLen)
	limit := byte(256 - 256%len(pairingAlphabet)) // no value favoured
	buf := make([]byte, pairingCodeLen*2)
	for len(out) < pairingCodeLen {
		if _, err := rand.Read(buf); err != nil {
			panic("identity: crypto/rand: " + err.Error())
		}
		for _, c := range buf {
			if c < limit && len(out) < pairingCodeLen {
				out = append(out, pairingAlphabet[int(c)%len(pairingAlphabet)])
			}
		}
	}
	return string(out)
}

// normalizePairingCode reads a code as people type it: any case, with or without its separator.
func normalizePairingCode(s string) string {
	s = strings.ToUpper(s)
	return strings.NewReplacer("-", "", " ", "").Replace(s)
}

// FormatPairingCode writes a code in two groups, as it is shown.
func FormatPairingCode(code string) string {
	if len(code) != pairingCodeLen {
		return code
	}
	return code[:4] + "-" + code[4:]
}

// StartPairing registers a device waiting for an account.
func (s *Service) StartPairing(ctx context.Context, dev DeviceInfo, meta RequestMeta) (Pairing, error) {
	if err := validateDevice(&dev); err != nil {
		return Pairing{}, err
	}
	address := ipKey(meta) // for the count below; asking for a code guesses nothing, so mistyped passwords do not stop it
	now := s.clock()
	b := &s.pairings
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.byCode == nil {
		b.byCode, b.byPoll = map[string]*pendingPairing{}, map[string]*pendingPairing{}
	}
	b.prune(now)
	remote := meta.Network != NetworkLocal
	same, remotes := 0, 0
	for _, p := range b.byCode {
		if p.address == address {
			same++
		}
		if p.remote {
			remotes++
		}
	}
	if same >= maxPairingsPerAddress || len(b.byCode) >= maxPairings || (remote && remotes >= maxRemotePairings) {
		return Pairing{}, rateLimited(time.Minute)
	}
	code := newPairingCode()
	for b.byCode[code] != nil {
		code = newPairingCode()
	}
	token, hash := newSecret(32)
	p := &pendingPairing{code: code, pollHash: string(hash), device: dev, address: address, remote: remote, expires: now.Add(pairingTTL)}
	b.byCode[code], b.byPoll[p.pollHash] = p, p
	return Pairing{Code: code, PollToken: token, ExpiresAt: p.expires}, nil
}

// WaitingDevice is what asks for an account: its name as it gives it, and whether it asks from outside.
type WaitingDevice struct {
	Name   string
	Remote bool
}

// LookupPairing says which device shows a code, before the account is given to it: the code may have come
// in a link somebody else sent (audit 2026-12). Wrong codes count as in ApprovePairing.
func (s *Service) LookupPairing(ctx context.Context, p Principal, code string) (WaitingDevice, error) {
	key := "pairing:" + p.AccountID.String()
	wait, release := s.throttle.Begin(key)
	if wait > 0 {
		return WaitingDevice{}, rateLimited(wait)
	}
	defer release()
	b := &s.pairings
	b.mu.Lock()
	defer b.mu.Unlock()
	b.prune(s.clock())
	found := b.byCode[normalizePairingCode(code)]
	if found == nil || found.approved != id.Nil {
		s.fail(ctx, "pairing", key)
		return WaitingDevice{}, ErrNotFound
	}
	return WaitingDevice{Name: found.device.Name, Remote: found.remote}, nil
}

// ApprovePairing gives the signed-in account to the device showing the code, and says which device.
// Wrong codes count against the account: guessing one would hand an account to a stranger's set.
func (s *Service) ApprovePairing(ctx context.Context, p Principal, code string, meta RequestMeta) (DeviceInfo, error) {
	keys := []string{"pairing:" + p.AccountID.String(), ipKey(meta)}
	wait, release := s.throttle.Begin(keys...)
	if wait > 0 {
		return DeviceInfo{}, rateLimited(wait)
	}
	defer release()
	by, err := s.vouch(ctx, p)
	if err != nil {
		return DeviceInfo{}, err
	}
	now := s.clock()
	b := &s.pairings
	b.mu.Lock()
	defer b.mu.Unlock()
	b.prune(now)
	found := b.byCode[normalizePairingCode(code)]
	if found == nil || found.approved != id.Nil {
		s.fail(ctx, "pairing", keys...)
		return DeviceInfo{}, ErrNotFound
	}
	found.approved, found.by = p.AccountID, by
	s.throttle.Succeed(keys[0])
	return found.device, nil
}

// PollPairing returns the session of an approved device. pending says the code still waits; an
// unknown or expired token is ErrNotFound. A pairing gives one session: the token is then spent.
func (s *Service) PollPairing(ctx context.Context, pollToken, deviceSecret string, meta RequestMeta) (grant SessionGrant, pending bool, err error) {
	now := s.clock()
	hash := hashSecret(pollToken)
	b := &s.pairings
	b.mu.Lock()
	b.prune(now)
	found := b.byPoll[string(hash)]
	if found == nil {
		b.mu.Unlock()
		return SessionGrant{}, false, ErrNotFound
	}
	if found.approved == id.Nil {
		b.mu.Unlock()
		return SessionGrant{}, true, nil
	}
	b.remove(found)
	b.mu.Unlock()

	grant, err = s.deviceSession(ctx, found.approved, found.by, found.device, deviceSecret, meta, now)
	if errors.Is(err, ErrVouchEnded) {
		err = ErrNotFound // for the device, a code like any other that ran out
	}
	return grant, false, err
}
