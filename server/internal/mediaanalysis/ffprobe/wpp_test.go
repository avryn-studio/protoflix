package ffprobe

import (
	"encoding/json"
	"strings"
	"testing"
)

// Codec data of real films, as ffprobe 9.1 dumps it
// ("-show_entries stream=extradata -show_data").
const (
	// x265, WPP: Forrest (HDR10), Heart (SDR).
	dumpForrest = "\n00000000: 0102 2000 0000 9000 0000 0000 96f0 00fc  .. .............\n00000010: fdfa fa00 000f 0320 0001 0019 4001 0c01  ....... ....@...\n00000020: ffff 0220 0000 0300 9000 0003 0000 0300  ... ............\n00000030: 9695 8a02 4021 0001 002e 4201 0102 2000  ....@!....B... .\n00000040: 0003 0090 0000 0300 0003 0096 a001 e020  ............... \n00000050: 0649 f6d9 6562 a493 2b9a 8488 04db 0800  .I..eb..+.......\n00000060: 001f 4800 02ee 0040 2200 0100 0844 01c1  ..H....@\"....D..\n00000070: 7abe 71b2 40                             z.q.@\n"
	dumpHeart   = "\n00000000: 0101 6000 0000 9000 0000 0000 01f0 00fc  ..`.............\n00000010: fcf8 f800 0003 0320 0001 0018 4001 0c01  ....... ....@...\n00000020: ffff 0160 0000 0300 9000 0003 0000 0300  ...`............\n00000030: 9695 9809 2100 0100 2c42 0101 0160 0000  ....!...,B...`..\n00000040: 0300 9000 0003 0000 0300 96a0 01e0 2006  .............. .\n00000050: 4165 959a 4930 bc05 a808 0808 2000 007d  Ae..I0...... ..}\n00000060: 2000 0bb8 0122 0001 0007 4401 c172 b662   ....\"....D..r.b\n00000070: 40                                       @\n"
	// Without WPP: L'Odyssée in HDR10 (IMAX).
	dumpOdyssee = "\n00000000: 0102 2000 0000 9000 0000 0000 96f0 00fc  .. .............\n00000010: fdfa fa00 000f 0320 0001 0018 4001 0c01  ....... ....@...\n00000020: ffff 0220 0000 0300 9000 0003 0000 0300  ... ............\n00000030: 9697 0240 2100 0100 3f42 0101 0220 0000  ...@!...?B... ..\n00000040: 0300 9000 0003 0000 0300 96a0 01e0 2002  .............. .\n00000050: 207c 4b65 974a 4211 9175 4301 6a12 2012   |Ke.JB..uC.j. .\n00000060: 0800 001f 4800 02ee 0300 2ef2 8800 0131  ....H..........1\n00000070: 2d00 0003 02fa f082 2200 0100 0744 01c0  -.......\"....D..\n00000080: f3c0 cc90                                ....\n"
)

func probeJSON(t *testing.T, dump string) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{"streams": []map[string]string{{"extradata": dump}}})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestWPPOfProbe(t *testing.T) {
	for _, c := range []struct {
		name string
		dump string
		want bool
	}{
		{"forrest", dumpForrest, true},
		{"heart", dumpHeart, true},
		{"odyssee", dumpOdyssee, false},
		{"empty", "", false},
		{"not hex", "\n00000000: zz12  ..\n", false},
	} {
		if got := wppOfProbe(probeJSON(t, c.dump)); got != c.want {
			t.Errorf("%s: WPP %v, want %v", c.name, got, c.want)
		}
	}
	if wppOfProbe([]byte(`{"streams":[]}`)) || wppOfProbe([]byte("not json")) {
		t.Error("no stream must read as no WPP")
	}
}

func TestHEVCWPPAnnexBAndTruncated(t *testing.T) {
	// Forrest's PPS alone, as Annex B units (one 4-byte, one 3-byte start code).
	pps := []byte{0x44, 0x01, 0xc1, 0x7a, 0xbe, 0x71, 0xb2, 0x40}
	annexB := append([]byte{0, 0, 0, 1, 0x40, 0x01, 0x0c}, append([]byte{0, 0, 1}, pps...)...)
	if !hevcWPP(annexB) {
		t.Error("Annex B PPS with WPP not found")
	}
	// Cut before entropy_coding_sync: unknown, so no WPP.
	if hevcWPP(append([]byte{0, 0, 1}, pps[:5]...)) {
		t.Error("a truncated PPS must not read as WPP")
	}
	// An hvcC record cut in the middle of its arrays.
	full, _ := unhexdump(dumpForrest)
	for n := 0; n < len(full)-1; n++ {
		if hevcWPP(full[:n]) {
			t.Fatalf("hvcC cut at %d bytes read as WPP", n)
		}
	}
}

func TestUnescape(t *testing.T) {
	got := unescape([]byte{0, 0, 3, 1, 0, 0, 3, 0, 5})
	want := []byte{0, 0, 1, 0, 0, 0, 5}
	if string(got) != string(want) {
		t.Errorf("unescape: % x, want % x", got, want)
	}
	if !strings.Contains(dumpForrest, "0844 01c1") {
		t.Fatal("fixture changed")
	}
}
