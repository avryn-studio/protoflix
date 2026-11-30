//go:build linux

package fsinfo

import (
	"os"
	"path/filepath"
	"testing"
)

// fakeSys builds a sysfs tree: each disk under its device path, with its
// partitions, and /sys/dev/block/<maj:min> links as the kernel makes them.
type fakeSys struct {
	t    *testing.T
	root string
}

func (s fakeSys) disk(devPath, rotational string) string {
	s.t.Helper()
	d := filepath.Join(s.root, "devices", devPath)
	if err := os.MkdirAll(filepath.Join(d, "queue"), 0o755); err != nil {
		s.t.Fatal(err)
	}
	if rotational != "" {
		if err := os.WriteFile(filepath.Join(d, "queue", "rotational"), []byte(rotational+"\n"), 0o644); err != nil {
			s.t.Fatal(err)
		}
	}
	return d
}

func (s fakeSys) partition(disk, name string) string {
	s.t.Helper()
	p := filepath.Join(disk, name)
	if err := os.MkdirAll(p, 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(p, "partition"), []byte("1\n"), 0o644); err != nil {
		s.t.Fatal(err)
	}
	return p
}

func (s fakeSys) link(majmin, target string) {
	s.t.Helper()
	dir := filepath.Join(s.root, "dev", "block")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, majmin)); err != nil {
		s.t.Fatal(err)
	}
}

func (s fakeSys) slave(dev, name, target string) {
	s.t.Helper()
	dir := filepath.Join(dev, "slaves")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
		s.t.Fatal(err)
	}
}

func TestDriveFromSys(t *testing.T) {
	s := fakeSys{t, t.TempDir()}
	// The Pixel's own storage: UFS, not spinning.
	ufs := s.disk("platform/soc@0/14700000.ufs/host0/target0:0:0/0:0:0:0/block/sda", "0")
	s.link("259:11", s.partition(ufs, "sda27"))
	// A SATA disk, spinning.
	hdd := s.disk("pci0000:00/0000:00:17.0/ata1/host0/target0:0:0/0:0:0:0/block/sdb", "1")
	s.link("8:17", s.partition(hdd, "sdb1"))
	// A disk behind USB: its bridge often says it does not spin.
	usb := s.disk("pci0000:00/0000:00:14.0/usb2/2-1/2-1:1.0/host2/target2:0:0/2:0:0:0/block/sdc", "0")
	s.link("8:33", s.partition(usb, "sdc1"))
	// NVMe, whole disk without partition.
	s.link("259:0", s.disk("pci0000:00/0000:00:1d.0/0000:3d:00.0/nvme/nvme0/nvme0n1", "0"))
	// LVM over the SATA disk and the NVMe: as slow as the slowest.
	dm := s.disk("virtual/block/dm-0", "0")
	s.slave(dm, "sdb1", filepath.Join(hdd, "sdb1"))
	s.slave(dm, "nvme0n1", filepath.Join(s.root, "devices", "pci0000:00/0000:00:1d.0/0000:3d:00.0/nvme/nvme0/nvme0n1"))
	s.link("253:0", dm)
	// RAID over two USB disks.
	md := s.disk("virtual/block/md0", "0")
	s.slave(md, "sdc1", filepath.Join(usb, "sdc1"))
	s.link("9:0", md)
	// A disk whose queue says nothing.
	s.link("8:49", s.partition(s.disk("pci0000:00/0000:00:17.0/ata2/host1/target1:0:0/1:0:0:0/block/sdd", ""), "sdd1"))

	for _, c := range []struct {
		major, minor uint32
		want         Drive
	}{{259, 11, DriveSSD}, {8, 17, DriveHDD}, {8, 33, DriveUSB}, {259, 0, DriveSSD}, {253, 0, DriveHDD}, {9, 0, DriveUSB},
		{8, 49, DriveUnknown}, {8, 99, DriveUnknown}} {
		if got := driveFromSys(s.root, c.major, c.minor); got != c.want {
			t.Errorf("%d:%d = %q, want %q", c.major, c.minor, got, c.want)
		}
	}
}

// On the machine running the test, the temporary folder's disk is read
// without error, whatever it is.
func TestDetectHere(t *testing.T) {
	info, err := Detect(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%+v", info)
}
