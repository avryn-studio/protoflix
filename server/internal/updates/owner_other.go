//go:build !unix

package updates

import "os"

// No owners to give on this system: the updater container is Linux.
func statOwner(os.FileInfo) (uid, gid int, ok bool) { return 0, 0, false }
