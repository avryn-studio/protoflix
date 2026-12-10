package federation

import (
	"context"
	"crypto/ed25519"
	"log/slog"
	"net/http"

	"protoflix/server/internal/installkey"
	"protoflix/server/internal/platform/id"
)

// HeaderSuccession carries the acts of succession of this server's key
// (ADR 0066): a linked server that pinned an older key follows them to the
// one that signs, and pins it instead.
const HeaderSuccession = "Protoflix-Succession"

// peerKeySetter is the part of a Store that replaces a link's pinned key.
type peerKeySetter interface {
	SetPeerKey(ctx context.Context, linkID id.ID, key ed25519.PublicKey) error
}

// addSuccession: every signed request carries the acts, when the key changed
// once. The server syncs each link a minute after it starts: the other
// servers learn the new key then.
func (s *Service) addSuccession(h http.Header) {
	if v := installkey.Header(s.o.KeyHistory); v != "" {
		h.Set(HeaderSuccession, v)
	}
}

// succeeded: the request is signed by a key that the link's pinned one gave
// its place to. The link pins the new key from now on.
func (s *Service) succeeded(ctx context.Context, l *Link, h http.Header, key ed25519.PublicKey) bool {
	ks, ok := s.store.(peerKeySetter)
	if !ok || !installkey.Follow(l.PeerKey, key, installkey.ParseHeader(h.Get(HeaderSuccession))) {
		return false
	}
	if err := ks.SetPeerKey(ctx, l.ID, key); err != nil {
		s.log.WarnContext(ctx, "federation: the other server's new key not kept", slog.Any("error", err))
		return false
	}
	old := l.PeerKey
	l.PeerKey = key
	s.log.InfoContext(ctx, "federation: the other server changed its key", slog.String("link", id.Encode(id.Link, l.ID)),
		slog.String("from", Fingerprint(old)), slog.String("to", Fingerprint(key)))
	// A way through the boxes opened with the old key is that key's: closed.
	s.punch.dropKey(old)
	return true
}
