package catalog

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

// The same picture asked for by many at once: each can open what it was
// given, on Windows too, and nothing half-written stays behind.
func TestAPictureAskedTogetherOpensForAll(t *testing.T) {
	cache := &ArtworkCache{Dir: t.TempDir()}
	data := make([]byte, 256<<10)
	for round := range 40 {
		base := filepath.Join(cache.Dir, string(rune('a'+round%26))+string(rune('a'+round/26)))
		var wg sync.WaitGroup
		for range 8 {
			wg.Go(func() {
				img, err := cache.put(data, "image/jpeg", base)
				if err != nil {
					t.Errorf("put: %v", err)
					return
				}
				got, err := os.ReadFile(img.Path)
				if err != nil || len(got) != len(data) {
					t.Errorf("read: %d bytes, %v", len(got), err)
				}
			})
		}
		wg.Wait()
	}
	if left, _ := filepath.Glob(filepath.Join(cache.Dir, ".tmp-*")); len(left) != 0 {
		t.Errorf("left behind: %v", left)
	}
}
