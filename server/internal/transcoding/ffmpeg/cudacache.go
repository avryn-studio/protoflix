package ffmpeg

import (
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"protoflix/server/internal/platform/mediaexec"
)

// The CUDA filters of ProtoFlix's FFmpeg (scale_cuda) are built as PTX, which
// the Nvidia driver compiles for the card the first time a process loads them,
// then keeps in a cache under $HOME/.nv/ComputeCache. An engine's home is the
// folder of its run, new each time: every playback compiled again, 4.4 s before
// the first picture on an RTX 3050 laptop, against 0.6 s with the cache filled
// (engine/ffmpeg/README.md, the hybrid laptop). The driver uses no cache it
// cannot write to: a cache shared read-only is ignored.
//
// So the server fills one cache itself, once, from a synthetic picture, and each
// run on the card gets a copy of it in its own folder: what a hostile file makes
// an engine write there reaches no other run.

// cudaCache is the folder of the cache filled by warmCUDACache, nil before.
var (
	cudaCache  atomic.Pointer[string]
	cudaWarmed sync.Once
)

// cudaCacheDir is where a run's copy goes, under its folder (its $HOME when
// confined, and CUDA_CACHE_PATH otherwise).
const cudaCacheDir = ".nv/ComputeCache"

// warmCUDACache compiles the CUDA filters into a cache of its own. Not
// confined, on purpose: FFmpeg reads no file, only a picture it draws, and the
// cache is then only copied. About 6 s on the RTX 3050, in the background.
func (e Engine) warmCUDACache() {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	dir, err := os.MkdirTemp("", "protoflix-cuda-")
	if err != nil {
		return
	}
	run := func(vf string) error {
		cmd := exec.CommandContext(ctx, e.Path, "-nostdin", "-hide_banner", "-loglevel", "error",
			"-init_hw_device", "cuda=cu", "-filter_hw_device", "cu", "-f", "lavfi", "-i", "color=s=64x64", "-frames:v", "1",
			"-vf", vf, "-f", "null", "-")
		cmd.Env = []string{"CUDA_CACHE_PATH=" + dir}
		return cmd.Run()
	}
	if run("format=nv12,hwupload,scale_cuda=32:32:format=nv12") != nil {
		_ = os.RemoveAll(dir)
		return
	}
	// The tone filter's module too, where this FFmpeg has it.
	_ = run("format=p010le,hwupload,scale_cuda=32:32:format=p010le,tonemap_protoflix_cuda=dynamic=1")
	// And picture subtitles drawn on the card (cardburn.go), in the shape they
	// run: the driver keeps scale_cuda once per pixel format and scaler, and
	// the overlay apart. Without it, the first picture of a playback with PGS
	// came after 7 s instead of 0.5 s (RTX 3050, 2026-12-10).
	_ = run("format=yuv420p,hwupload,scale_cuda=32:32:format=yuv420p:interp_algo=lanczos,split[a][b];[a][b]overlay_cuda")
	if old := cudaCache.Swap(&dir); old != nil {
		_ = os.RemoveAll(*old)
	}
}

// seedCUDACache copies the filled cache into a run's folder, and gives the
// variable that points the driver to it. Nothing before the cache is filled.
// Writable by all only for the media service's account (copyCache).
func seedCUDACache(runDir string) []string {
	src := cudaCache.Load()
	if src == nil {
		return nil
	}
	dst := filepath.Join(runDir, cudaCacheDir)
	if err := copyCache(*src, runDir, cudaCacheDir, mediaexec.Service() != ""); err != nil {
		_ = os.RemoveAll(filepath.Join(runDir, ".nv"))
		return nil
	}
	// The home of a confined engine is its folder: the default place. The others
	// get no home at all (environment), hence the variable.
	return []string{"CUDA_CACHE_PATH=" + dst}
}

// copyCache copies the cache folder src to rel under the folder dst. Folders
// and regular files only, never through a link: what an engine left in its
// cache (a link to protoflix.db, say) is neither read by the server nor handed
// to the next run. Both ends are opened as roots, so that a link planted on
// the way, in a run's folder a previous engine wrote to, leads nowhere outside.
//
// shared makes the copy writable by all, for the media service's account,
// which runs the engine (mediaexec.Service): its only way there is the run's
// folder, by descriptor, the folders above staying closed. Otherwise the copy
// is the account's alone (audit V1, zone 12.1).
func copyCache(src, dst, rel string, shared bool) error {
	dirMode, fileMode := fs.FileMode(0o700), fs.FileMode(0o600)
	if shared {
		dirMode, fileMode = 0o777, 0o666
	}
	if info, err := os.Lstat(src); err != nil {
		return err
	} else if !info.IsDir() {
		return fmt.Errorf("%s is not a folder", src)
	}
	from, err := os.OpenRoot(src)
	if err != nil {
		return err
	}
	defer from.Close()
	to, err := os.OpenRoot(dst)
	if err != nil {
		return err
	}
	defer to.Close()
	if err := to.MkdirAll(rel, dirMode); err != nil {
		return err
	}
	// Every folder of rel, the umask aside: Mesa writes in .cache/mesa_shader_cache.
	for p := filepath.Clean(rel); p != "." && p != string(filepath.Separator); p = filepath.Dir(p) {
		if err := to.Chmod(p, dirMode); err != nil {
			return err
		}
	}
	return fs.WalkDir(from.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		target := filepath.Join(rel, filepath.FromSlash(path))
		switch {
		case d.IsDir():
			if err := to.MkdirAll(target, dirMode); err != nil {
				return err
			}
			return to.Chmod(target, dirMode)
		case d.Type().IsRegular():
			return copyCacheFile(from, filepath.FromSlash(path), to, target, fileMode)
		}
		return nil // a link, a pipe: left out
	})
}

func copyCacheFile(from *os.Root, name string, to *os.Root, target string, mode fs.FileMode) error {
	in, err := from.Open(name)
	if err != nil {
		return err
	}
	defer in.Close()
	if info, err := in.Stat(); err != nil || !info.Mode().IsRegular() {
		return err // replaced meanwhile by something else than a file: left out
	}
	out, err := to.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	if err := out.Chmod(mode); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}
