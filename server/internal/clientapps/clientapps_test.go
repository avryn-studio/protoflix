package clientapps

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTakenKeepsTheNewestWholeBuild(t *testing.T) {
	dir := t.TempDir()
	put := func(name string, code int64, apk bool) {
		d := filepath.Join(dir, name)
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
		if apk {
			if err := os.WriteFile(filepath.Join(d, TakenAPK), []byte("x"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		if err := WriteMeta(filepath.Join(d, TakenMeta), code, "v"); err != nil {
			t.Fatal(err)
		}
	}
	put("android-tv-3", 3, true)
	put("android-tv-5", 5, true)
	put("android-tv-9", 9, false)      // no file: half a build
	put("android-tv-7", 8, true)       // a folder that lies about its build
	put("android-mobile-20", 20, true) // another app
	put(".take-123", 30, true)         // work in progress
	best, older, err := Taken(dir, "android-tv")
	if err != nil || best.VersionCode != 5 || !best.Taken || len(older) != 1 || filepath.Base(older[0]) != "android-tv-3" {
		t.Fatalf("%+v %v %v", best, older, err)
	}
	if _, _, err := Taken(dir, "nothing"); err != ErrNone {
		t.Fatal(err)
	}
}
