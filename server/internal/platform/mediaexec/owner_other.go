//go:build !unix

package mediaexec

import "os"

// sameOwner is true where files have no owning account in their mode.
func sameOwner(a, b os.FileInfo) bool { return true }

// fileGroup is -1 where files have no owning group in their mode.
func fileGroup(os.FileInfo) int { return -1 }
