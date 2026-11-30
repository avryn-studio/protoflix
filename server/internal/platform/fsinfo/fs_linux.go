//go:build linux

package fsinfo

import (
	"syscall"

	"golang.org/x/sys/unix"
)

// Filesystem magic numbers from linux/magic.h and statfs(2).
var linuxFS = map[uint32]Info{
	0x6969:     {Kind: Network, Name: "nfs"},
	0x517b:     {Kind: Network, Name: "smb"},
	0xff534d42: {Kind: Network, Name: "cifs"},
	0xfe534d42: {Kind: Network, Name: "smb2"},
	0x73757245: {Kind: Network, Name: "coda"},
	0x5346414f: {Kind: Network, Name: "afs"},
	0x00c36400: {Kind: Network, Name: "ceph"},
	0x013111a8: {Kind: Network, Name: "ibrix"},
	0x47504653: {Kind: Network, Name: "gpfs"},
	0x65735546: {Kind: Uncertain, Name: "fuse"},
	0x01021997: {Kind: Uncertain, Name: "9p"},
}

func Detect(path string) (Info, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(path, &st); err != nil {
		return Info{}, err
	}
	if info, ok := linuxFS[uint32(st.Type)]; ok {
		return info, nil
	}
	return Info{Kind: Local, Drive: driveOf(path)}, nil
}

// driveOf finds the disk under path. A filesystem without a block device of
// its own (btrfs, overlay, tmpfs: major 0) is unknown.
func driveOf(path string) Drive {
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		return DriveUnknown
	}
	major, minor := unix.Major(uint64(st.Dev)), unix.Minor(uint64(st.Dev))
	if major == 0 {
		return DriveUnknown
	}
	return driveFromSys("/sys", major, minor)
}
