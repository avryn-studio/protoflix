package mediaexec

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

func TestFastCPUs(t *testing.T) {
	tree := func(caps ...string) string {
		dir := t.TempDir()
		for i, c := range caps {
			d := filepath.Join(dir, "cpu"+strconv.Itoa(i))
			if err := os.MkdirAll(d, 0o755); err != nil {
				t.Fatal(err)
			}
			if c != "" {
				if err := os.WriteFile(filepath.Join(d, "cpu_capacity"), []byte(c+"\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
		}
		// Not processors: cpufreq, cpuidle.
		_ = os.MkdirAll(filepath.Join(dir, "cpufreq"), 0o755)
		return dir
	}
	for _, c := range []struct {
		name string
		caps []string
		want []int
	}{
		{"Pixel 6: A55, A76, X1", []string{"160", "160", "160", "160", "498", "498", "1024", "1024"}, []int{4, 5, 6, 7}},
		{"little and big, 4+4", []string{"381", "381", "381", "381", "1024", "1024", "1024", "1024"}, []int{4, 5, 6, 7}},
		{"twelve, sorted as numbers", []string{"1024", "1024", "200", "200", "200", "200", "200", "200", "200", "200", "1024", "1024"}, []int{0, 1, 10, 11}},
		{"all alike", []string{"1024", "1024", "1024", "1024"}, nil},
		{"E-cores above half", []string{"1024", "1024", "600", "600"}, nil},
		{"exactly half", []string{"512", "1024"}, []int{1}},
		{"one unknown", []string{"160", "", "1024"}, []int{2}}, // offline: no file, left out
		{"unreadable value", []string{"160", "x", "1024"}, nil},
		{"none", nil, nil},
	} {
		if got := fastCPUs(tree(c.caps...)); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.name, got, c.want)
		}
	}
	if got := fastCPUs(filepath.Join(t.TempDir(), "absent")); got != nil {
		t.Errorf("no sysfs: %v", got)
	}
}
