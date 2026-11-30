// Package fsinfo tells which kind of filesystem holds a path: local disk,
// network share (NFS, SMB/CIFS…) or uncertain (FUSE, 9p, unsupported OS).
//
// The database refuses network filesystems (SQLite locking is unreliable
// there); media libraries accept them and show the kind to the admin.
package fsinfo

// Kind classifies a filesystem.
type Kind int

const (
	// Local is a local disk.
	Local Kind = iota
	// Network is NFS, SMB/CIFS or another network filesystem.
	Network
	// Uncertain could not be classified (FUSE, 9p, unknown platform).
	Uncertain
)

func (k Kind) String() string {
	switch k {
	case Local:
		return "local"
	case Network:
		return "network"
	}
	return "uncertain"
}

// Info describes the filesystem of a path.
type Info struct {
	Kind Kind
	Name string // e.g. "nfs", "cifs", "fuse", "unc"; empty when unknown
	// Drive is the kind of disk under a local filesystem (Linux only).
	Drive Drive
}

// Drive is the kind of disk that holds a local filesystem.
type Drive string

const (
	// DriveUnknown: not a local disk, or one that could not be read (another
	// platform, btrfs over several disks, a container).
	DriveUnknown Drive = ""
	// DriveSSD is a disk without moving parts: SSD, NVMe, eMMC, UFS.
	DriveSSD Drive = "ssd"
	// DriveHDD is a spinning disk: it sleeps and seeks slowly.
	DriveHDD Drive = "hdd"
	// DriveUSB is a disk behind USB, spinning or not: slow at random
	// access, and its bridge may slow down or drop under load.
	DriveUSB Drive = "usb"
)

// Slow tells whether reading ahead and buffering help (ADR 0029).
func (d Drive) Slow() bool { return d == DriveHDD || d == DriveUSB }
