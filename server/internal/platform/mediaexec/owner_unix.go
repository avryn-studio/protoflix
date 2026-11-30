//go:build unix

package mediaexec

import (
	"os"
	"syscall"
)

// sameOwner reports whether two files belong to the same account.
func sameOwner(a, b os.FileInfo) bool {
	sa, ok := a.Sys().(*syscall.Stat_t)
	sb, ok2 := b.Sys().(*syscall.Stat_t)
	return ok && ok2 && sa.Uid == sb.Uid
}

// fileGroup is the group a file belongs to, -1 if unknown.
func fileGroup(info os.FileInfo) int {
	if st, ok := info.Sys().(*syscall.Stat_t); ok {
		return int(st.Gid)
	}
	return -1
}
