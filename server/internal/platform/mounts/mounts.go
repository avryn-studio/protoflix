// Package mounts lists the disks and shares mounted on this machine, with
// their name and size: the folder choice starts from them (V2, catalogue)
// rather than from /mnt or /srv.
package mounts

// Mount is a mounted disk or share.
type Mount struct {
	// Point is where it is reached: "/media/films", `D:\`.
	Point string
	// Label is the name its owner gave it (volume label), or "" when it has
	// none.
	Label  string
	FSType string
	// Total and Free in bytes; Free is what this account may still write.
	Total, Free int64
	// Network: served by another machine (NFS, SMB…).
	Network bool
}

// List lists the mounted disks and shares, in mount order. The root file
// system of Unix ("/") is left out: callers offer it on its own.
func List() []Mount { return list() }

// Space measures the file system holding path; ok is false when it cannot.
func Space(path string) (total, free int64, ok bool) { return space(path) }
