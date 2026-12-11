package offline

import (
	"testing"

	"protoflix/server/internal/catalog"
	ma "protoflix/server/internal/mediaanalysis"
)

// A quality's rate is a ceiling: a picture is copied only when it is under it.
func TestConvertSpecCopiesOnlyUnderTheRate(t *testing.T) {
	q := Qualities["medium"]
	for _, c := range []struct {
		rate int64
		copy bool
	}{{2_500_000, true}, {3_000_000, true}, {3_000_001, false}, {3_600_000, false}, {0, false}} {
		m := catalog.Playable{Streams: []ma.Stream{{Kind: ma.Video, Index: 0, Codec: "h264", BitDepth: 8, HDR: ma.SDR, Height: 720, BitRate: c.rate}}}
		if got := ConvertSpec(m, q).CopyVideo; got != c.copy {
			t.Errorf("%d b/s: copied %v, want %v", c.rate, got, c.copy)
		}
	}
}
