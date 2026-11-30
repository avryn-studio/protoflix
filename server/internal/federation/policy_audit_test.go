package federation

import (
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// An owner who may not keep originals out of the server's reach cannot have them copied to another
// server either: "copy" counts as "play" (audit V1, 6.1).
func TestCopyFollowsTheOwnersPolicy(t *testing.T) {
	gs := []Grant{{Scope: ScopeLibrary, Target: id.New(), Level: LevelCopy}, {Scope: ScopeItem, Target: id.New(), Level: LevelView}}
	user := identity.Principal{Role: identity.RoleAdult, Policy: identity.Policy{RemoteMaxQuality: identity.QualityOriginal}}
	if got := withinPolicy(user, gs); got[0].Level != LevelPlay || got[1].Level != LevelView {
		t.Fatalf("no offline copies: %+v", got)
	}
	if gs[0].Level != LevelCopy {
		t.Fatal("the grants read were changed")
	}
	user.Policy.OfflineAllowed = true
	if got := withinPolicy(user, gs); got[0].Level != LevelCopy {
		t.Fatalf("offline copies allowed: %+v", got)
	}
	user.Policy.RemoteMaxQuality = "720p"
	if got := withinPolicy(user, gs); got[0].Level != LevelPlay {
		t.Fatalf("a quality cap away from home: %+v", got)
	}
	admin := identity.Principal{Role: identity.RoleAdmin}
	if got := withinPolicy(admin, gs); got[0].Level != LevelCopy {
		t.Fatalf("administrator: %+v", got)
	}
}
