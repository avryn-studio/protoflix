package ffmpeg

import (
	"testing"

	"protoflix/server/internal/transcoding"
)

func TestParseSRT(t *testing.T) {
	got := parseSRT("1\r\n00:00:10,040 --> 00:00:11,500\r\nTu vends pas ici.\r\n\r\n" +
		"2\n01:02:03.5 --> 01:02:04,250\n<i>Précédemment dans</i>\nTulsa King\n\n" +
		"not a block\n\n3\n00:00:20,000 --> 00:00:21,000\n")
	want := []transcoding.Cue{
		{StartMs: 10_040, EndMs: 11_500, Text: "Tu vends pas ici."},
		{StartMs: 3_723_500, EndMs: 3_724_250, Text: "<i>Précédemment dans</i>\nTulsa King"},
		{StartMs: 20_000, EndMs: 21_000, Text: ""},
	}
	if len(got) != len(want) {
		t.Fatalf("got %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %+v, want %+v", i, got[i], want[i])
		}
	}
}
