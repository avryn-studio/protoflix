package mediaexec

import (
	"strconv"

	"golang.org/x/sys/unix"
)

// engineLimits are the launcher's options that bound one engine (audit V1,
// zone 12.1), "--mem" and "--fsize":
//
//   - the memory it may write to: half of the machine's. A decoder that runs
//     away fails to allocate, alone, before the kernel has to pick whom to
//     kill. Not with CUDA, whose driver maps large private areas of its own.
//   - the size of any file it writes: nine tenths of the room left where it
//     writes, so that one output never takes the disk's last space, where
//     protoflix.db often lies. An offline copy, the largest, may be as big
//     as its source, hence no fixed value.
//
// No limit of processor time: no single value fits a probe of a second and a
// channel watched all day. Each caller bounds its engine's run instead.
func engineLimits(data string, cuda bool) []string {
	var out []string
	var si unix.Sysinfo_t
	if !cuda && unix.Sysinfo(&si) == nil {
		total := uint64(si.Totalram) * uint64(si.Unit) >> 20
		out = append(out, "--mem", strconv.FormatUint(max(total/2, minEngineMemoryMiB), 10))
	}
	var st unix.Statfs_t
	if unix.Statfs(data, &st) == nil {
		free := st.Bavail * uint64(st.Bsize) >> 20
		out = append(out, "--fsize", strconv.FormatUint(max(free/10*9, minEngineFileMiB), 10))
	}
	return out
}

// Floors, for small machines and full disks: below them an engine could not
// even play.
const (
	minEngineMemoryMiB = 1024
	minEngineFileMiB   = 256
)
