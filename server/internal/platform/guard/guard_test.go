package guard

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
)

func TestAPanicStaysInItsWork(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(slog.NewTextHandler(&out, nil))
	if Do(log, "copy", func() { panic("broken") }) || !strings.Contains(out.String(), "work=copy panic=broken") {
		t.Errorf("not said: %s", out.String())
	}
	if !Do(log, "copy", func() {}) {
		t.Error("a work that ends is said broken")
	}
}
