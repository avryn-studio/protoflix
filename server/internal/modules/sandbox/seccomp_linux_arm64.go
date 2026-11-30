//go:build linux && arm64

package sandbox

const (
	auditArch = 0xc00000b7 // AUDIT_ARCH_AARCH64
	x32Base   = 0
)

var archDeniedCalls []uintptr

var archOpenCalls []openCall
