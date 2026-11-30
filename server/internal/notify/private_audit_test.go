package notify

import (
	"context"
	"testing"
	"time"

	"protoflix/server/internal/events"
	"protoflix/server/internal/jobs"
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
