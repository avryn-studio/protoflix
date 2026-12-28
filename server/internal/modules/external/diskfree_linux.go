//go:build linux && (amd64 || arm64)

package external

import "golang.org/x/sys/unix"

// diskFree gives the bytes free to this account, and the volume's size.
func diskFree(path string) (free, total uint64, err error) {
	var st unix.Statfs_t
	if err := unix.Statfs(path, &st); err != nil {
		return 0, 0, err
	}
	return st.Bavail * uint64(st.Bsize), st.Blocks * uint64(st.Bsize), nil
}
