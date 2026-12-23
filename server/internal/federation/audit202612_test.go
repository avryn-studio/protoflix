package federation

import (
	"errors"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// Links between servers are the administrators': refused by the server, not only left out of the pages; a
// quick code is not enough either (audit 2026-12).
func TestLinksAreTheAdministrators(t *testing.T) {
	if err := mustAdmin(identity.Principal{Role: identity.RoleAdmin}); err != nil {
		t.Fatal(err)
	}
	s := &Service{}
	for _, p := range []identity.Principal{
		{Role: identity.RoleAdult, Policy: identity.Policy{DownloadsAllowed: true, OfflineAllowed: true}},
		{Role: identity.RoleAdmin, QuickUnlocked: true},
	} {
		for name, err := range map[string]error{
			"invites": second(s.Invites(t.Context(), p)),
			"revoke":  s.RevokeInvite(t.Context(), p, id.New()),
			"members": second(s.Household(t.Context(), p)),
			"accept":  second(s.Accept(t.Context(), p, "code", "", "")),
			"update":  second(s.Update(t.Context(), p, id.New(), LinkChange{})),
			"viewers": s.SetViewers(t.Context(), p, id.New(), nil),
		} {
			if !errors.Is(err, ErrForbidden) {
				t.Errorf("%s, %s: %v", p.Role, name, err)
			}
		}
		if _, _, err := s.CreateInvite(t.Context(), p, "", "", nil); !errors.Is(err, ErrForbidden) {
			t.Errorf("%s, invite: %v", p.Role, err)
		}
	}
}

func second[T any](_ T, err error) error { return err }
