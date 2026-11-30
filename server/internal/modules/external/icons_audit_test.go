package external

import (
	"strings"
	"testing"
)

// Audit V1, 5.6: an icon's numbers fit a 24 × 24 box, and there are not thousands of them.
func TestIconNumbersAreBounded(t *testing.T) {
	if !iconNumbersFit("M4 6h16M4 12h16M4 18h10") {
		t.Fatal("a plain icon refused")
	}
	for _, p := range []string{"M0 0L1e39 1", "M0 0L-5000 2", "M" + strings.Repeat("1 ", 600)} {
		if iconNumbersFit(p) {
			t.Errorf("accepted %.30q", p)
		}
	}
}
