//go:build windows

package fsinfo

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func Detect(path string) (Info, error) {
	vol := filepath.VolumeName(path)
	if strings.HasPrefix(vol, `\\`) {
		return Info{Kind: Network, Name: "unc"}, nil
	}
	root, err := windows.UTF16PtrFromString(vol + `\`)
	if err != nil {
		return Info{}, err
	}
	switch windows.GetDriveType(root) {
	case windows.DRIVE_REMOTE:
		return Info{Kind: Network, Name: "remote drive"}, nil
	case windows.DRIVE_FIXED, windows.DRIVE_RAMDISK:
		return Info{Kind: Local}, nil
	default:
		return Info{Kind: Uncertain, Name: "removable or unknown drive"}, nil
	}
}
