package store

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

// Each search of the repositories leaves one line: where, and what is newer.
func TestEachCheckSaysWhatItFound(t *testing.T) {
	w := newWorld(t)
	var buf bytes.Buffer
	w.store.o.Log = slog.New(slog.NewTextHandler(&buf, nil))
	v1 := definition(modID, "1.0", "one.example.org")
	w.publish(v1, 1, "ok one")
	w.check()
	if n := strings.Count(buf.String(), "modules: checked, nothing new"); n != 1 || !strings.Contains(buf.String(), w.srv.URL) {
		t.Fatalf("one line naming the source, got %d:\n%s", n, buf.String())
	}
	w.mustInstall(v1)
	w.publish(definition(modID, "2.0", "one.example.org"), 2, "ok two")
	buf.Reset()
	w.check()
	if n := strings.Count(buf.String(), "modules: checked"); n != 1 || !strings.Contains(buf.String(), modID+" 1.0 → 2.0") {
		t.Fatalf("one line with the update, got %d:\n%s", n, buf.String())
	}
}
