package transcoding

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// PF_FMP4_DIR: a folder of verif_raccords.py (ordre.txt: init, segment,
// end): at each join between parts, where the previous part's last picture
// ends and the next part's first one starts, shown and decoded, as the files
// say (fmp4_read_test.go), and where each part's first segment starts. A
// probe for the laptop's benches, skipped without the variable.
func TestProbeJoins(t *testing.T) {
	dir := os.Getenv("PF_FMP4_DIR")
	if dir == "" {
		t.Skip()
	}
	b, err := os.ReadFile(filepath.Join(dir, "ordre.txt"))
	if err != nil {
		t.Fatal(err)
	}
	type row struct{ init, seg string }
	var rows []row
	for _, l := range strings.Split(string(b), "\n") {
		if f := strings.Fields(l); len(f) >= 2 {
			rows = append(rows, row{f[0], f[1]})
		}
	}
	for i := 0; i < len(rows); i++ {
		if i == 0 || rows[i].init != rows[i-1].init {
			// Where each part starts, against its playlist's place for it.
			if st, err := readSegTimes(filepath.Join(dir, rows[i].init), filepath.Join(dir, rows[i].seg)); err == nil {
				t.Logf("START %s %s shown %.6f decoded %.6f", rows[i].init, rows[i].seg, st.firstPTS.Seconds(), st.firstDTS.Seconds())
			}
		}
		if i == 0 || rows[i].init == rows[i-1].init {
			continue
		}
		prev, err1 := readSegTimes(filepath.Join(dir, rows[i-1].init), filepath.Join(dir, rows[i-1].seg))
		next, err2 := readSegTimes(filepath.Join(dir, rows[i].init), filepath.Join(dir, rows[i].seg))
		if err1 != nil || err2 != nil {
			t.Logf("%s: %v %v", rows[i].init, err1, err2)
			continue
		}
		t.Logf("JOIN %s>%s %s>%s shown %.6f>%.6f (%+.3f s) decoded %.6f>%.6f (%+.3f s)", rows[i-1].init, rows[i].init, rows[i-1].seg, rows[i].seg,
			prev.endPTS.Seconds(), next.firstPTS.Seconds(), (next.firstPTS - prev.endPTS).Seconds(),
			prev.endDTS.Seconds(), next.firstDTS.Seconds(), (next.firstDTS - prev.endDTS).Seconds())
	}
}
