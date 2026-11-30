//go:build linux

package mediaexec

import (
	"unsafe"

	"golang.org/x/sys/unix"
)

// v4l2Capability is struct v4l2_capability.
type v4l2Capability struct {
	driver       [16]byte
	card         [32]byte
	busInfo      [32]byte
	version      uint32
	capabilities uint32
	deviceCaps   uint32
	reserved     [3]uint32
}

const vidiocQuerycap = 0x80685600 // _IOR('V', 0, struct v4l2_capability)

// queryCaps reads what a V4L2 node does: its own capabilities when the driver
// gives them, else those of the whole device.
func queryCaps(path string) (uint32, error) {
	fd, err := unix.Open(path, unix.O_RDWR|unix.O_NONBLOCK|unix.O_CLOEXEC, 0)
	if err != nil {
		return 0, err
	}
	defer unix.Close(fd)
	var c v4l2Capability
	if _, _, errno := unix.Syscall(unix.SYS_IOCTL, uintptr(fd), vidiocQuerycap, uintptr(unsafe.Pointer(&c))); errno != 0 {
		return 0, errno
	}
	if c.capabilities&capDeviceCaps != 0 {
		return c.deviceCaps, nil
	}
	return c.capabilities, nil
}
