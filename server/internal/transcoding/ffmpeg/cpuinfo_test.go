package ffmpeg

import (
	"fmt"
	"strings"
	"testing"
)

// cpuinfo builds a /proc/cpuinfo of so many cores, each with so many threads.
func cpuinfo(vendor string, cores, threads int) string {
	var b strings.Builder
	n := 0
	for c := range cores {
		for range threads {
			fmt.Fprintf(&b, "processor\t: %d\nvendor_id\t: %s\nphysical id\t: 0\ncore id\t\t: %d\n\n", n, vendor, c)
			n++
		}
	}
	return b.String()
}

func TestParseCPUInfo(t *testing.T) {
	for _, c := range []struct {
		vendor         string
		cores, threads int
		intel          bool
	}{
		{"GenuineIntel", 6, 2, true}, // Xeon E-2386G
		{"GenuineIntel", 4, 1, true}, // N100
		{"AuthenticAMD", 6, 2, false},
	} {
		intel, cores := parseCPUInfo(cpuinfo(c.vendor, c.cores, c.threads))
		if intel != c.intel || cores != c.cores {
			t.Errorf("%s %dx%d: intel=%v cores=%d", c.vendor, c.cores, c.threads, intel, cores)
		}
	}
	// An ARM cpuinfo has no core id: unknown, every logical processor then.
	if intel, cores := parseCPUInfo("processor\t: 0\nBogoMIPS\t: 48.00\n\nprocessor\t: 1\n"); intel || cores != 0 {
		t.Errorf("arm: %v %d", intel, cores)
	}
}
