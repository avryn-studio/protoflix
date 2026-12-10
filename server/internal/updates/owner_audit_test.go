//go:build unix

package updates

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// The server's folder is given to the image's account, and nothing a link
// points to outside of it (audit V1, 10.2). Root only: run in a container.
func TestTheFolderGoesToTheImagesAccount(t *testing.T) {
	if os.Geteuid() != 0 {
		t.Skip("root only")
	}
	base := t.TempDir()
	data := filepath.Join(base, "data")
	outside := filepath.Join(base, "outside")
	for _, d := range []string{data, filepath.Join(data, "cache", "art"), outside} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{filepath.Join(data, "protoflix.db"), filepath.Join(data, "cache", "art", "a.jpg"), filepath.Join(outside, "secret")} {
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(outside, "secret"), filepath.Join(data, "planted")); err != nil {
		t.Fatal(err)
	}
	// A group given on purpose stays.
	grouped := filepath.Join(data, "grouped")
	if err := os.WriteFile(grouped, nil, 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chown(grouped, 0, 44); err != nil {
		t.Fatal(err)
	}

	n, err := giveTree(data, 960, 960)
	if err != nil {
		t.Fatal(err)
	}
	if n != 7 {
		t.Fatalf("%d entries given, want 7", n)
	}
	owner := func(p string) (int, int) {
		st, err := os.Lstat(p)
		if err != nil {
			t.Fatal(err)
		}
		u, g, _ := statOwner(st)
		return u, g
	}
	for _, p := range []string{data, filepath.Join(data, "cache", "art", "a.jpg"), filepath.Join(data, "planted")} {
		if u, g := owner(p); u != 960 || g != 960 {
			t.Fatalf("%s: %d:%d", p, u, g)
		}
	}
	if u, g := owner(grouped); u != 960 || g != 44 {
		t.Fatalf("group given on purpose: %d:%d", u, g)
	}
	if u, _ := owner(filepath.Join(outside, "secret")); u != 0 {
		t.Fatalf("the link led out: the file outside is now %d's", u)
	}
	// Given back, as on a failed update.
	if _, err := giveTree(data, 0, 0); err != nil {
		t.Fatal(err)
	}
	if u, g := owner(filepath.Join(data, "protoflix.db")); u != 0 || g != 0 {
		t.Fatalf("given back: %d:%d", u, g)
	}
	if n, _ := giveTree(data, 0, 0); n != 0 {
		t.Fatalf("%d entries given again", n)
	}
}

func TestImageAccount(t *testing.T) {
	for raw, want := range map[string][2]int{
		`{"User":"960:960"}`:       {960, 960},
		`{"User":"960"}`:           {960, 960},
		`{"User":"961:44"}`:        {961, 44},
		`{"User":"protoflix"}`:     {0, 0},
		`{"User":""}`:              {0, 0},
		`{"User":"0:0"}`:           {0, 0},
		`{"User":"960:protoflix"}`: {0, 0},
	} {
		u, g, ok := imageAccount(json.RawMessage(raw))
		if ok != (want[0] != 0) || u != want[0] || g != want[1] {
			t.Errorf("%s: %d:%d %v", raw, u, g, ok)
		}
	}
}
