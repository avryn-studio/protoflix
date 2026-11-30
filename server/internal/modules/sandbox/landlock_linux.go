//go:build linux && (amd64 || arm64)

package sandbox

import (
	"errors"
	"fmt"
	"os"
	"unsafe"

	"golang.org/x/sys/unix"
)

// minLandlockABI: version 1 (Linux 5.13, Ubuntu 22.04) already keeps a program
// inside its folders. What later ones add is made up for elsewhere: truncation
// (version 3, Linux 6.2) is closed by the seccomp filter (buildFilter), and
// moving a file to another folder (version 2) is refused outright before it.
// Debian 12 (version 2) and Ubuntu 22.04 were treated as having no Landlock,
// which left the account's files open (audit V1, zone 12.1).
const minLandlockABI = 1

// Landlock rights, from linux/landlock.h.
const (
	fsExecute   = 1 << 0
	fsWrite     = 1 << 1
	fsRead      = 1 << 2
	fsReadDir   = 1 << 3
	fsRemoveDir = 1 << 4
	fsRemove    = 1 << 5
	fsMakeChar  = 1 << 6
	fsMakeDir   = 1 << 7
	fsMakeReg   = 1 << 8
	fsMakeSock  = 1 << 9
	fsMakeFifo  = 1 << 10
	fsMakeBlock = 1 << 11
	fsMakeSym   = 1 << 12
	fsRefer     = 1 << 13 // ABI 2
	fsTruncate  = 1 << 14 // ABI 3
	fsIoctlDev  = 1 << 15 // ABI 5

	fsAllABI1 = fsExecute | fsWrite | fsRead | fsReadDir | fsRemoveDir | fsRemove | fsMakeChar |
		fsMakeDir | fsMakeReg | fsMakeSock | fsMakeFifo | fsMakeBlock | fsMakeSym

	netBindTCP    = 1 << 0 // ABI 4
	netConnectTCP = 1 << 1

	scopeAbstractUnix = 1 << 0 // ABI 6
	scopeSignal       = 1 << 1

	landlockCreateVersion = 1 << 0
	landlockRulePath      = 1
)

const (
	rightsExec   = fsExecute | fsRead | fsReadDir
	rightsRead   = fsRead | fsReadDir
	rightsDevice = fsRead | fsReadDir | fsWrite
	rightsData   = fsRead | fsReadDir | fsWrite | fsRemoveDir | fsRemove | fsMakeDir | fsMakeReg | fsRefer | fsTruncate
	rightsFile   = fsExecute | fsWrite | fsRead | fsTruncate | fsIoctlDev
)

type rulesetAttr struct {
	fs, net, scoped uint64
}

// pathBeneath is packed in the kernel: 12 bytes. Only the layout of the first
// 12 bytes matters, and the extra padding here is never read.
type pathBeneath struct {
	access uint64
	fd     int32
}

// landlockABI reports the kernel's version, or says why there is none.
func landlockABI() (int, error) {
	v, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, 0, 0, landlockCreateVersion)
	switch {
	case errno == unix.ENOSYS:
		return 0, errors.New("this kernel was built without Landlock")
	case errno == unix.EOPNOTSUPP:
		return 0, errors.New("this kernel has not enabled Landlock: add landlock to its lsm= boot parameter")
	case errno == unix.EPERM:
		return 0, errors.New("calls to Landlock are refused here: a system call filter blocks them (systemd SystemCallFilter, container seccomp profile)")
	case errno != 0:
		return 0, fmt.Errorf("query Landlock: %w", errno)
	case int(v) < minLandlockABI:
		return 0, fmt.Errorf("version %d of Landlock is too old: %d or later is needed (Linux 5.13)", v, minLandlockABI)
	}
	return int(v), nil
}

// handledRights are the file rights this version of Landlock controls. A
// ruleset or a rule naming any other is refused.
func handledRights(abi int) uint64 {
	h := uint64(fsAllABI1)
	if abi >= 2 {
		h |= fsRefer
	}
	if abi >= 3 {
		h |= fsTruncate
	}
	if abi >= 5 {
		h |= fsIoctlDev
	}
	return h
}

// restrictFiles leaves this thread only the paths of the policy. It also
// removes TCP and, on recent kernels, signals to and abstract sockets of anything
// outside the module.
func restrictFiles(p Policy, abi int) error {
	handled := handledRights(abi)
	attr := rulesetAttr{fs: handled}
	size := unsafe.Sizeof(attr.fs)
	if abi >= 4 {
		size += unsafe.Sizeof(attr.net)
		if !p.Network {
			attr.net = netBindTCP | netConnectTCP
		}
	}
	if abi >= 6 {
		size += unsafe.Sizeof(attr.scoped)
		attr.scoped = scopeAbstractUnix | scopeSignal
	}
	fd, _, errno := unix.Syscall(unix.SYS_LANDLOCK_CREATE_RULESET, uintptr(unsafe.Pointer(&attr)), size, 0)
	if errno != 0 {
		return fmt.Errorf("create the Landlock ruleset: %w", errno)
	}
	ruleset := int(fd)
	defer unix.Close(ruleset)
	addRule := func(ruleset int, path string, rights uint64) error {
		return addPathRule(ruleset, path, rights&handled)
	}

	if err := addRule(ruleset, p.ExecDir, rightsExec); err != nil {
		return err
	}
	if err := addRule(ruleset, p.DataDir, rightsData); err != nil {
		return err
	}
	readOnly := uint64(rightsRead)
	if p.Engine {
		// A dynamic program: the kernel loads its interpreter with the execute
		// right. Still none where it can write.
		readOnly = rightsExec
	}
	for _, path := range p.ReadOnly {
		if err := addRule(ruleset, path, readOnly); err != nil {
			return err
		}
	}
	device := uint64(rightsDevice | fsIoctlDev)
	for _, path := range p.Devices {
		if err := addRule(ruleset, path, device); err != nil {
			return err
		}
	}
	if p.OwnProc {
		// /proc/self is this process: the engine, once it replaces this program.
		if err := addRule(ruleset, "/proc/self", fsRead|fsReadDir|fsWrite|fsTruncate); err != nil {
			return err
		}
	}
	// Runtimes expect these. Neither reaches anything.
	for _, path := range []string{"/dev/null", "/dev/urandom"} {
		if err := addRule(ruleset, path, fsRead|fsWrite); err != nil {
			return err
		}
	}
	if p.Engine {
		if err := addHandedFile(ruleset); err != nil {
			return err
		}
	}
	if _, _, errno := unix.Syscall(unix.SYS_LANDLOCK_RESTRICT_SELF, uintptr(ruleset), 0, 0); errno != 0 {
		return fmt.Errorf("apply Landlock: %w", errno)
	}
	return nil
}

func addPathRule(ruleset int, path string, rights uint64) error {
	f, err := unix.Open(path, unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open %s for its rule: %w", path, err)
	}
	defer unix.Close(f)
	var st unix.Stat_t
	if err := unix.Fstat(f, &st); err != nil {
		return fmt.Errorf("inspect %s: %w", path, err)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFDIR {
		rights &= rightsFile // a rule on a file takes file rights only
	}
	rule := pathBeneath{access: rights, fd: int32(f)}
	if _, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, uintptr(ruleset), landlockRulePath,
		uintptr(unsafe.Pointer(&rule)), 0, 0, 0); errno != 0 {
		return fmt.Errorf("add the rule for %s: %w", path, errno)
	}
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("check %s: %w", path, err)
	}
	return nil
}

// addHandedFile lets an engine read again the file it was handed as descriptor
// 3, and that one only: FFmpeg before 6.0 reopens it by /dev/fd/3 (mediaexec).
func addHandedFile(ruleset int) error {
	var st unix.Stat_t
	if unix.Fstat(ChannelFD, &st) != nil || st.Mode&unix.S_IFMT != unix.S_IFREG {
		return nil // none, or not a file: nothing to reopen
	}
	rule := pathBeneath{access: fsRead, fd: ChannelFD}
	if _, _, errno := unix.Syscall6(unix.SYS_LANDLOCK_ADD_RULE, uintptr(ruleset), landlockRulePath,
		uintptr(unsafe.Pointer(&rule)), 0, 0, 0); errno != 0 {
		return fmt.Errorf("add the rule for the handed file: %w", errno)
	}
	return nil
}
