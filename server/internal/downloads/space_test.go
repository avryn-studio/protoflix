package downloads

import (
	"errors"
	"testing"
	"time"

	"protoflix/server/internal/identity"
	"protoflix/server/internal/library"
	"protoflix/server/internal/platform/id"
)

// The room of the libraries one may download to, and only those; a disk that does
// not answer neither holds the page nor hides the others.
func TestSpace(t *testing.T) {
	e := newEnv(t)
	slow := t.TempDir()
	hung, err := e.libs.Create(e.ctx, e.admin, "Séries", library.Series, []string{slow})
	if err != nil {
		t.Fatal(err)
	}
	release := make(chan struct{})
	defer close(release)
	e.s.free = func(dir string) (int64, bool) {
		if dir == hung.Sources[0].Root {
			<-release
		}
		return 42, true
	}
	for name, p := range map[string]identity.Principal{"admin": e.admin, "adult": e.adult} {
		at := time.Now()
		got, err := e.s.Space(e.ctx, p)
		if err != nil || len(got) != 1 || got[0].Library != id.Encode(id.Library, e.lib.ID) || got[0].Free != 42 {
			t.Errorf("%s: %+v %v", name, got, err)
		}
		// The adult may not download to the other library: its disk is not even asked.
		if d := time.Since(at); (name == "adult") == (d >= spaceWait) {
			t.Errorf("%s: %v", name, d)
		}
	}
	e.s.setEnabled(false, 0)
	if _, err := e.s.Space(e.ctx, e.admin); !errors.Is(err, errDisabled) {
		t.Error(err)
	}
}
