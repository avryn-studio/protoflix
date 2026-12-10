package catalog

import "testing"

func TestParseLRC(t *testing.T) {
	l := ParseLRC("\uFEFF[ar:Someone]\n[offset:+500]\n[00:12.30]First line\n[00:05.00][01:00.5]Chorus <00:05.20>again\nno stamp here\n\n[00:20]Last")
	if !l.Synced || l.Source != "lrc" {
		t.Fatalf("not synced: %+v", l)
	}
	want := []struct {
		at   int64
		text string
	}{{4500, "Chorus again"}, {11800, "First line"}, {19500, "Last"}, {60000, "Chorus again"}}
	if len(l.Lines) != len(want) {
		t.Fatalf("lines: %+v", l.Lines)
	}
	for i, w := range want {
		if *l.Lines[i].AtMs != w.at || l.Lines[i].Text != w.text {
			t.Errorf("line %d: %d %q, want %d %q", i, *l.Lines[i].AtMs, l.Lines[i].Text, w.at, w.text)
		}
	}
}

func TestParseLRCWithoutStamps(t *testing.T) {
	l := ParseLRC("[ti:Song]\n\nJust words\nand more\n")
	if l.Synced || len(l.Lines) != 2 || l.Lines[0].Text != "Just words" || l.Lines[0].AtMs != nil {
		t.Fatalf("plain: %+v", l)
	}
}
