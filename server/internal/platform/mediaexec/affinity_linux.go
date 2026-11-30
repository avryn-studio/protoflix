//go:build linux

package mediaexec

import (
	"os/exec"
	"runtime"
	"sync"

	"golang.org/x/sys/unix"
)

// FastCPUs: this machine's processors without its slowest cores (fastCPUs),
// nil when it has no such cores.
var FastCPUs = sync.OnceValue(func() []int { return fastCPUs("/sys/devices/system/cpu") })

// StartOn starts cmd with its threads kept on cpus (nil: anywhere). The mask
// is set on this thread just for the fork: the child takes it, through the
// launcher and its exec, before the engine's first thread, so no thread is
// left out. The media service gives its engine its caller's mask
// (callerCPUs), so the same holds through it. Go makes its own threads from a
// thread of its own while one is locked, so none of the server's takes it.
// The thread is given back unlocked whatever happens: an engine started with
// Pdeathsig dies with the thread that started it.
func StartOn(cmd *exec.Cmd, cpus []int) error {
	if len(cpus) == 0 {
		return cmd.Start()
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	var old, set unix.CPUSet
	if unix.SchedGetaffinity(0, &old) != nil {
		return cmd.Start()
	}
	for _, c := range cpus {
		if old.IsSet(c) {
			set.Set(c)
		}
	}
	if set.Count() == 0 || set == old || unix.SchedSetaffinity(0, &set) != nil {
		return cmd.Start()
	}
	err := cmd.Start()
	_ = unix.SchedSetaffinity(0, &old)
	return err
}

// callerCPUs: the processors the media service's caller is kept on, when
// they are fewer than the service's own; nil otherwise.
func callerCPUs(pid int) []int {
	var mine, theirs unix.CPUSet
	if unix.SchedGetaffinity(0, &mine) != nil || unix.SchedGetaffinity(pid, &theirs) != nil || theirs == mine {
		return nil
	}
	var cpus []int
	for c := 0; c < 1024; c++ { // CPU_SETSIZE
		if mine.IsSet(c) && theirs.IsSet(c) {
			cpus = append(cpus, c)
		}
	}
	return cpus
}
