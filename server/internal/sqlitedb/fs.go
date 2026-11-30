package sqlitedb

import (
	"fmt"
	"path/filepath"

	"protoflix/server/internal/platform/fsinfo"
)

// CheckLocalFS returns an error if dir is on a network filesystem, where
// SQLite locking is unreliable and the database can be corrupted
// (https://sqlite.org/useovernet.html). dir must exist. An uncertain
// result (FUSE, 9p, unsupported OS) is returned without error: it may be
// a local mergerfs or a virtual disk; the caller warns.
func CheckLocalFS(dir string) (fsinfo.Info, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return fsinfo.Info{}, err
	}
	info, err := fsinfo.Detect(abs)
	if err != nil {
		return fsinfo.Info{Kind: fsinfo.Uncertain}, nil // detection failure is not a reason to refuse
	}
	if info.Kind == fsinfo.Network {
		return info, fmt.Errorf("data directory %s is on a network filesystem (%s); the SQLite database must be on a local disk — move PROTOFLIX_DATA_DIR (media libraries can stay on the network share)", abs, info.Name)
	}
	return info, nil
}
