package transcoding

import (
	"testing"
)

func TestAPreviewTileHasASaneHeight(t *testing.T) {
	l := layoutOf(PreviewSource{Width: 2, Height: 8192, DurationMs: 60000})
	if l.TileHeight > previewMaxTileHeight {
		t.Fatalf("tile height %d", l.TileHeight)
	}
}

func TestSessionFolderMatchesASessionID(t *testing.T) {
	for _, bad := range []string{"protoflix.db", "protoflix.key", "backups", "..", "cache"} {
		if sessionFolder.MatchString(bad) {
			t.Errorf("%q would be wiped", bad)
		}
	}
}
