package ffmpeg

import (
	_ "embed"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"protoflix/server/internal/platform/mediaexec"
)

// The VA drivers FFmpeg loads (ADR 0054). The FFmpeg ProtoFlix ships carries
// Intel's (lib/dri/iHD_drv_video.so, beside its own libva) on x86-64: libva
// is pointed at that folder first, then at the system's, where AMD's Mesa
// driver is. libva picks a driver by its name: Intel's comes from ours, AMD's
// from the system. Elsewhere, and with a distribution's FFmpeg, nothing is
// set and libva looks where it was built to.

// systemDriverDirs: where the distributions put their VA drivers.
var systemDriverDirs = mediaexec.SystemVADriverDirs

// vaEnv holds FFmpeg's variables for the drivers (LIBVA_DRIVERS_PATH,
// ONEVPL_SEARCH_PATH), all set at once: nil, libva's own (the system's).
var vaEnv atomic.Pointer[[]string]

// bundledDrivers: the drivers folder beside this FFmpeg (bin/../lib/dri), if
// it has Intel's.
func bundledDrivers(ffmpegPath string) string {
	if ffmpegPath == "" || !filepath.IsAbs(ffmpegPath) {
		return ""
	}
	dir := filepath.Join(filepath.Dir(filepath.Dir(ffmpegPath)), "lib", "dri")
	if _, err := os.Stat(filepath.Join(dir, "iHD_drv_video.so")); err != nil {
		return ""
	}
	return dir
}

// useDrivers sets the folders FFmpeg's libva looks in: ours first, then the
// system's; "" leaves libva to its own (the system's).
func useDrivers(bundled string) {
	if bundled == "" {
		vaEnv.Store(nil)
		return
	}
	// QSV's dispatcher finds Intel's runtime (libmfx-gen) beside our libva.
	env := []string{"LIBVA_DRIVERS_PATH=" + strings.Join(append([]string{bundled}, systemDriverDirs...), ":"),
		"ONEVPL_SEARCH_PATH=" + filepath.Dir(bundled)}
	vaEnv.Store(&env)
}

// driversEnv: the variables for FFmpeg's environment, if any.
func driversEnv() []string {
	var env []string
	if p := vaEnv.Load(); p != nil {
		env = append(env, *p...)
	}
	if p := vkEnv.Load(); p != nil {
		env = append(env, *p...)
	}
	return env
}

// vkEnv: the Vulkan loader limited to the card's own drivers, set while
// that card is tried (vaapiOn) and kept with it.
var vkEnv atomic.Pointer[[]string]

// drmVendor reads a render node's PCI vendor ("0x8086"), "" if unknown.
var drmVendor = func(dev string) string {
	b, err := os.ReadFile(filepath.Join("/sys/class/drm", filepath.Base(dev), "device", "vendor"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// useVulkanDriver: on an Intel card, the Vulkan loader opens Intel's drivers
// only (Mesa's ANV, and hasvk for the older ones), not each driver the
// distribution installed (Ubuntu: AMD's, Nouveau, lavapipe and its LLVM,
// Asahi, VirtIO...). The Vulkan device is derived from VAAPI's on this same
// card. On an Intel N100: the device opened 18 ms sooner, 63 MB less of
// resident memory in each FFmpeg that opens Vulkan (2026-11-30,
// engine/ffmpeg/README.md). The tries of vaapiOn run with it: a loader that
// cannot be limited so still leaves VAAPI's chains.
func useVulkanDriver(dev string) {
	if drmVendor(dev) != "0x8086" {
		vkEnv.Store(nil)
		return
	}
	env := []string{"VK_LOADER_DRIVERS_SELECT=*intel*"}
	vkEnv.Store(&env)
}

// av1Sample: 12 pictures of AV1 Main, 10 bits, 320×240 (testsrc2, SVT-AV1),
// for the card's decoder test: the cards decode AV1 but do not encode it.
//
//go:embed samples/av1-main10.mkv
var av1Sample []byte

// Samples for the card's decoder tests, made elsewhere (FFmpeg's mpeg2video,
// libvpx-vp9): cards decode these but seldom encode them. 320×240, a few
// frames each.
var (
	//go:embed samples/mpeg2.mkv
	mpeg2Sample []byte
	//go:embed samples/vp9-p0.mkv
	vp9Sample []byte
	//go:embed samples/vp9-p2.mkv
	vp9p2Sample []byte
)
