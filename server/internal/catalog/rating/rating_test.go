package rating

import "testing"

func TestNormalize(t *testing.T) {
	for in, want := range map[string]int{
		"FR-Tous publics": 0, "U": 0, "G": 0, "TV-G": 0, "FR-12": 12, "-12": 12, "12": 12, "PG-13": 12, "US:PG-13": 12,
		"PG": 10, "FSK 6": 10, "Rated R": 16, "TV-14": 16, "FSK 16": 16, "16": 16, "NC-17": 18, "TV-MA": 18, "18": 18,
	} {
		got := Normalize(in)
		if got == nil || *got != want {
			t.Errorf("Normalize(%q) = %v, want %d", in, got, want)
		}
	}
	for _, in := range []string{"", "NR", "Not Rated", "unknown"} {
		if got := Normalize(in); got != nil {
			t.Errorf("Normalize(%q) = %d, want nil", in, *got)
		}
	}
}
