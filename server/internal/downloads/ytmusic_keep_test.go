package downloads

import (
	"testing"
)

// A passing song listened to a third time within a month is asked for in
// the library, for that listener, once; the count outlives a restart
// (ADR 0051).
func TestAPassingSongListenedToOftenIsKept(t *testing.T) {
	e, _, _ := musicEnv(t)
	withYTMusic(t, e)
	video := "dQw4w9WgXcQ"
	count := func() int {
		t.Helper()
		list, err := e.s.List(e.ctx, e.adult)
		if err != nil {
			t.Fatal(err)
		}
		return len(list)
	}
	before := count()
	for i := 1; i <= 2; i++ {
		if e.s.PassagePlayed(e.ctx, e.adult, video) {
			t.Fatalf("kept at listen %d", i)
		}
	}
	// A restart: the counts are read again from their file.
	e.s.plays = passagePlays{}
	if !e.s.PassagePlayed(e.ctx, e.adult, video) {
		t.Fatal("not kept at the third listen")
	}
	if count() != before+1 {
		t.Fatalf("downloads: %d, then %d", before, count())
	}
	if e.s.PassagePlayed(e.ctx, e.adult, video) || count() != before+1 {
		t.Fatal("asked twice")
	}
	// Another listener counts from zero; a bad id never counts.
	if e.s.PassagePlayed(e.ctx, e.admin, video) || e.s.PassagePlayed(e.ctx, e.adult, "../x") {
		t.Fatal("counted for another, or a bad id")
	}
}
