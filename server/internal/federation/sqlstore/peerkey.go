package sqlstore

import (
	"context"
	"crypto/ed25519"
	"errors"

	"protoflix/server/internal/platform/id"
)

// SetPeerKey pins another key for a link: the one the pinned key gave its
// place to (ADR 0066). The tokens of the meeting point of a link made before
// links v2 come from the keys: they follow.
func (s *Store) SetPeerKey(ctx context.Context, linkID id.ID, key ed25519.PublicKey) error {
	if len(key) != ed25519.PublicKeySize {
		return errors.New("federation: a key is 32 bytes")
	}
	_, err := s.db.Writer().ExecContext(ctx, `UPDATE federation_links SET peer_key = ? WHERE id = ?`, []byte(key), linkID.Bytes())
	return err
}

// SetMeetSeed keeps the seed a link made before links v2 agreed later
// (review of links v2, B3).
func (s *Store) SetMeetSeed(ctx context.Context, linkID id.ID, seed []byte) error {
	if len(seed) != 32 {
		return errors.New("federation: a seed is 32 bytes")
	}
	clear, sealed, err := s.sealSeed(linkID, seed)
	if err != nil {
		return err
	}
	_, err = s.db.Writer().ExecContext(ctx, `UPDATE federation_links SET meet_seed = ?, meet_seed_sealed = ? WHERE id = ?`, clear, sealed, linkID.Bytes())
	return err
}
