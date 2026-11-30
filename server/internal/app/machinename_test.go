package app

import "testing"

func TestContainerID(t *testing.T) {
	for h, want := range map[string]bool{
		"8d553ef5db71": true,
		"8d553ef5db718d553ef5db718d553ef5db718d553ef5db718d553ef5db71abcd": true,
		"pixel6":       false,
		"salon":        false,
		"8D553EF5DB71": false,
		"8d553ef5db7":  false,
		"deadbeefcafe": true, // a machine so named is taken for a container: it shows as "ProtoFlix"
	} {
		if got := containerID(h); got != want {
			t.Errorf("containerID(%q) = %v", h, got)
		}
	}
}
