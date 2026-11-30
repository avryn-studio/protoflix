package store

import (
	"slices"
	"testing"

	"protoflix/server/internal/modules/external"
)

// Audit V1, 5.1 and 5.2: an update that adds a surface, moves one or shows it to more people, or sends
// more to the public Internet, asks the administrator again: it is never installed by itself.
func TestNewSurfacesAndPublicReceivesNeedConsent(t *testing.T) {
	var cur, next external.Definition
	cur.Surfaces = []external.SurfaceDef{{Name: "liste", Placement: "home", Audience: "admins"}}
	next.Surfaces = []external.SurfaceDef{{Name: "liste", Placement: "home", Audience: "everyone"}, {Name: "form", Placement: "player", Audience: "everyone"}}
	added := addedCapabilities(cur, next)
	if !slices.Contains(added, "surface:form") || !slices.Contains(added, "surface:liste ← home/everyone") {
		t.Fatalf("added: %v", added)
	}
	if capabilityDigest(cur) == capabilityDigest(next) {
		t.Fatal("the consent digest ignores surfaces")
	}
	cur.Capabilities.NetworkPublic = &external.PublicUse{Receives: []string{"query"}}
	next.Capabilities.NetworkPublic = &external.PublicUse{Receives: []string{"query", "secret:token"}}
	if added := addedCapabilities(cur, next); !slices.Contains(added, "network.public ← secret:token") {
		t.Fatalf("a secret sent to the Internet without asking: %v", added)
	}
	if added := addedCapabilities(cur, cur); len(added) != 0 {
		t.Fatalf("same version, added: %v", added)
	}
}
