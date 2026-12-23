//go:build unix

package main

import (
	"os"
	"os/user"
	"strconv"
	"syscall"
)

// otherOwner says, to root, that a folder belongs to another account: files
// root restores there would be out of the server's reach.
func otherOwner(dir string) (name string, other bool) {
	info, err := os.Stat(dir)
	if err != nil || os.Geteuid() != 0 {
		return "", false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Uid == 0 {
		return "", false
	}
	name = strconv.FormatUint(uint64(st.Uid), 10)
	if u, err := user.LookupId(name); err == nil {
		return u.Username, true
	}
	return "#" + name, true // as sudo -u takes it
}
