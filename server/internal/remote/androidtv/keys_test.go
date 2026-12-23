package androidtv

import "testing"

// The codes are Android's own (KeyEvent): a wrong one would press another key of the TV.
func TestTheVolumeKeysAreAndroids(t *testing.T) {
	for name, code := range map[string]int{"volume_up": 24, "volume_down": 25, "mute": 164, "ok": 23, "home": 3} {
		if Keys[name] != code {
			t.Errorf("%s = %d, want %d", name, Keys[name], code)
		}
	}
}
