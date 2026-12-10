package scanner

import (
	"testing"
	"time"
)

func TestWithinQuota(t *testing.T) {
	at := func(m int) time.Time { return time.Date(2026, 12, 10, 12, m, 0, 0, time.UTC) }
	known := []Known{{RelPath: "envoye.mkv", Size: 40}}
	seen := []Seen{
		{RelPath: "envoye.mkv", Size: 40, MTime: at(0)},
		{RelPath: "main-1.mkv", Size: 30, MTime: at(1)},
		{RelPath: "main-2.mkv", Size: 30, MTime: at(2)},
	}
	names := func(s []Seen) (out []string) {
		for _, x := range s {
			out = append(out, x.RelPath)
		}
		return out
	}
	// Within the quota: everything.
	if k, r := WithinQuota(100, 100, known, seen); len(k) != 3 || r != nil {
		t.Fatalf("within: %v %v", names(k), names(r))
	}
	// 10 over: the latest new file goes, the older one stays.
	if k, r := WithinQuota(90, 100, known, seen); len(k) != 2 || len(r) != 1 || r[0].RelPath != "main-2.mkv" {
		t.Fatalf("over: %v %v", names(k), names(r))
	}
	// No space at all (quota 0): every new file is refused, what is indexed stays.
	if k, r := WithinQuota(0, 100, known, seen); len(k) != 1 || k[0].RelPath != "envoye.mkv" || len(r) != 2 {
		t.Fatalf("none: %v %v", names(k), names(r))
	}
}
