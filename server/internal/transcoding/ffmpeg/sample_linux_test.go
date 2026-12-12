package ffmpeg

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

// The media service reads the self-tests' samples under another account.
func TestSamplesAreReadableByTheMediaService(t *testing.T) {
	old := syscall.Umask(0o077)
	defer syscall.Umask(old)
	dir := t.TempDir()
	if err := writeSample(dir, "av1.mkv", av1Sample); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "av1.mkv"))
	if err != nil || info.Mode().Perm() != 0o644 || info.Size() != int64(len(av1Sample)) {
		t.Fatalf("%v %v", info, err)
	}
}
