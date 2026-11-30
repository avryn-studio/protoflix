package playback

import (
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// A player whose session an administrator stopped is told so, not just "ended":
// after "ended" it would open a new session by itself.
func TestStoppedSessionsSayItToTheirPlayer(t *testing.T) {
	s := &Service{now: time.Now}
	stopped, other := id.New(), id.New()
	s.stopped.Store(stopped, time.Now())
	if err := s.endedError(stopped); err != ErrStopped {
		t.Fatalf("stopped by an administrator: %v", err)
	}
	if err := s.endedError(other); err != ErrEnded {
		t.Fatalf("simply ended: %v", err)
	}
	if err := s.StopByAdmin(t.Context(), identity.Principal{Role: identity.RoleAdult}, stopped); err != ErrForbidden {
		t.Fatalf("a non-administrator stopped a session: %v", err)
	}
}
