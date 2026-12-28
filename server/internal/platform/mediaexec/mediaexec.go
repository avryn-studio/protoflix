// Package mediaexec starts the media engines confined (ADR 0028).
//
// FFmpeg and ffprobe read hostile files all day, under the account that owns the
// database and the secrets key. So each goes through the server's own launcher,
// "protoflix module-exec", which applies Landlock and a seccomp filter to itself
// and then becomes the engine: no database, no key, nothing but the folder of its
// job, and no network unless the job is a channel of the box (RTSP). A channel
// from the Internet is fetched by the server and reaches FFmpeg by a pipe.
// Windows does it with a container and a job (container_windows.go).
package mediaexec

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"protoflix/server/internal/platform/buildinfo"
)

// systemPaths are what an engine and its libraries read. Not /proc: through it
// lies the server's memory, and engines do without.
var systemPaths = []string{"/usr", "/lib", "/lib64", "/etc/ld.so.cache", "/etc/ld.so.conf", "/etc/ld.so.conf.d",
	"/etc/fonts", "/etc/ssl", "/etc/ca-certificates", "/etc/resolv.conf", "/etc/hosts", "/etc/nsswitch.conf", "/etc/gai.conf", "/etc/localtime",
	"/var/cache/fontconfig", "/sys/devices", "/sys/dev", "/sys/class/drm", "/proc/driver/nvidia"}

// devicePatterns are the video hardware of the machines known. Of the V4L2
// nodes, only the codecs and scalers are kept (videoDevices).
var devicePatterns = []string{"/dev/dri", "/dev/dma_heap", "/dev/video*", "/dev/media*", "/dev/g2d", "/dev/fimg2d", "/dev/bigocean",
	"/dev/mali*", "/dev/nvidia*", "/dev/kfd", "/dev/mpp_service", "/dev/rga"}

// daemonDecoder reaches the AV1 block of the Pixel 6 through p6-av1d, a daemon
// with a Unix SEQPACKET socket (patch 0013).
const daemonDecoder = "av1_bigocean"

type config struct {
	launcher string
	// service is the socket of the media service, "" to start engines here.
	service string
	// serviceGID is the group of the service's socket, -1 if open to all.
	serviceGID int
	scratch    string
	readOnly   []string
	devices    []string
	// ownProc: an Nvidia card is here. CUDA needs the engine's own /proc and a
	// socket of its own (sandbox.Policy.OwnProc); without them, a confined
	// engine never used the card (2026-11-23, RTX 3050).
	ownProc bool
}

var current atomic.Pointer[config]

const scratchPrefix = "protoflix-media-"

// Configure confines every engine started from now on. launcher is this
// program. It is only called by the real server: tests run the engines plainly.
func Configure(launcher string) error {
	// Its own: the media service starts from the same program, and /tmp may be shared.
	scratch, err := os.MkdirTemp("", scratchPrefix)
	if err != nil {
		return err
	}
	c := &config{launcher: engineLauncher(launcher), scratch: scratch}
	if err := c.registerEngines(); err != nil {
		_ = os.RemoveAll(scratch)
		return err
	}
	keepScratch(scratch)
	for _, p := range systemPaths {
		if _, err := os.Stat(p); err == nil {
			c.readOnly = append(c.readOnly, p)
		}
	}
	for _, pattern := range devicePatterns {
		found, _ := filepath.Glob(pattern)
		c.devices = append(c.devices, found...)
	}
	c.devices = videoDevices(c.devices, "/sys", isM2M)
	_, err = os.Stat("/dev/nvidiactl")
	c.ownProc = err == nil
	current.Store(c)
	return nil
}

// EngineLauncher is the small program beside the server that launches the engines
// in its place (cmd/protoflix-engine). Every FFmpeg and ffprobe goes through a
// launcher, at each start and each seek: the whole server took 18 ms to get to
// its main on an Intel N100 (the initialisation of its packages), this one 1.5 ms
// (engine/ffmpeg/README.md, 2026-11-30).
const EngineLauncher = "protoflix-engine"

// engineLauncher is EngineLauncher if it is beside self and of the same build,
// otherwise self: one left by another build may not take the same options.
// Its answer to "version" can be imitated by any program, so it must also be
// as safe as self: owned by the same account, writable by no group and no
// other (audit V1, 2026-11-30).
func engineLauncher(self string) string {
	small := filepath.Join(filepath.Dir(self), launcherName)
	info, err := os.Stat(small)
	if err != nil || !info.Mode().IsRegular() {
		return self
	}
	// Windows has no such mode: whoever may write there may write self too.
	if runtime.GOOS != "windows" && (info.Mode().Perm()&0o111 == 0 || info.Mode().Perm()&0o022 != 0) {
		return self
	}
	if mine, err := os.Stat(self); err != nil || !sameOwner(info, mine) {
		return self
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, small, "version").Output()
	want, _ := json.Marshal(buildinfo.Get())
	if err != nil || strings.TrimSpace(string(out)) != string(want) {
		return self
	}
	return small
}

// UseService has the media service, under its own account, start the engines
// that read files or pipes, IPTV channels included. The box's channels (RTSP)
// stay here: their input is the network, which the service does not have.
func UseService(socket string) {
	if c := current.Load(); c != nil {
		n := *c
		n.service = socket
		n.serviceGID = socketGroup(socket)
		current.Store(&n)
	}
}

// Configured says whether engines are confined at all (Configure).
func Configured() bool { return current.Load() != nil }

// Service says which media service is used, "" for none.
func Service() string {
	if c := current.Load(); c != nil {
		return c.service
	}
	return ""
}

// Confine rewrites a command so that it goes through the launcher. Everything
// about the command must be set but its descriptors, which it keeps: its folder
// (cmd.Dir) is the one place it may write. Without a folder it has an empty one.
// network is for the box's TV channels only (RTSP: FFmpeg talks to the box).
// Without Configure it changes nothing.
func Confine(cmd *exec.Cmd, network bool) {
	if c := current.Load(); c != nil {
		c.confine(cmd, network, nil)
	}
}

// confineIn is Confine for the media service, whose engine's folder is a
// descriptor it was given: the launcher gets it as one more inherited
// descriptor and enters it with fchdir. No path of the service's /proc is
// involved, so the service can stay non-dumpable (audit V1, zone 12). It
// reports whether the command now goes through the launcher.
func confineIn(cmd *exec.Cmd, folder *os.File) bool {
	c := current.Load()
	return c != nil && c.confine(cmd, false, folder)
}

func (c *config) confine(cmd *exec.Cmd, network bool, folder *os.File) bool {
	if here, confined := c.confineContainer(cmd, network); here {
		return confined
	}
	program := cmd.Path
	real, err := filepath.EvalSymlinks(program)
	if err != nil {
		return false // the start then fails plainly: the engine is not there
	}
	data := cmd.Dir
	if data == "" {
		data = c.scratch
	}
	if abs, err := filepath.Abs(data); err == nil {
		data = abs
	}
	if c.service != "" && !network && folder == nil {
		// The service's account writes in the job's folder, which it reaches by a
		// descriptor only: the folders above it stay closed to it.
		shareFolder(data, c.serviceGID)
		cmd.Dir = data
		cmd.Args = append([]string{c.launcher, "media-run", "--socket", c.service, "--program", filepath.Base(real), "--"}, cmd.Args[1:]...)
		cmd.Path = c.launcher
		return true
	}
	dataArgs := []string{"--data", data}
	if folder != nil {
		// After stdin, stdout, stderr and the other inherited descriptors.
		cmd.ExtraFiles = append(cmd.ExtraFiles[:len(cmd.ExtraFiles):len(cmd.ExtraFiles)], folder)
		dataArgs = []string{"--data-fd", strconv.Itoa(2 + len(cmd.ExtraFiles))}
		data = fmt.Sprintf("/proc/self/fd/%d", folder.Fd()) // this process's own: for engineLimits
	}
	args := append([]string{c.launcher, "module-exec", "--engine", "--exec-dir", filepath.Dir(real)}, dataArgs...)
	for _, p := range c.readOnly {
		args = append(args, "--ro", p)
	}
	// ProtoFlix's own FFmpeg finds its libraries in ../lib (RUNPATH $ORIGIN/../lib).
	// Outside /usr, in the app folder of a release or under /opt, Landlock would hide
	// them: the engine would not even start.
	if lib := filepath.Join(filepath.Dir(filepath.Dir(real)), "lib"); isDir(lib) {
		args = append(args, "--ro", lib)
	}
	for _, d := range c.devices {
		args = append(args, "--dev", d)
	}
	if network {
		args = append(args, "--net")
	}
	if c.ownProc {
		args = append(args, "--own-proc")
	}
	// Only the conversions that ask for this decoder: the others keep no socket
	// at all. Without it, the daemon answered nobody and AV1 stayed on the
	// processor, 1.3.0 and 1.3.1 (Pixel 6 Pro, 2026-12-12).
	if slices.Contains(cmd.Args[1:], daemonDecoder) {
		args = append(args, "--unix-packets")
	}
	args = append(args, engineLimits(data, c.ownProc)...)
	args = append(append(args, "--", real), cmd.Args[1:]...)
	cmd.Path, cmd.Args = c.launcher, args
	return true
}

// shareFolder opens a job's folder to the media service's account, which
// writes there. To its group when the service's socket is kept to one the
// server belongs to (media-service --group): the folder is then the server's
// and that group's only. Otherwise to every account, to write in but not to
// list: the folders above it are closed anyway (audit V1, zone 12; it was
// 0777).
func shareFolder(dir string, gid int) {
	if gid >= 0 && os.Chown(dir, -1, gid) == nil && os.Chmod(dir, 0o770) == nil {
		return
	}
	_ = os.Chmod(dir, 0o733)
}

// socketGroup is the group a media service's socket is kept to, -1 when any
// local account may reach it.
func socketGroup(socket string) int {
	info, err := os.Stat(socket)
	if err != nil || info.Mode().Perm()&0o007 != 0 {
		return -1
	}
	return fileGroup(info)
}

func isDir(p string) bool {
	info, err := os.Stat(p)
	return err == nil && info.IsDir()
}
