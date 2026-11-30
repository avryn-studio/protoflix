package federation

import (
	"context"
	"net/http/httptest"
	"testing"

	"protoflix/server/internal/platform/id"
)

// A withdrawn share cuts what is being sent on the link, mid-file.
func TestCutStopsWhatIsSent(t *testing.T) {
	var f inflight
	link := id.New()
	ctx, cancel := context.WithCancel(context.Background())
	k := f.add(link, cancel, "")
	w := cutWriter{ResponseWriter: httptest.NewRecorder(), ctx: ctx}
	if _, err := w.Write([]byte("first part")); err != nil {
		t.Fatal(err)
	}
	f.cut(link)
	if _, err := w.Write([]byte("the rest")); err == nil {
		t.Fatal("still sent after the cut")
	}
	f.done(link, k)
}

func TestLowered(t *testing.T) {
	lib, film := id.New(), id.New()
	old := []Grant{{Scope: ScopeLibrary, Target: lib, Level: LevelPlay}, {Scope: ScopeItem, Target: film, Level: LevelCopy}}
	for _, c := range []struct {
		now  []Grant
		want bool
	}{
		{old, false},
		// A title of the library gets a share of its own, below copy: it may
		// allow less than the library did (security review, R2).
		{[]Grant{old[0], {Scope: ScopeItem, Target: film, Level: LevelCopy}, {Scope: ScopeItem, Target: id.New(), Level: LevelView}}, true},
		{[]Grant{old[0], old[1], {Scope: ScopeItem, Target: id.New(), Level: LevelNone}}, true},
		// More, never less: nothing to cut.
		{[]Grant{old[0], old[1], {Scope: ScopeItem, Target: id.New(), Level: LevelCopy}}, false},
		{[]Grant{{Scope: ScopeLibrary, Target: lib, Level: LevelCopy}, old[1], {Scope: ScopeLibrary, Target: id.New(), Level: LevelView}}, false},
		{[]Grant{old[0]}, true},
		{[]Grant{old[0], {Scope: ScopeItem, Target: film, Level: LevelPlay}}, true},
	} {
		if got := lowered(old, c.now); got != c.want {
			t.Errorf("lowered(%v) = %v", c.now, got)
		}
	}
}

// What is under way in the owner's rights of the moment stops once they
// change; what is not in anyone's rights (a link undone) is left to cut.
func TestCutUnlikeRights(t *testing.T) {
	var f inflight
	link := id.New()
	ctxA, cancelA := context.WithCancel(context.Background())
	ctxB, cancelB := context.WithCancel(context.Background())
	ctxC, cancelC := context.WithCancel(context.Background())
	f.add(link, cancelA, "admin||libA,libB")
	f.add(link, cancelB, "admin||libA")
	f.add(link, cancelC, "")
	if got := f.watched(); len(got) != 1 || got[0] != link {
		t.Fatalf("watched %v", got)
	}
	if n := f.cutUnlike(link, "admin||libA"); n != 1 {
		t.Fatalf("cut %d", n)
	}
	if ctxA.Err() == nil || ctxB.Err() != nil || ctxC.Err() != nil {
		t.Fatalf("cut: %v %v %v", ctxA.Err(), ctxB.Err(), ctxC.Err())
	}
	if n := f.cutUnlike(link, "-"); n != 1 || ctxB.Err() == nil || ctxC.Err() != nil {
		t.Fatalf("no rights left: %d %v %v", n, ctxB.Err(), ctxC.Err())
	}
}
