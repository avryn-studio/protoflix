package identity

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"time"

	"protoflix/server/internal/platform/secretbox"
)

// A file ticket opens one file, for whoever cannot be given the session's token: Android's download
// manager, which writes the headers of a request in a database of its own, or a browser on the TV
// (audit 2026-12, D5). It is sealed, not stored: it holds the hash of the session's token, what it
// opens and until when. It ends with the session, its account or its rights.

var ticketAD = secretbox.AD("file_tickets", "ticket", nil)

const (
	ticketHashLen = 32
	maxTicketLen  = 1024
)

// FileTicket gives a ticket for target, on behalf of the session holding token.
func (s *Service) FileTicket(token, target string, life time.Duration) (ticket string, until time.Time, err error) {
	h := hashSecret(token)
	if s.tickets == nil || token == "" || len(token) > maxSecretLen || len(h) != ticketHashLen {
		return "", time.Time{}, ErrUnauthenticated
	}
	until = s.clock().Add(life)
	b := binary.BigEndian.AppendUint64(append([]byte(nil), h...), uint64(until.UnixMilli()))
	sealed, err := s.tickets.Seal(append(b, target...), ticketAD)
	if err != nil {
		return "", time.Time{}, err
	}
	return base64.RawURLEncoding.EncodeToString(sealed), until, nil
}

// AuthenticateTicket resolves a ticket for target into the Principal of its session, checked as at
// any request: signed out, locked, disabled or out of the home without the right, it opens nothing.
func (s *Service) AuthenticateTicket(ctx context.Context, ticket, target string, meta RequestMeta) (Principal, error) {
	if s.tickets == nil || ticket == "" || len(ticket) > maxTicketLen {
		return Principal{}, ErrUnauthenticated
	}
	sealed, err := base64.RawURLEncoding.DecodeString(ticket)
	if err != nil {
		return Principal{}, ErrUnauthenticated
	}
	b, err := s.tickets.Open(sealed, ticketAD)
	if err != nil || len(b) < ticketHashLen+8 || string(b[ticketHashLen+8:]) != target {
		return Principal{}, ErrUnauthenticated
	}
	if until := binary.BigEndian.Uint64(b[ticketHashLen:]); s.clock().UnixMilli() > int64(until) {
		return Principal{}, ErrUnauthenticated
	}
	return s.authenticateHash(ctx, b[:ticketHashLen], meta)
}
