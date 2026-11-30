package app

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// A DNS label holds 63 bytes: a long name of accented letters is cut between two of them.
func TestDNSLabel(t *testing.T) {
	long := strings.Repeat("é", 60)
	got := dnsLabel(long)
	if len(got) > 63 || !utf8.ValidString(got) || !strings.HasPrefix(long, got) {
		t.Fatalf("%q (%d bytes)", got, len(got))
	}
	if dnsLabel("Salon") != "Salon" {
		t.Fatal("a short name changed")
	}
}
