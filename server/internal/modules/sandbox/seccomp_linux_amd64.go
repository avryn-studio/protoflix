//go:build linux && amd64

package sandbox

import "golang.org/x/sys/unix"

const (
	auditArch = 0xc000003e // AUDIT_ARCH_X86_64
	// x32Base: x32 calls reuse this architecture's number with this bit set,
	// and would slip past a rule on the plain number.
	x32Base = 0x40000000
)

// archDeniedCalls exist on amd64 only; arm64 has just their *at or newer forms.
var archDeniedCalls = []uintptr{
	unix.SYS_CHMOD, unix.SYS_CHOWN, unix.SYS_LCHOWN, unix.SYS_UTIME, unix.SYS_UTIMES, unix.SYS_FUTIMESAT,
	unix.SYS_INOTIFY_INIT,
}

// archOpenCalls: open(2) exists on amd64 only, its flags second.
var archOpenCalls = []openCall{{unix.SYS_OPEN, dataArg1}}
