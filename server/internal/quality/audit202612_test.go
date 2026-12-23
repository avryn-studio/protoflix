package quality

import (
	"context"
	"errors"
	"testing"
	"time"
)

var errNoEngine = errors.New("the engine did not start")

type noEngine struct{ *fakeInspector }

func (noEngine) Tail(context.Context, File, []int, time.Duration) (Tail, error) {
	return Tail{}, errNoEngine
}

// An engine that does not start says nothing of the files: they are not noted as checked (audit 2026-12).
func TestPassStopsWithoutAnEngine(t *testing.T) {
	s, st, in := setup(t, "a.mkv", "b.mkv")
	s.o.Inspector = noEngine{in}
	s.o.Broken = func(err error) bool { return errors.Is(err, errNoEngine) }
	if _, err := s.RunPass(t.Context(), time.Minute, nil); !errors.Is(err, errNoEngine) || len(st.saved) != 0 {
		t.Fatalf("%v, saved %v", err, st.saved)
	}
}
