package catalog

import (
	"context"

	"protoflix/server/internal/platform/id"
)

// Origin is the server a received work came from (ADR 0050): the cards and
// the pages say it, and a list can keep or leave out what a link brought.
type Origin struct {
	LinkID string `json:"link_id"`
	// PeerName is what people call it: the link's name if given, else the
	// person who shares, else the other server's name.
	PeerName string `json:"peer_name"`
	// Server is the other server's own name.
	Server string `json:"server,omitempty"`
	// Offline: that server does not answer now (or the link is stopped): the
	// work stays in the lists, greyed, and cannot be played.
	Offline bool `json:"offline,omitempty"`
}

// Origin filters of Query.Origin.
const (
	// OriginMine keeps this server's own works.
	OriginMine = "mine"
	// OriginShared keeps the works linked servers share.
	OriginShared = "shared"
)

// SetOrigins says which libraries were received, and from where.
func (s *Service) SetOrigins(f func(ctx context.Context) (map[id.ID]Origin, error)) { s.origins = f }

func (s *Service) originsOf(ctx context.Context) map[id.ID]Origin {
	if s.origins == nil {
		return nil
	}
	m, err := s.origins(ctx)
	if err != nil {
		return nil
	}
	return m
}

// byOrigin narrows libraries to an origin: mine, shared, or a link's public id.
func byOrigin(libs []id.ID, origins map[id.ID]Origin, origin string) []id.ID {
	if origin == "" {
		return libs
	}
	var keep []id.ID
	for _, l := range libs {
		o, received := origins[l]
		switch {
		case origin == OriginMine && !received,
			origin == OriginShared && received,
			received && o.LinkID == origin:
			keep = append(keep, l)
		}
	}
	return keep
}
