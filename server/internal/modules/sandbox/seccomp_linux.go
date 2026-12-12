//go:build linux && (amd64 || arm64)

package sandbox

import (
	"fmt"
	"unsafe"

	"golang.org/x/sys/unix"
)

// Seccomp return values, from linux/seccomp.h.
const (
	retAllow       = 0x7fff0000
	retKillProcess = 0x80000000
	retErrno       = 0x00050000

	dataNr   = 0
	dataArch = 4
	dataArg0 = 16 // low 32 bits on the little-endian architectures built here
	dataArg1 = 24
	dataArg2 = 32

	// firstUnknownCall: calls from here on were unknown when this was written.
	// A new one may reach what the filter means to stop, so it does not exist
	// here. Both architectures share these numbers.
	firstUnknownCall = 468

	fioSetOwn = 0x8901
	siocSPgrp = 0x8902
)

// cloneRefused are the clone flags that create namespaces, and CLONE_PARENT,
// which would hand the server children it never reaps.
const cloneRefused = unix.CLONE_NEWUSER | unix.CLONE_NEWNS | unix.CLONE_NEWPID | unix.CLONE_NEWNET |
	unix.CLONE_NEWIPC | unix.CLONE_NEWUTS | unix.CLONE_NEWCGROUP | unix.CLONE_PARENT

// deniedCalls are refused whatever their arguments.
var deniedCalls = append([]uintptr{
	// Landlock lets through changes of mode, owner, time and attributes: a
	// module could make protoflix.db readable to all. Descriptor forms are
	// included, for a file opened read-only.
	unix.SYS_FCHMODAT, 452 /* fchmodat2 */, unix.SYS_FCHMOD, unix.SYS_FCHOWNAT, unix.SYS_FCHOWN,
	unix.SYS_SETXATTR, unix.SYS_LSETXATTR, unix.SYS_FSETXATTR, 463, /* setxattrat */
	unix.SYS_REMOVEXATTR, unix.SYS_LREMOVEXATTR, unix.SYS_FREMOVEXATTR, 466, /* removexattrat */
	unix.SYS_UTIMENSAT,

	// io_uring runs system calls that seccomp never sees.
	unix.SYS_IO_URING_SETUP, unix.SYS_IO_URING_ENTER, unix.SYS_IO_URING_REGISTER,

	// Other processes. The same-account check is all that guards most of these.
	unix.SYS_PTRACE, unix.SYS_PROCESS_VM_READV, unix.SYS_PROCESS_VM_WRITEV, unix.SYS_PIDFD_GETFD, unix.SYS_KCMP,
	unix.SYS_PROCESS_MADVISE, unix.SYS_PROCESS_MRELEASE, unix.SYS_MOVE_PAGES, unix.SYS_MIGRATE_PAGES,
	unix.SYS_SETPRIORITY, unix.SYS_IOPRIO_SET,

	// Leaving the process group the supervisor kills.
	unix.SYS_SETSID, unix.SYS_SETPGID,

	// Watching the server's folder: Landlock checks neither.
	unix.SYS_INOTIFY_INIT1, unix.SYS_INOTIFY_ADD_WATCH, unix.SYS_FANOTIFY_INIT, unix.SYS_FANOTIFY_MARK,

	// Shared between all programs of the machine.
	unix.SYS_SHMGET, unix.SYS_SHMAT, unix.SYS_SHMCTL, unix.SYS_MSGGET, unix.SYS_MSGSND, unix.SYS_MSGRCV, unix.SYS_MSGCTL,
	unix.SYS_SEMGET, unix.SYS_SEMOP, unix.SYS_SEMTIMEDOP, unix.SYS_SEMCTL, unix.SYS_MQ_OPEN, unix.SYS_MQ_UNLINK,

	// The rest of the kernel a module has no use for.
	unix.SYS_UNSHARE, unix.SYS_SETNS, unix.SYS_BPF, unix.SYS_PERF_EVENT_OPEN, unix.SYS_USERFAULTFD,
	unix.SYS_ADD_KEY, unix.SYS_REQUEST_KEY, unix.SYS_KEYCTL,
	unix.SYS_MOUNT, unix.SYS_UMOUNT2, unix.SYS_PIVOT_ROOT, unix.SYS_CHROOT, unix.SYS_OPEN_TREE, 467, /* open_tree_attr */
	unix.SYS_MOVE_MOUNT, unix.SYS_FSOPEN, unix.SYS_FSCONFIG, unix.SYS_FSMOUNT, unix.SYS_FSPICK,
	unix.SYS_NAME_TO_HANDLE_AT, unix.SYS_OPEN_BY_HANDLE_AT,
}, archDeniedCalls...)

// openCall is a call that opens a file, with where its flags are.
type openCall struct {
	nr    uintptr
	flags uint32
}

// openCalls take their flags as a plain argument (openat2 hides them).
var openCalls = append([]openCall{{unix.SYS_OPENAT, dataArg2}}, archOpenCalls...)

// selfOnlyCalls act on the process named by their first argument. Zero is the
// caller. Another process of the account must stay out of reach: a CPU limit set
// on the server by prlimit makes the kernel kill it.
var selfOnlyCalls = []uintptr{
	unix.SYS_PRLIMIT64, unix.SYS_SCHED_SETAFFINITY, unix.SYS_SCHED_SETSCHEDULER,
	unix.SYS_SCHED_SETPARAM, unix.SYS_SCHED_SETATTR,
}

// installFilter applies the seccomp filter to this thread.
func installFilter(p Policy, abi, pid int) error {
	prog := buildFilter(p, abi, pid)
	fprog := unix.SockFprog{Len: uint16(len(prog)), Filter: &prog[0]}
	if err := unix.Prctl(unix.PR_SET_SECCOMP, unix.SECCOMP_MODE_FILTER, uintptr(unsafe.Pointer(&fprog)), 0, 0); err != nil {
		return fmt.Errorf("apply the seccomp filter: %w", err)
	}
	return nil
}

// buildFilter writes the program. The call number stays in the register until a
// block loads an argument, and every such block ends by returning.
func buildFilter(p Policy, abi, pid int) []unix.SockFilter {
	deny := uint32(retErrno | uint32(unix.EPERM))
	noSuchCall := uint32(retErrno | uint32(unix.ENOSYS))
	var f []unix.SockFilter
	ret := func(v uint32) { f = append(f, stmt(unix.BPF_RET|unix.BPF_K, v)) }
	load := func(offset uint32) { f = append(f, stmt(unix.BPF_LD|unix.BPF_W|unix.BPF_ABS, offset)) }
	// skipUnless jumps over the next n instructions unless the number matches.
	skipUnless := func(nr uintptr, n uint8) { f = append(f, jump(unix.BPF_JMP|unix.BPF_JEQ|unix.BPF_K, uint32(nr), 0, n)) }
	jeq := func(k uint32, jt, jf uint8) { f = append(f, jump(unix.BPF_JMP|unix.BPF_JEQ|unix.BPF_K, k, jt, jf)) }

	// Another architecture's numbers would mean other calls: stop at once.
	load(dataArch)
	jeq(auditArch, 1, 0)
	ret(retKillProcess)
	load(dataNr)
	if x32Base != 0 {
		f = append(f, jump(unix.BPF_JMP|unix.BPF_JGE|unix.BPF_K, x32Base, 0, 1))
		ret(deny)
	}
	f = append(f, jump(unix.BPF_JMP|unix.BPF_JGE|unix.BPF_K, firstUnknownCall, 0, 1))
	ret(noSuchCall)

	for _, nr := range deniedCalls {
		skipUnless(nr, 1)
		ret(deny)
	}
	if abi < 3 {
		// Before version 3, Landlock does not control truncation. truncate(2)
		// reaches any file of the account by its path; so does an open with
		// O_TRUNC that asks no write access: O_RDONLY, which Landlock checks for
		// reading only, or the access mode 3, which it takes for neither. An
		// open for writing is Landlock's to check, and so is ftruncate, which
		// needs such a descriptor (FFmpeg's outputs, Mesa's cache). openat2
		// hides its flags behind a pointer: it does not exist here, and libc
		// falls back on openat.
		skipUnless(unix.SYS_TRUNCATE, 1)
		ret(deny)
		skipUnless(unix.SYS_OPENAT2, 1)
		ret(noSuchCall)
		for _, c := range openCalls {
			skipUnless(c.nr, 6)
			load(c.flags)
			f = append(f, stmt(unix.BPF_ALU|unix.BPF_AND|unix.BPF_K, unix.O_TRUNC|unix.O_ACCMODE))
			jeq(unix.O_TRUNC|unix.O_RDONLY, 2, 0)
			jeq(unix.O_TRUNC|unix.O_ACCMODE, 1, 0)
			ret(retAllow)
			ret(deny)
		}
	}
	for _, nr := range selfOnlyCalls {
		skipUnless(nr, 4)
		load(dataArg0)
		jeq(0, 1, 0)
		ret(deny)
		ret(retAllow)
	}

	// clone3 hides its flags behind a pointer. Saying it does not exist makes
	// libraries fall back on clone, whose flags can be read.
	skipUnless(unix.SYS_CLONE3, 1)
	ret(noSuchCall)
	skipUnless(unix.SYS_CLONE, 4)
	load(dataArg0)
	f = append(f, jump(unix.BPF_JMP|unix.BPF_JSET|unix.BPF_K, cloneRefused, 0, 1))
	ret(deny)
	ret(retAllow)

	// Asking the kernel to signal a process when a descriptor is ready is a way
	// to send a signal without any of the calls below.
	skipUnless(unix.SYS_FCNTL, 5)
	load(dataArg1)
	jeq(unix.F_SETOWN, 2, 0)
	jeq(unix.F_SETOWN_EX, 1, 0)
	ret(retAllow)
	ret(deny)
	skipUnless(unix.SYS_IOCTL, 5)
	load(dataArg1)
	jeq(fioSetOwn, 2, 0)
	jeq(siocSPgrp, 1, 0)
	ret(retAllow)
	ret(deny)

	// A pair of stream sockets is closed to the world. A datagram socket can
	// send to any socket file, which Landlock does not check.
	skipUnless(unix.SYS_SOCKETPAIR, 5)
	load(dataArg1)
	f = append(f, stmt(unix.BPF_ALU|unix.BPF_AND|unix.BPF_K, 0xf))
	jeq(unix.SOCK_STREAM, 0, 1)
	ret(retAllow)
	ret(deny)

	switch {
	case p.OwnProc || p.UnixPackets:
		// CUDA's cuInit binds and listens on an abstract SEQPACKET socket of its
		// own (@cuda-uvmfd-<pid>-…), and fails without it. Unix sockets of that
		// type only: D-Bus and the other local services are streams, which it
		// cannot reach, and Landlock keeps abstract ones within the engine
		// (scope, Linux 6.12). p6-av1d, the AV1 daemon of the Pixel 6, is one too:
		// by its path, open to the video group. Internet too with the network,
		// as below.
		inet := uint8(0)
		if p.Network {
			inet = 2
		}
		skipUnless(unix.SYS_SOCKET, 7+inet)
		load(dataArg0)
		if p.Network {
			jeq(unix.AF_INET, 6, 0)
			jeq(unix.AF_INET6, 5, 0)
		}
		jeq(unix.AF_UNIX, 0, 3)
		load(dataArg1)
		f = append(f, stmt(unix.BPF_ALU|unix.BPF_AND|unix.BPF_K, 0xf))
		jeq(unix.SOCK_SEQPACKET, 1, 0)
		ret(deny)
		ret(retAllow)
	case p.Network:
		// Internet only: no Unix socket (D-Bus and other local services), no
		// netlink, no raw packets.
		skipUnless(unix.SYS_SOCKET, 5)
		load(dataArg0)
		jeq(unix.AF_INET, 2, 0)
		jeq(unix.AF_INET6, 1, 0)
		ret(deny)
		ret(retAllow)
	default:
		// No socket at all: the channel on descriptor 3 is inherited.
		skipUnless(unix.SYS_SOCKET, 1)
		ret(deny)
	}

	if abi < 6 || p.SignalFilter {
		// Without Landlock's scope, signals to the server must be stopped here.
		// A module's children cannot signal themselves under this rule.
		skipUnless(unix.SYS_PIDFD_SEND_SIGNAL, 1)
		ret(deny)
		skipUnless(unix.SYS_TKILL, 1)
		ret(deny)
		for _, call := range []uintptr{unix.SYS_KILL, unix.SYS_TGKILL, unix.SYS_RT_SIGQUEUEINFO, unix.SYS_RT_TGSIGQUEUEINFO} {
			skipUnless(call, 4)
			load(dataArg0)
			jeq(uint32(pid), 0, 1)
			ret(retAllow)
			ret(deny)
		}
	}
	ret(retAllow)
	return f
}

func stmt(code uint16, k uint32) unix.SockFilter { return unix.SockFilter{Code: code, K: k} }

func jump(code uint16, k uint32, jt, jf uint8) unix.SockFilter {
	return unix.SockFilter{Code: code, Jt: jt, Jf: jf, K: k}
}
