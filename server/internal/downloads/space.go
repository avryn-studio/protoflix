package downloads

import (
	"context"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/storage"
)

// spaceWait bounds how long a disk that no longer answers holds the page.
const spaceWait = 2 * time.Second

// Room is the free space where a library's downloads would go.
type Room struct {
	Library string `json:"library_id"`
	Free    int64  `json:"free_bytes"`
}

// Space tells p how much room is left in each library they may download to. A
// library whose disk is absent, or silent, is left out.
func (s *Service) Space(ctx context.Context, p identity.Principal) ([]Room, error) {
	if !s.isEnabled() {
		return nil, errDisabled
	}
	libs, err := s.o.Libraries.All(ctx) // List hides the folders from members
	if err != nil {
		return nil, err
	}
	type answer struct {
		lib  id.ID
		free int64
		ok   bool
	}
	// Room for every answer: one that comes too late ends its goroutine all the same.
	got := make(chan answer, len(libs))
	asked := make([]id.ID, 0, len(libs))
	for _, l := range libs {
		if l.Kind == library.Private || !library.Visible(p, l.ID) || !MayDownloadTo(p, l) {
			continue
		}
		for _, src := range l.Sources { // the first one online, as destinationKind does
			if src.State != storage.Online {
				continue
			}
			asked = append(asked, l.ID)
			go func() {
				free, ok := s.free(src.Root)
				got <- answer{l.ID, free, ok}
			}()
			break
		}
	}
	free := map[id.ID]int64{}
	late := time.NewTimer(spaceWait)
	defer late.Stop()
wait:
	for range asked {
		select {
		case a := <-got:
			if a.ok {
				free[a.lib] = a.free
			}
		case <-late.C:
			break wait
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	out := []Room{}
	for _, lib := range asked {
		if f, ok := free[lib]; ok {
			out = append(out, Room{id.Encode(id.Library, lib), f})
		}
	}
	return out, nil
}
