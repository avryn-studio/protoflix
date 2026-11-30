package transcoding

import "testing"

func TestAACBitrateFor(t *testing.T) {
	for _, c := range []struct {
		channels int
		limit    int64
		want     int64
	}{
		{1, 0, 192000}, {2, 0, 192000}, {2, 1_000_000, 192000},
		{6, 0, 640000}, {6, 8_000_000, 640000}, {6, 40_000_000, 640000},
		{6, 7_999_999, 384000}, {6, 3_000_000, 384000},
		{8, 0, 853333}, {8, 3_000_000, 512000},
	} {
		if got := AACBitrateFor(c.channels, c.limit); got != c.want {
			t.Errorf("AACBitrateFor(%d, %d) = %d, want %d", c.channels, c.limit, got, c.want)
		}
	}
	if AACBitrate(6) != AACBitrateFor(6, 0) {
		t.Error("AACBitrate is not the no-limit case")
	}
}
