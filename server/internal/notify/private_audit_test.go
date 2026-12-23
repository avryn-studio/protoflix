package notify

import (
	"context"
	"maps"
	"slices"
	"testing"
	"time"

	"protoflix/server/internal/downloads"
	"protoflix/server/internal/events"
	"protoflix/server/internal/jobs"
	"protoflix/server/internal/notify/outside"
	"protoflix/server/internal/platform/id"
)

type keptStore struct{ got []Notification }

func (k *keptStore) Add(_ context.Context, n Notification) (bool, error) {
	k.got = append(k.got, n)
	return true, nil
}
func (k *keptStore) List(context.Context, id.ID, bool, id.ID, int) ([]Notification, error) {
	return nil, nil
}
func (k *keptStore) Purge(context.Context, time.Time) (int64, error) { return 0, nil }

// A failed job on someone's private space is told to them, not to the administrators (audit V1, 7.5).
func TestAPrivateFailureStaysWithItsOwner(t *testing.T) {
	st := &keptStore{}
	s := New(Options{Store: st})
	owner := id.New()
	failed := jobs.View{ID: "job_1", State: jobs.StateFailed, Label: "Scan complet de /private/x"}
	s.handle(context.Background(), events.Event{Topic: "jobs", Type: "updated", Data: failed, Audience: events.Audience{Account: &owner}})
	if len(st.got) != 1 || st.got[0].Account == nil || *st.got[0].Account != owner {
		t.Fatalf("private job: %+v", st.got)
	}
	st.got = nil
	s.handle(context.Background(), events.Event{Topic: "jobs", Type: "updated", Data: failed, Audience: events.Audience{Admins: true}})
	if len(st.got) != 1 || st.got[0].Account != nil {
		t.Fatalf("shared job: %+v", st.got)
	}
}

// What leaves the house: nothing of a private space, no path or title of a task, and the
// parameters of the rest.
func TestWhatMayBeToldOutside(t *testing.T) {
	var out []outside.Event
	s := New(Options{Store: &keptStore{}, Outside: func(e outside.Event) { out = append(out, e) }})
	owner := id.New()
	ctx := context.Background()
	private, shared := events.Audience{Account: &owner}, events.Audience{Admins: true, Account: &owner}
	failed := jobs.View{ID: "job_1", Type: "library.scan", State: jobs.StateFailed, Label: "Scan complet de /private/x"}
	done := downloads.View{ID: "dwn_1", Name: "Le Titre", State: downloads.Completed}

	s.handle(ctx, events.Event{Topic: "jobs", Type: "updated", Data: failed, Audience: private})
	s.handle(ctx, events.Event{Topic: "downloads", Type: "updated", Data: done, Audience: private})
	if err := s.Add(ctx, Notification{Account: &owner, Kind: LinkDead, Params: map[string]string{"name": "Chez Bob"}, Key: "k"}); err != nil {
		t.Fatal(err)
	}
	if len(out) != 0 {
		t.Fatalf("told outside: %+v", out)
	}
	s.handle(ctx, events.Event{Topic: "jobs", Type: "updated", Data: failed, Audience: shared})
	s.handle(ctx, events.Event{Topic: "downloads", Type: "updated", Data: done, Audience: shared})
	if len(out) != 2 || !maps.Equal(out[0].Params, map[string]string{"type": "library.scan"}) || out[0].ID == "" {
		t.Fatalf("task: %+v", out)
	}
	if out[1].Params["name"] != "Le Titre" || out[1].Account == nil || *out[1].Account != owner {
		t.Fatalf("download: %+v", out[1])
	}
	for _, e := range out {
		if !slices.Contains(OutsideKinds, e.Kind) {
			t.Errorf("%s cannot be chosen", e.Kind)
		}
	}
}
