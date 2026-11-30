//go:build unix

package mediaexec

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

// Only the codecs' nodes reach an engine, with the media controllers of the
// same hardware: not a webcam, nor its controller.
func TestOnlyCodecNodes(t *testing.T) {
	sys := t.TempDir()
	node := func(class, name, hw string) {
		t.Helper()
		dir := filepath.Join(sys, "class", class, name)
		target := filepath.Join(sys, "devices", hw)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(target, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, filepath.Join(dir, "device")); err != nil {
			t.Fatal(err)
		}
	}
	node("video4linux", "video0", "usb/webcam")
	node("media", "media0", "usb/webcam")
	node("video4linux", "video1", "platform/rkvdec")
	node("media", "media1", "platform/rkvdec")
	node("video4linux", "video6", "platform/mfc")
	node("video4linux", "video7", "platform/mfc")
	found := []string{"/dev/dri", "/dev/video0", "/dev/video1", "/dev/video6", "/dev/video7", "/dev/media0", "/dev/media1", "/dev/g2d"}
	m2m := func(p string) bool { return p != "/dev/video0" }
	got := videoDevices(found, sys, m2m)
	want := []string{"/dev/video1", "/dev/video6", "/dev/video7", "/dev/dri", "/dev/media1", "/dev/g2d"}
	if !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := videoDevices([]string{"/dev/media0"}, sys, m2m); len(got) != 0 {
		t.Errorf("a controller without a codec: %v", got)
	}
}

// A node that cannot be asked is not a codec.
func TestQueryCapsOfANonDevice(t *testing.T) {
	if isM2M(os.DevNull) || isM2M(filepath.Join(t.TempDir(), "absent")) {
		t.Error("taken for a codec")
	}
}
