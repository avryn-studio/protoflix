package sqlstore

import (
	"context"
	"crypto/rand"

	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/platform/secretbox"
)

/*
 * The secrets of the links are sealed (review of links v2, B4). The hash of an invitation's
 * secret is the key of the proof the accepting server makes: in clear, a copy of the
 * database was enough to accept an invitation not used yet, in the name of its account. A
 * link's seed makes its meeting tokens. Both are sealed with the server's secrets key.
 */

// Sealed makes the store seal the secrets of invitations and links with box. Without it
// (tests, a server whose key is missing), they are kept clear as before.
func (s *Store) Sealed(box *secretbox.Box) *Store {
	s.box = box
	return s
}

func inviteAD(invite id.ID) []byte {
	return secretbox.AD("federation_invites", "secret_sealed", invite.Bytes())
}
func seedAD(link id.ID) []byte {
	return secretbox.AD("federation_links", "meet_seed_sealed", link.Bytes())
}

// open returns a sealed value, nothing when the key cannot open it: the invitation is then
// refused, the link's tokens start again from the keys until a seed is agreed again.
func (s *Store) open(sealed, ad []byte) []byte {
	if s.box == nil {
		return nil
	}
	b, err := s.box.Open(sealed, ad)
	if err != nil {
		return nil
	}
	return b
}

// sealInvite gives what goes into secret_sha256 (32 random bytes once sealed: the column
// must stay unique) and secret_sealed.
func (s *Store) sealInvite(invite id.ID, hash []byte) (clear, sealed []byte, err error) {
	if s.box == nil {
		return hash, nil, nil
	}
	if sealed, err = s.box.Seal(hash, inviteAD(invite)); err != nil {
		return nil, nil, err
	}
	clear = make([]byte, 32)
	_, err = rand.Read(clear)
	return clear, sealed, err
}

// sealSeed gives what goes into meet_seed and meet_seed_sealed.
func (s *Store) sealSeed(link id.ID, seed []byte) (clear, sealed any, err error) {
	if len(seed) == 0 {
		return nil, nil, nil
	}
	if s.box == nil {
		return seed, nil, nil
	}
	b, err := s.box.Seal(seed, seedAD(link))
	return nil, b, err
}

// SealExisting seals the secrets kept clear before 00072. The rows rewritten leave no clear
// copy in the file (secure_delete, as for the addresses of live TV).
func (s *Store) SealExisting(ctx context.Context) (invites, links int, err error) {
	if s.box == nil {
		return 0, 0, nil
	}
	w := s.db.Writer()
	if _, err := w.ExecContext(ctx, `PRAGMA secure_delete = ON`); err != nil {
		return 0, 0, err
	}
	defer func() { _, _ = w.ExecContext(context.WithoutCancel(ctx), `PRAGMA secure_delete = OFF`) }()
	type row struct {
		id    []byte
		value []byte
	}
	read := func(q string) ([]row, error) {
		rows, err := w.QueryContext(ctx, q)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var out []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.id, &r.value); err != nil {
				return nil, err
			}
			out = append(out, r)
		}
		return out, rows.Err()
	}
	invs, err := read(`SELECT id, secret_sha256 FROM federation_invites WHERE secret_sealed IS NULL`)
	if err != nil {
		return 0, 0, err
	}
	for _, r := range invs {
		clear, sealed, err := s.sealInvite(mustID(r.id), r.value)
		if err != nil {
			return invites, 0, err
		}
		if _, err := w.ExecContext(ctx, `UPDATE federation_invites SET secret_sha256 = ?, secret_sealed = ? WHERE id = ?`, clear, sealed, r.id); err != nil {
			return invites, 0, err
		}
		invites++
	}
	lks, err := read(`SELECT id, meet_seed FROM federation_links WHERE meet_seed IS NOT NULL AND meet_seed_sealed IS NULL`)
	if err != nil {
		return invites, 0, err
	}
	for _, r := range lks {
		_, sealed, err := s.sealSeed(mustID(r.id), r.value)
		if err != nil {
			return invites, links, err
		}
		if _, err := w.ExecContext(ctx, `UPDATE federation_links SET meet_seed = NULL, meet_seed_sealed = ? WHERE id = ?`, sealed, r.id); err != nil {
			return invites, links, err
		}
		links++
	}
	return invites, links, nil
}
