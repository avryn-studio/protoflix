package playback

import (
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/transcoding"
)

// The cards' choices are the administrator's alone: an adult account can
// neither read nor change them (checked before the store is touched).
func TestOnlyAnAdministratorPlacesConversions(t *testing.T) {
	s := &Service{now: time.Now}
	adult := identity.Principal{Role: identity.RoleAdult}
	if _, err := s.PlacementSettings(t.Context(), adult); err != ErrForbidden {
		t.Fatalf("read by an adult: %v", err)
	}
	if _, err := s.SetPlacementSettings(t.Context(), adult, transcoding.Placement{AllCards: true}); err != ErrForbidden {
		t.Fatalf("changed by an adult: %v", err)
	}
}
