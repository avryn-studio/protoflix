//go:build unix

package storage

import "syscall"

// Writable asks the system whether this account may write in a folder, without
// writing: a folder merely looked at is left untouched. It sees the rights of
// the folder and a read-only mount, which is also how systemd's
// ProtectSystem=strict and a Docker volume in « :ro » show themselves.
func Writable(root string) error {
	const write, enter = 2, 1
	return syscall.Access(root, write|enter)
}
