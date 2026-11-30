package playback

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"
)

func TestConvertSRT(t *testing.T) {
	in := "\xEF\xBB\xBF1\r\n00:00:01,000 --> 00:00:02,500\r\nDéjà <i>vu</i>\r\nà Noël\r\n\r\n" +
		"2\n00:00:03,5 --> 00:00:04,000 X1:10 X2:20\n<font color=\"#fff\">Couleur</font> {\\an8}haut\n\n" +
		"3\n00:00:05,000 --> 00:00:06,000\n<script>alert(1)</script> a < b & c --> d &amp; e\n\n" +
		"sans numéro\n00:00:07,000 --> 00:00:08,000\ncollé\n4\n00:00:09,000 --> 00:00:10,000\nsuivant\n\n" +
		"00:00:12,000 --> 00:00:11,000\nà l'envers\n\n" +
		"00:00:13,000 --> 00:00:14,000\n\n" +
		"01:40:00,000 --> 01:40:01,000\nloin\n"
	want := "WEBVTT\n\n" +
		"00:00:01.000 --> 00:00:02.500\nDéjà <i>vu</i>\nà Noël\n\n" +
		"00:00:03.500 --> 00:00:04.000\nCouleur haut\n\n" +
		"00:00:05.000 --> 00:00:06.000\nalert(1) a &lt; b &amp; c --&gt; d &amp; e\n\n" +
		"00:00:07.000 --> 00:00:08.000\ncollé\n\n" +
		"00:00:09.000 --> 00:00:10.000\nsuivant\n\n" +
		"01:40:00.000 --> 01:40:01.000\nloin\n\n"
	if got := string(convertSubtitle("subrip", []byte(in))); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestDecodeSubtitle(t *testing.T) {
	cue := func(s string) string { return "1\n00:00:01,000 --> 00:00:02,000\n" + s + "\n" }
	want := "WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nDéjà vu – Noël œuvre\n\n"
	utf16le := []byte{0xFF, 0xFE}
	utf16be := []byte{0xFE, 0xFF}
	for _, r := range cue("Déjà vu – Noël œuvre") {
		utf16le = append(utf16le, byte(r), byte(r>>8))
		utf16be = append(utf16be, byte(r>>8), byte(r))
	}
	for name, in := range map[string][]byte{
		"utf-8":        []byte(cue("Déjà vu – Noël œuvre")),
		"windows-1252": []byte(cue("D\xE9j\xE0 vu \x96 No\xEBl \x9Cuvre")),
		"utf-16 le":    utf16le,
		"utf-16 be":    utf16be,
	} {
		if got := string(convertSubtitle("subrip", in)); got != want {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestConvertASS(t *testing.T) {
	in := "[Script Info]\nTitle: Dialogue: 0,0:00:01.00,0:00:02.00,x,,0,0,0,,pas ici\n\n[V4+ Styles]\nStyle: Default,Arial\n\n[Events]\n" +
		"Format: Layer, Start, End, Style, Name, MarginL, MarginR, MarginV, Effect, Text\n" +
		"Dialogue: 0,0:00:05.00,0:00:06.50,Default,,0,0,0,,{\\b1}Stylé{\\b0}, avec virgule\\Ndeux\\hlignes\n" +
		"Dialogue: 1,0:00:01.00,0:00:02.00,Default,,0,0,0,,Avant\n" +
		"Comment: 0,0:00:03.00,0:00:04.00,Default,,0,0,0,,note\n" +
		"Dialogue: 0,0:00:07.00,0:00:08.00,Default,,0,0,0,,{\\p1}m 0 0 l 10 10{\\p0}\n" +
		"Dialogue: cassé\n"
	want := "WEBVTT\n\n00:00:01.000 --> 00:00:02.000\nAvant\n\n00:00:05.000 --> 00:00:06.500\nStylé, avec virgule\ndeux lignes\n\n"
	if got := string(convertSubtitle("ass", []byte(in))); got != want {
		t.Fatalf("got:\n%q", got)
	}
}

func TestConvertWebVTTAndEmpty(t *testing.T) {
	if got := string(convertSubtitle("webvtt", []byte("WEBVTT\r\n\r\n00:01.000 --> 00:02.000\r\nun\r\n"))); got != "WEBVTT\n\n00:01.000 --> 00:02.000\nun\n\n" {
		t.Fatalf("vtt: %q", got)
	}
	// A .vtt that is an SRT in disguise; rubbish; nothing.
	if got := string(convertSubtitle("webvtt", []byte("00:00:01,000 --> 00:00:02,000\nun\n"))); !strings.Contains(got, "00:00:01.000 --> 00:00:02.000\nun") {
		t.Fatalf("disguised: %q", got)
	}
	for _, in := range []string{"", "rien à voir", "\x00\x01\x02", "[Events]\nDialogue: 1"} {
		for _, c := range []string{"subrip", "ass"} {
			if got := string(convertSubtitle(c, []byte(in))); got != "WEBVTT\n\n" {
				t.Errorf("%s %q: %q", c, in, got)
			}
		}
	}
}

func TestConvertedCuesShift(t *testing.T) {
	b := convertSubtitle("subrip", []byte("00:00:40,000 --> 00:00:42,000\nun\n"))
	if got := string(shiftCues(b, 30*time.Second)); !strings.Contains(got, "00:00:10.000 --> 00:00:12.000") {
		t.Fatalf("%q", got)
	}
}

func FuzzConvertSubtitle(f *testing.F) {
	f.Add("00:00:01,000 --> 00:00:02,000\n<i>un</i> {\\an8} & < >\n\n")
	f.Add("[Events]\nFormat: Start, End, Text\nDialogue: 0:00:01.00,0:00:02.00,un\n")
	f.Add("\xFF\xFE\x00")
	f.Fuzz(func(t *testing.T, in string) {
		for _, c := range []string{"subrip", "ass", "webvtt"} {
			out := convertSubtitle(c, []byte(in))
			if !utf8.Valid(out) {
				t.Fatalf("%s: invalid UTF-8 from %q", c, in)
			}
			if c != "webvtt" && strings.Contains(string(out), "<script") {
				t.Fatalf("%s: markup kept: %q", c, out)
			}
			if !strings.HasPrefix(string(out), "WEBVTT") {
				t.Fatalf("%s: no header: %q", c, out)
			}
		}
	})
}
