//go:build linux

package fsinfo

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// driveFromSys reads the kind of the block device major:minor under a sysfs
// tree (/sys on Linux; a fake one in tests).
//
// From the partition to its disk, then: behind USB when the device path goes
// through a USB controller, spinning when queue/rotational says 1. A mapped
// or RAID device (dm-*, md*) is as slow as the slowest disk under it.
func driveFromSys(sys string, major, minor uint32) Drive {
	dev, err := filepath.EvalSymlinks(filepath.Join(sys, "dev", "block", fmt.Sprintf("%d:%d", major, minor)))
	if err != nil {
		return DriveUnknown
	}
	return driveOfDevice(sys, dev, 0)
}

func driveOfDevice(sys, dev string, depth int) Drive {
	if depth > 4 {
		return DriveUnknown
	}
	if _, err := os.Stat(filepath.Join(dev, "partition")); err == nil {
		dev = filepath.Dir(dev)
	}
	if slaves, err := os.ReadDir(filepath.Join(dev, "slaves")); err == nil && len(slaves) > 0 {
		worst := DriveSSD
		for _, s := range slaves {
			under, err := filepath.EvalSymlinks(filepath.Join(dev, "slaves", s.Name()))
			if err != nil {
				return DriveUnknown
			}
			switch d := driveOfDevice(sys, under, depth+1); d {
			case DriveUnknown:
				return DriveUnknown
			case DriveUSB:
				worst = DriveUSB
			case DriveHDD:
				if worst != DriveUSB {
					worst = DriveHDD
				}
			}
		}
		return worst
	}
	if strings.Contains(filepath.ToSlash(dev), "/usb") {
		return DriveUSB
	}
	b, err := os.ReadFile(filepath.Join(dev, "queue", "rotational"))
	if err != nil {
		return DriveUnknown
	}
	if strings.TrimSpace(string(b)) == "1" {
		return DriveHDD
	}
	return DriveSSD
}
