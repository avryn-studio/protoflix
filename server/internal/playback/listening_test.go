package playback

import (
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/platform/id"
)

// A song played in passing, outside any session, shows among the sessions
// running now: once per device, replaced by the next one, gone with its end,
// with the next session on the device, or when an administrator stops it.
func TestASongInPassingShowsAmongTheSessions(t *testing.T) {
	now := time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)
	s := &Service{now: func() time.Time { return now }}
	tv := identity.Principal{AccountID: id.New(), DeviceID: id.New(), DisplayName: "Ana", Role: identity.RoleAdmin, Network: identity.NetworkLocal}
	song := Listening{Key: "aaaaaaaaaa1", Title: "Pusher", Artist: "Justice", Duration: 3 * time.Minute, Codec: "opus", Channels: 2}
	live := func() []AdminSession {
		t.Helper()
		return s.listenSessions(t.Context())
	}

	s.Listen(t.Context(), tv, song)
	got := live()
	if len(got) != 1 || got[0].Title != "Pusher" || got[0].Artist != "Justice" || got[0].Account.DisplayName != "Ana" ||
		got[0].State != "playing" || got[0].DurationMs != 180_000 || got[0].Source.Audio == nil || got[0].Reasons == nil {
		t.Fatalf("listening: %+v", got)
	}
	first := got[0].ID

	// The player reads further: the same listening, a minute on.
	now = now.Add(time.Minute)
	s.Listen(t.Context(), tv, song)
	if got := live(); len(got) != 1 || got[0].ID != first || got[0].PositionMs != 60_000 {
		t.Fatalf("read further: %+v", got)
	}

	// The next song replaces it.
	next := Listening{Key: "bbbbbbbbbb1", Title: "Genesis", Duration: 4 * time.Minute}
	s.Listen(t.Context(), tv, next)
	if got := live(); len(got) != 1 || got[0].ID == first || got[0].Title != "Genesis" {
		t.Fatalf("next song: %+v", got)
	}

	// Another device listens too.
	phone := tv
	phone.DeviceID = id.New()
	s.Listen(t.Context(), phone, song)
	if got := live(); len(got) != 2 {
		t.Fatalf("two devices: %+v", got)
	}

	// The song ends (with a grace for a pause).
	now = now.Add(4*time.Minute + listenGrace + time.Second)
	if got := live(); len(got) != 0 {
		t.Fatalf("after their end: %+v", got)
	}

	// A session on the device ends it.
	s.Listen(t.Context(), tv, song)
	s.EndListening(tv.AccountID, tv.DeviceID)
	if got := live(); len(got) != 0 {
		t.Fatalf("after a session began: %+v", got)
	}

	// An administrator stops it.
	s.Listen(t.Context(), tv, song)
	sid, err := id.Decode(id.Session, live()[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.StopByAdmin(t.Context(), tv, sid); err != nil {
		t.Fatal(err)
	}
	if got := live(); len(got) != 0 {
		t.Fatalf("stopped: %+v", got)
	}
}
