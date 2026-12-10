package sqlstore_test

import (
	"testing"

	"protoflix/server/internal/offline"
	"protoflix/server/internal/platform/id"
	"protoflix/server/internal/playback"
)

// Conversions run one at a time: an account's later copies come after another account's
// first one (audit V1, 11.5).
func TestConversionsTakeTurns(t *testing.T) {
	e := newEnv(t)
	e.mode = playback.Transcode
	a, b := e.account(true), e.account(true)
	prio := func(v offline.View) int {
		t.Helper()
		cid, _ := id.Decode(id.OfflineCopy, v.ID)
		for _, p := range []id.ID{a.AccountID, b.AccountID} {
			if c, err := e.store.Get(e.ctx, p, cid); err == nil && c.Job != nil {
				j, err := e.queue.Get(e.ctx, *c.Job)
				if err != nil {
					t.Fatal(err)
				}
				return j.Priority
			}
		}
		t.Fatalf("no job for %s", v.ID)
		return 0
	}
	var got []int
	for _, q := range []string{"high", "medium", "low"} {
		v, err := e.svc.Ask(e.ctx, a, offline.Request{Item: e.item, Quality: q})
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, prio(v))
	}
	v, err := e.svc.Ask(e.ctx, b, offline.Request{Item: e.item, Quality: "high"})
	if err != nil {
		t.Fatal(err)
	}
	got = append(got, prio(v))
	if got[0] != 20 || got[1] != 19 || got[2] != 18 || got[3] != 20 {
		t.Fatalf("priorities %v, want [20 19 18 20]", got)
	}
}
