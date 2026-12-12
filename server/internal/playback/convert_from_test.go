package playback

import (
	"testing"
	"time"
)

// Asked from its last instant, a film keeps pictures to convert.
func TestConvertFromLeavesPictures(t *testing.T) {
	for _, c := range []struct {
		at, film int64
		want     time.Duration
	}{
		{30_000, 121_622, 30 * time.Second},
		{121_622, 121_622, 119_622 * time.Millisecond},
		{120_000, 121_622, 119_622 * time.Millisecond},
		{1_500, 1_500, 0}, // shorter than the margin
		{30_000, 0, 30 * time.Second},
	} {
		if got := convertFrom(c.at, c.film); got != c.want {
			t.Errorf("%d of %d: %v, want %v", c.at, c.film, got, c.want)
		}
	}
}
