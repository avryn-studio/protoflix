//go:build !linux && !windows

package guardian

import "path/filepath"

// locateSystem: on systems ProtoFlix does not target, one volume per
// server, without space or disks.
func locateSystem(path string) (Volume, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return Volume{}, err
	}
	_ = abs
	return Volume{Kind: KindVolume, Key: "vol:/", MountPoint: "/"}, nil
}
