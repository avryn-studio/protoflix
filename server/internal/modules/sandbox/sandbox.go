// Package sandbox starts an external module confined (ADR 0024, prototype).
//
// The server runs under one account and cannot switch users, so a module
// shares the owner of protoflix.db. Confinement therefore comes from the
// module's own launcher, "protoflix module-exec", which applies Landlock and a
// seccomp filter to itself and then replaces itself with the module.
//
// Landlock is used when the kernel offers it. Without it the module still starts,
// under the filter and the limits, but it can read and change the account's files:
// Current says so, and the administrator is warned (decision of 2026-11-07).
// A failure of what should work (the filter, a Landlock rule) still stops it.
//
// The media engines go through it too (ADR 0028).
//
// Windows has neither: there the program runs in an AppContainer and a job of
// its own, and a module only once a trial has shown that nothing gets out
// (ADR 0075, probe_windows.go).
package sandbox

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"
)

// ExitUnavailable is the launcher's exit code when it cannot apply what it
// should. Restarting would not help: the module is unavailable, not crashed.
const ExitUnavailable = 78

// Confinement says how well a module would be confined on this machine.
type Confinement struct {
	// Files is true when Landlock keeps the module inside its folders.
	Files bool
	// Reason explains why not, for the administrator and the logs.
	Reason string
}

// ChannelFD is the descriptor on which a module reaches the server. Its only
// way out without network rights: creating a socket is refused, so nothing else
// on the machine, Unix sockets included, can be contacted.
const ChannelFD = 3

// Policy is what one module may touch.
type Policy struct {
	// ExecDir holds the module's program: read and execute, never write.
	ExecDir string
	// DataDir is the module's own data: read and write, never execute.
	DataDir string
	// DataFD, above 0, gives the data folder as an inherited descriptor in place
	// of DataDir: the launcher enters it with fchdir. The media service hands its
	// engines their folder so, since its account cannot reach the folders above
	// it, and no path through /proc/<service>/fd works once the service is not
	// dumpable (audit V1, zone 12).
	DataFD int
	// ReadOnly lists more files or folders to read (resources, certificates).
	ReadOnly []string
	// Network allows sockets (the network.raw capability of ADR 0024).
	Network bool
	// Devices lists hardware to use: read, write and control. Media engines only.
	Devices []string
	// Engine is a media engine rather than a module (ADR 0028): its priority is
	// the server's to set, as someone may be watching, and its output, which the
	// server reads, stays free of warnings.
	Engine bool
	// OwnProc is for an engine on an Nvidia card, whose cuInit fails without
	// two things. Its own /proc/<pid>, to read and write: CUDA names its threads
	// there (opened with O_TRUNC). Its own process only, never the server's: the
	// rule is taken on /proc/self before the engine replaces this program, in the
	// same process. And Unix SEQPACKET sockets: CUDA listens on an abstract one
	// of its own (seccomp_linux.go).
	OwnProc bool
	// UnixPackets allows Unix SEQPACKET sockets, as OwnProc does, and nothing
	// else of it: for an engine that decodes through a local daemon (p6-av1d,
	// the AV1 block of the Pixel 6). D-Bus and the other local services are
	// streams, still refused.
	UnixPackets bool
	// SignalFilter forces the seccomp rule on signals even when Landlock can
	// scope them, to test what kernels before 6.12 get.
	SignalFilter bool
	// LandlockABI, when above 0, uses at most this version of Landlock, to test
	// what older kernels get (Debian 12 has 2, Ubuntu 22.04 has 1).
	LandlockABI int
	// MemoryMiB caps the memory the program may write to (RLIMIT_DATA), in MiB;
	// 0 leaves it unlimited. A program past it fails to allocate, alone.
	MemoryMiB uint64
	// FileMiB caps the size of any file the program writes (RLIMIT_FSIZE), in
	// MiB; 0 leaves it unlimited. Past it, the kernel stops the program.
	FileMiB uint64
	// CPUs caps the processor time, in whole processors; 0 for no cap. Windows
	// only: Linux has the cgroup.
	CPUs float64
	// Handles are inherited files the engine gets as descriptors 3, 4…, by their
	// Windows number. Linux inherits descriptors as they are.
	Handles []uint64
	// Cgroup is the module's own (ModuleCgroup): the launcher moves itself into
	// it before anything else, and fails if it cannot. "" for none.
	Cgroup string
}

// Validate refuses a policy that would open more than it says.
func (p Policy) Validate() error {
	if p.DataFD > 0 && p.DataDir != "" {
		return errors.New("give the data folder by path or by descriptor, not both")
	}
	if !filepath.IsAbs(p.ExecDir) || (p.DataFD <= 0 && !filepath.IsAbs(p.DataDir)) {
		return errors.New("exec and data folders must be absolute paths")
	}
	if p.Cgroup != "" && !strings.HasPrefix(filepath.Clean(p.Cgroup), cgroupRoot+"/") {
		return fmt.Errorf("cgroup %q is not under %s", p.Cgroup, cgroupRoot)
	}
	all := append([]string{p.ExecDir}, p.ReadOnly...)
	if p.DataDir != "" {
		all = append(all, p.DataDir)
	}
	for _, path := range all {
		if !filepath.IsAbs(path) {
			return fmt.Errorf("%q is not an absolute path", path)
		}
		if filepath.Clean(path) == string(filepath.Separator) {
			return errors.New("the root of the file system cannot be granted")
		}
	}
	if p.DataDir != "" && (within(p.ExecDir, p.DataDir) || within(p.DataDir, p.ExecDir)) {
		return errors.New("exec and data folders must not overlap: a module could write what it then runs")
	}
	return nil
}

func within(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	return a == b || strings.HasPrefix(a+string(filepath.Separator), b+string(filepath.Separator))
}

type stringList []string

func (l *stringList) String() string     { return strings.Join(*l, ",") }
func (l *stringList) Set(v string) error { *l = append(*l, v); return nil }

// Main is the "protoflix module-exec" command. On success it does not return:
// the process has become the module. On Windows, which has no exec, it stays
// until the program ends and exits with its code.
func Main(args []string, stderr io.Writer) int {
	fs := flag.NewFlagSet("module-exec", flag.ContinueOnError)
	fs.SetOutput(stderr)
	var p Policy
	var ro stringList
	fs.StringVar(&p.ExecDir, "exec-dir", "", "folder of the module's program")
	fs.StringVar(&p.DataDir, "data", "", "folder of the module's data")
	fs.IntVar(&p.DataFD, "data-fd", 0, "inherited descriptor of the data folder, in place of -data")
	fs.Var(&ro, "ro", "more paths to read (repeatable)")
	var dev stringList
	fs.Var(&dev, "dev", "a device or a folder of them to use (repeatable)")
	fs.BoolVar(&p.Engine, "engine", false, "this is a media engine")
	fs.BoolVar(&p.Network, "net", false, "allow sockets")
	fs.BoolVar(&p.OwnProc, "own-proc", false, "an engine may read and write its own /proc/<pid> (CUDA)")
	fs.BoolVar(&p.UnixPackets, "unix-packets", false, "an engine may open Unix SEQPACKET sockets (a decoding daemon)")
	fs.BoolVar(&p.SignalFilter, "signal-filter", false, "filter signals with seccomp even if Landlock can scope them")
	fs.IntVar(&p.LandlockABI, "landlock-abi", 0, "use at most this version of Landlock, to test older kernels (0: the kernel's)")
	fs.Uint64Var(&p.MemoryMiB, "mem", 0, "memory the program may write to, in MiB (0: no cap)")
	fs.Uint64Var(&p.FileMiB, "fsize", 0, "largest file the program may write, in MiB (0: no cap)")
	fs.Func("handle", "an inherited file, given as descriptor 3, 4… (repeatable, Windows)", func(v string) error {
		h, err := strconv.ParseUint(v, 10, 64)
		p.Handles = append(p.Handles, h)
		return err
	})
	probe := fs.String("probe", "", "try to leave the confinement, as this file says (Windows)")
	fs.StringVar(&p.Cgroup, "cgroup", "", "cgroup to run in, under "+cgroupRoot)
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if *probe != "" {
		return runProbe(*probe, stderr)
	}
	p.ReadOnly = ro
	p.Devices = dev
	if fs.NArg() < 1 {
		fmt.Fprintln(stderr, "module-exec: no program given")
		return 2
	}
	err := enter(p, fs.Args())
	// enter only returns on failure.
	fmt.Fprintf(stderr, "sandbox: %v\n", err)
	return ExitUnavailable
}
