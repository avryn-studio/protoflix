package mediaexec

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

// fastCPUs lists the processors under sysDir (/sys/devices/system/cpu)
// without the slowest ones, when those are at most half as fast as the
// fastest, by Linux's cpu_capacity: the rule of our FFmpeg's patch 0032 for
// the AAC encoder's threads. On the Pixel 6 (four A55 at 160, two A76 at 498,
// two X1 at 1024) it gives 4-7. Nil where the capacities are equal, unknown,
// or close (x86, and hybrid Intel whose E-cores are above half): nothing
// changes there.
func fastCPUs(sysDir string) []int {
	paths, _ := filepath.Glob(filepath.Join(sysDir, "cpu[0-9]*", "cpu_capacity"))
	caps := map[int]int{}
	lo, hi := 0, 0
	for _, p := range paths {
		n, err := strconv.Atoi(strings.TrimPrefix(filepath.Base(filepath.Dir(p)), "cpu"))
		if err != nil {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return nil
		}
		c, err := strconv.Atoi(strings.TrimSpace(string(b)))
		if err != nil || c <= 0 {
			return nil
		}
		caps[n] = c
		if lo == 0 || c < lo {
			lo = c
		}
		hi = max(hi, c)
	}
	if hi == 0 || 2*lo > hi {
		return nil
	}
	var fast []int
	for n, c := range caps {
		if c > lo {
			fast = append(fast, n)
		}
	}
	slices.Sort(fast)
	return fast
}
