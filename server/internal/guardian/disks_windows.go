//go:build windows

package guardian

import (
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// locateSystem, on the development machine: the volume (drive letter or
// share) and its space; the disks behind it are not told.
func locateSystem(path string) (Volume, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return Volume{}, err
	}
	vol := filepath.VolumeName(abs)
	v := Volume{Kind: KindVolume, Key: "vol:" + strings.ToUpper(vol), MountPoint: vol + `\`, Device: vol}
	if strings.HasPrefix(vol, `\`) {
		v.Kind, v.Key = KindNetwork, "net:"+vol
	}
	p, err := windows.UTF16PtrFromString(abs)
	if err != nil {
		return v, nil
	}
	var avail, total, all uint64
	if windows.GetDiskFreeSpaceEx(p, &avail, &total, &all) == nil {
		v.Free, v.Total, v.SpaceKnown = int64(avail), int64(total), true
	}
	return v, nil
}
