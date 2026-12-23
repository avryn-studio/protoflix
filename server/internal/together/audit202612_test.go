package together

import (
	"context"
	"testing"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

type onlyFor struct {
	item id.ID
	who  id.ID
}

func (o onlyFor) Visible(_ context.Context, p identity.Principal, item id.ID) (Title, error) {
	if item == o.item && p.AccountID != o.who {
		return Title{}, ErrNotFound
	}
	return Title{Name: "Titre secret"}, nil
}

// A room that moves to a title a member may not see does not tell them its name (audit 2026-12).
func TestTheNextTitleIsNotNamedToWhoMayNotSeeIt(t *testing.T) {
	s, _, _ := setup(t)
	a, b := person("Alice"), person("Bruno")
	next := id.New()
	s.SetTitles(onlyFor{next, a.AccountID})
	r := open(t, s, a, 0)
	if j, err := s.Join(t.Context(), b, r.Code); err != nil || j.Room.Media.Name == "" {
		t.Fatalf("%+v %v", j, err)
	}
	rep, err := s.Act(t.Context(), a, r.ID, Action{Type: "item", ItemID: id.Encode(id.Item, next)})
	if err != nil || rep.Room.Media.Name != "Titre secret" {
		t.Fatalf("%+v %v", rep, err)
	}
	if got, err := s.Get(b, r.ID); err != nil || got.Room.Media.Name != "" {
		t.Errorf("Bruno reads %q, %v", got.Room.Media.Name, err)
	}
	if _, err := s.Act(t.Context(), a, r.ID, Action{Type: "item", ItemID: film}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(b, r.ID); got.Room.Media.Name == "" {
		t.Error("the name does not come back")
	}
}
