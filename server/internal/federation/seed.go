package federation

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"log/slog"
	"net/http"

	"protoflix/server/internal/platform/id"
)

// A link made before links v2 has no seed: its meeting-point tokens come
// from the two keys and link ids, which its signed requests carry in clear
// (review of links v2, B3). At the first sync after an update, the side with
// the smaller key agrees one with the other over a signed request: an X25519
// key each way, the request and the answer signed by the link's keys.

const seedPath = "/api/v1/federation/peer/seed"

type seedWire struct {
	MeetKey []byte `json:"meet_key"`
}

// lateSeed is the seed of a link agreed after it was made.
func lateSeed(shared []byte) []byte {
	m := hmac.New(sha256.New, shared)
	m.Write([]byte("protoflix-link-seed-late-v1"))
	return m.Sum(nil)
}

type meetSeedSetter interface {
	SetMeetSeed(ctx context.Context, linkID id.ID, seed []byte) error
}

// needsSeed: this side asks, the link has no seed and the store keeps one.
func (s *Service) needsSeed(l Link) bool {
	_, ok := s.store.(meetSeedSetter)
	return ok && len(l.MeetSeed) == 0 && l.State == StateActive && bytes.Compare(s.pub, l.PeerKey) < 0
}

// agreeSeed gives the link a seed. An older server answers 404: the link
// keeps its tokens from the keys until it is updated.
func (s *Service) agreeSeed(ctx context.Context, l Link) error {
	mine, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	body, _ := json.Marshal(seedWire{MeetKey: mine.PublicKey().Bytes()})
	var out seedWire
	if _, err := s.call(ctx, l, http.MethodPost, seedPath, body, &out); err != nil {
		return err
	}
	shared, err := meetShared(mine, out.MeetKey)
	if err != nil {
		return ErrPeerRefused
	}
	if err := s.store.(meetSeedSetter).SetMeetSeed(ctx, l.ID, lateSeed(shared)); err != nil {
		return err
	}
	s.log.InfoContext(ctx, "federation: the link has its own meeting tokens now", slog.String("link", id.Encode(id.Link, l.ID)))
	s.punch.wake()
	return nil
}

// handleSeed answers the side with the smaller key. Asked again (an answer
// lost on the way), the new seed replaces the one before.
func (s *Service) handleSeed(w http.ResponseWriter, r *http.Request, c *peerCall) {
	ks, ok := s.store.(meetSeedSetter)
	var in seedWire
	if !ok || json.Unmarshal(c.body, &in) != nil || bytes.Compare(c.link.PeerKey, s.pub) >= 0 {
		writePeerError(w, ErrInvalid("seed"))
		return
	}
	mine, err := ecdh.X25519().GenerateKey(rand.Reader)
	if err != nil {
		writePeerError(w, err)
		return
	}
	shared, err := meetShared(mine, in.MeetKey)
	if err != nil {
		writePeerError(w, ErrInvalid("meet_key"))
		return
	}
	if err := ks.SetMeetSeed(r.Context(), c.link.ID, lateSeed(shared)); err != nil {
		writePeerError(w, err)
		return
	}
	s.punch.wake()
	s.answer(w, c.nonce, seedWire{MeetKey: mine.PublicKey().Bytes()})
}
