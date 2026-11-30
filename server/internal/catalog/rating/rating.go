// Package rating maps age certifications (French CSA and CNC, US MPA and
// TV, German FSK) to the minimum ages used by account limits: 0 (all
// audiences), 10, 12, 16, 18. Shared by NFO reading and metadata providers.
package rating

import (
	"regexp"
	"strconv"
	"strings"
)

var ratingPrefix = regexp.MustCompile(`(?i)^(rated\s+|[a-z]{2}\s*[-:]\s*)`)

// Normalize maps a certification as found in NFO files (French CSA
// and CNC, US MPA and TV, German FSK) to a minimum age. nil: unknown.
// Ages between two steps round up (FSK 6 → 10, TV-14 → 16), except PG-13,
// mapped to 12 as French distributors usually do.
func Normalize(s string) *int {
	r := strings.ToLower(strings.TrimSpace(s))
	if r == "" {
		return nil
	}
	if ratingPrefix.MatchString(r) && !strings.HasPrefix(r, "tv-") && !strings.HasPrefix(r, "pg-") && !strings.HasPrefix(r, "nc-") {
		r = strings.TrimSpace(ratingPrefix.ReplaceAllString(r, ""))
	}
	r = strings.TrimPrefix(strings.TrimPrefix(r, "fsk"), "ab ")
	r = strings.TrimSpace(strings.TrimPrefix(r, "-"))
	age := -1
	switch r {
	case "tous publics", "tout public", "tp", "u", "g", "all", "tv-y", "tv-y7", "tv-g", "0", "e":
		age = 0
	case "pg", "tv-pg", "10", "6":
		age = 10
	case "pg-13", "12":
		age = 12
	case "r", "tv-14", "14", "15", "16":
		age = 16
	case "nc-17", "tv-ma", "x", "17", "18":
		age = 18
	default:
		if n, err := strconv.Atoi(r); err == nil {
			switch {
			case n <= 0:
				age = 0
			case n <= 10:
				age = 10
			case n <= 12:
				age = 12
			case n <= 16:
				age = 16
			case n <= 21:
				age = 18
			}
		}
	}
	if age < 0 {
		return nil
	}
	return &age
}
