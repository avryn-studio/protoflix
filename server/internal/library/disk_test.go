package library

import (
	"testing"

	"protoflix/server/internal/platform/fsinfo"
	"protoflix/server/internal/storage"
)

func TestDiskOfASource(t *testing.T) {
	for _, c := range []struct {
		info   fsinfo.Info
		stored string
		disk   string
	}{
		{fsinfo.Info{Kind: fsinfo.Local, Drive: fsinfo.DriveHDD}, "local (hdd)", "hdd"},
		{fsinfo.Info{Kind: fsinfo.Local, Drive: fsinfo.DriveUSB}, "local (usb)", "usb"},
		{fsinfo.Info{Kind: fsinfo.Local, Drive: fsinfo.DriveSSD}, "local (ssd)", "ssd"},
		{fsinfo.Info{Kind: fsinfo.Local}, "local", "unknown"},
		{fsinfo.Info{Kind: fsinfo.Network, Name: "nfs"}, "network (nfs)", "network"},
		{fsinfo.Info{Kind: fsinfo.Uncertain, Name: "fuse"}, "uncertain (fuse)", "unknown"},
	} {
		got := describeFS(storage.Check{Filesystem: c.info})
		if got != c.stored || DiskOf(got) != c.disk {
			t.Errorf("%+v: stored %q, disk %q; want %q, %q", c.info, got, DiskOf(got), c.stored, c.disk)
		}
	}
}
