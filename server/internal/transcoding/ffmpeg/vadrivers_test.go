package ffmpeg

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Our drivers are used only when the FFmpeg beside them carries Intel's.
func TestBundledDrivers(t *testing.T) {
	root := t.TempDir()
	ff := filepath.Join(root, "bin", "ffmpeg")
	if got := bundledDrivers(ff); got != "" {
		t.Errorf("no driver: %q", got)
	}
	dri := filepath.Join(root, "lib", "dri")
	if err := os.MkdirAll(dri, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dri, "iHD_drv_video.so"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := bundledDrivers(ff); got != dri {
		t.Errorf("got %q, want %q", got, dri)
	}
	if got := bundledDrivers("ffmpeg"); got != "" {
		t.Errorf("from the PATH: %q", got)
	}
	useDrivers(dri)
	if env := driversEnv(); len(env) != 2 || !strings.HasPrefix(env[0], "LIBVA_DRIVERS_PATH="+dri+":/usr/lib/x86_64-linux-gnu/dri") || env[1] != "ONEVPL_SEARCH_PATH="+filepath.Dir(dri) {
		t.Errorf("env: %v", env)
	}
	useDrivers("")
	if env := driversEnv(); env != nil {
		t.Errorf("system only: %v", env)
	}
}

// On an Intel card, the Vulkan loader opens Intel's drivers only; elsewhere, all.
func TestUseVulkanDriver(t *testing.T) {
	was := drmVendor
	defer func() { drmVendor = was; vkEnv.Store(nil) }()
	drmVendor = func(string) string { return "0x8086" }
	useVulkanDriver("/dev/dri/renderD128")
	if !slices.Contains(driversEnv(), "VK_LOADER_DRIVERS_SELECT=*intel*") {
		t.Errorf("Intel: %v", driversEnv())
	}
	drmVendor = func(string) string { return "0x1002" }
	useVulkanDriver("/dev/dri/renderD128")
	if slices.ContainsFunc(driversEnv(), func(s string) bool { return strings.HasPrefix(s, "VK_") }) {
		t.Errorf("AMD: %v", driversEnv())
	}
}
