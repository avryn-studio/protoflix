//go:build windows

package mounts

import (
	"golang.org/x/sys/windows"
)

// list gives the drives with a medium: their letter, label and size.
func list() []Mount {
	var out []Mount
	drives, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	for i := 0; i < 26; i++ {
		if drives&(1<<uint(i)) == 0 {
			continue
		}
		root := string(rune('A'+i)) + `:\`
		p, err := windows.UTF16PtrFromString(root)
		if err != nil {
			continue
		}
		kind := windows.GetDriveType(p)
		if kind == windows.DRIVE_CDROM || kind == windows.DRIVE_NO_ROOT_DIR || kind == windows.DRIVE_UNKNOWN {
			continue
		}
		total, free, ok := space(root)
		if !ok {
			continue // a card reader without a card
		}
		m := Mount{Point: root, Total: total, Free: free, Network: kind == windows.DRIVE_REMOTE}
		label := make([]uint16, windows.MAX_PATH+1)
		fsName := make([]uint16, windows.MAX_PATH+1)
		if windows.GetVolumeInformation(p, &label[0], uint32(len(label)), nil, nil, nil, &fsName[0], uint32(len(fsName))) == nil {
			m.Label, m.FSType = windows.UTF16ToString(label), windows.UTF16ToString(fsName)
		}
		out = append(out, m)
	}
	return out
}

func space(path string) (total, free int64, ok bool) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, false
	}
	var avail, all, allFree uint64
	if windows.GetDiskFreeSpaceEx(p, &avail, &all, &allFree) != nil {
		return 0, 0, false
	}
	return int64(all), int64(avail), true
}
