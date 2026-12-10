package federation

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"testing"
	"time"

	"protoflix/server/internal/platform/id"
)

type deadStore struct {
	Store
	links []Link
}

func (d *deadStore) Links(context.Context, *id.ID) ([]Link, error) { return d.links, nil }

func (d *deadStore) DeadNotified(_ context.Context, linkID id.ID, at time.Time) error {
	for i := range d.links {
		if d.links[i].ID == linkID {
			d.links[i].DeadNotified = &at
		}
	}
	return nil
}

// A link whose other server has been silent both ways for three days is
// reported to its account once; a suspended one, or one heard of lately, is not.
func TestDeadLinkReportedOnce(t *testing.T) {
	now := time.Now().UTC()
	old, recent := now.Add(-4*24*time.Hour), now.Add(-2*time.Hour)
	st := &deadStore{links: []Link{
		{ID: id.New(), State: StateActive, CreatedAt: old.Add(-time.Hour), LastSeen: &old},
		{ID: id.New(), State: StateActive, CreatedAt: old, LastSeen: &recent},
		{ID: id.New(), State: StateSuspended, CreatedAt: old},
		{ID: id.New(), State: StateActive, CreatedAt: old}, // never heard of since its creation
	}}
	_, key, _ := ed25519.GenerateKey(rand.Reader)
	var told []id.ID
	s := New(st, Options{Key: key, Now: func() time.Time { return now }, LinkDead: func(_ context.Context, l Link) { told = append(told, l.ID) }})
	s.reportDead(context.Background())
	s.reportDead(context.Background())
	if len(told) != 2 || told[0] != st.links[0].ID || told[1] != st.links[3].ID {
		t.Fatalf("told of %v", told)
	}
}
