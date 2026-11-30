package ffmpeg

import (
	"os"
	"path/filepath"
	"sync/atomic"

	"protoflix/server/internal/platform/mediaexec"
)

// Mesa's Vulkan drivers (Intel's ANV, AMD's RADV) compile the shaders of our
// Vulkan filters the first time a process uses them, then keep them in a cache
// under $HOME/.cache/mesa_shader_cache. A confined engine's home is the folder
// of its run, new each time: every start and every seek through Vulkan compiled
// them again, 55 ms before the first segment on an Intel N100 (4K HDR10 to
// 1080p: 424 ms, against 369 ms with the cache, its copy included;
// engine/ffmpeg/README.md, 2026-11-30). The picture is the same.
//
// Detection runs the very chains of playback, confined in a folder of its own,
// on pictures the card made (vulkanTones, vulkanVAAPITonesTry): the cache they
// fill there is kept, and each run through Vulkan gets a copy of it in its own
// folder, as for CUDA (cudacache.go): what a hostile file makes an engine write
// there reaches no other run.

// mesaCache is the folder of the cache kept from detection, nil before.
var mesaCache atomic.Pointer[string]

// mesaCacheDir is where Mesa looks, under the home of a confined engine.
const mesaCacheDir = ".cache/mesa_shader_cache"

// keepMesaCache keeps the cache detection's engines filled in their folder.
// Unconfined, they have no home there: nothing is kept, and the engines use
// the account's own cache.
func keepMesaCache(dir string) {
	src := filepath.Join(dir, mesaCacheDir)
	if info, err := os.Lstat(src); err != nil || !info.IsDir() {
		return
	}
	kept, err := os.MkdirTemp("", "protoflix-mesa-")
	if err != nil {
		return
	}
	// The account's alone: every run is seeded from it.
	if err := copyCache(src, kept, ".", false); err != nil {
		_ = os.RemoveAll(kept)
		return
	}
	if old := mesaCache.Swap(&kept); old != nil {
		_ = os.RemoveAll(*old)
	}
}

// seedMesaCache copies the kept cache into a run's folder, its home when
// confined. Writable by all only for the media service's account (copyCache).
func seedMesaCache(runDir string) {
	src := mesaCache.Load()
	if src == nil {
		return
	}
	if err := copyCache(*src, runDir, mesaCacheDir, mediaexec.Service() != ""); err != nil {
		_ = os.RemoveAll(filepath.Join(runDir, ".cache"))
	}
}
