package playback

import (
	"strings"
	"testing"
	"time"
)

func TestShiftCues(t *testing.T) {
	in := "WEBVTT\n\nNOTE gardé\n\n00:10.000 --> 00:20.000\navant\n\nid-2\n00:25.000 --> 00:35.000 line:0 align:start\npendant --> avec une flèche\n\n01:00:30.500 --> 01:00:31.000\naprès\n\n"
	got := string(shiftCues([]byte(in), 30*time.Second))
	want := "WEBVTT\n\nNOTE gardé\n\nid-2\n00:00:00.000 --> 00:00:05.000 line:0 align:start\npendant --> avec une flèche\n\n01:00:00.500 --> 01:00:01.000\naprès\n\n"
	if got != want {
		t.Fatalf("got:\n%q\nwant:\n%q", got, want)
	}
	if s := string(shiftCues([]byte(in), 0)); s != in {
		t.Fatalf("no offset changed the file: %q", s)
	}
	// Past the last cue: an empty but valid file.
	if s := string(shiftCues([]byte(in), 5*time.Hour)); !strings.HasPrefix(s, "WEBVTT\n\n") || strings.Contains(s, "après") {
		t.Fatalf("past the end: %q", s)
	}
}

func TestShiftCuesDropsWhatItCannotRead(t *testing.T) {
	for _, line := range []string{"00:10 --> 00:20.000", "x --> y", "00:10.000 -->", "-1:00.000 --> 00:20.000", "00:10.0000 --> 00:20.000", "1:2:3:4.000 --> 00:20.000"} {
		got := string(shiftCues([]byte("WEBVTT\n\n"+line+"\ntexte\n\n"), time.Second))
		if strings.Contains(got, "texte") {
			t.Errorf("%q kept: %q", line, got)
		}
	}
}

func FuzzShiftCues(f *testing.F) {
	f.Add("WEBVTT\n\n00:10.000 --> 00:20.000\nun\n\n", int64(1000))
	f.Add("-->\n-->\n\n\n", int64(1))
	f.Fuzz(func(t *testing.T, in string, ms int64) {
		_ = shiftCues([]byte(in), time.Duration(ms)*time.Millisecond)
	})
}
