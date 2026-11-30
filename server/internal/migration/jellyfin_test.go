package migration

import "testing"

// Jellyfin and Emby by their /System/Info/Public alone (review V1, 6.8).
func TestProductOfThePublicInformation(t *testing.T) {
	for _, c := range []struct {
		info jfPublicInfo
		want SourceKind
	}{
		// The Pixel's Jellyfin, 2026-11-29.
		{jfPublicInfo{ID: "5eab5a34", Version: "12.2.0", ProductName: "Jellyfin Server"}, Jellyfin},
		{jfPublicInfo{ID: "5eab5a34", Version: "10.11.2", ProductName: "Jellyfin Server"}, Jellyfin},
		// Emby 4.x: no ProductName.
		{jfPublicInfo{ID: "a1b2", Version: "4.10.2.0"}, Emby},
		{jfPublicInfo{ID: "a1b2", Version: "4.8.11.0"}, Emby},
		{jfPublicInfo{ID: "a1b2", Version: "4.9.0.0", ProductName: "Emby Server"}, Emby},
		// Not enough to say: the keyed requests decide.
		{jfPublicInfo{ID: "a1b2", Version: "10.8.0"}, ""},
		{jfPublicInfo{Version: "4.10.2.0"}, ""},
		{jfPublicInfo{ID: "a1b2", Version: "beta"}, ""},
		{jfPublicInfo{ID: "a1b2", Version: "1.0", ProductName: "Other Server"}, ""},
	} {
		if got := c.info.product(); got != c.want {
			t.Errorf("%+v: %q, want %q", c.info, got, c.want)
		}
	}
}
