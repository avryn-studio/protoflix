//go:build linux

package guardian

import (
	"os"
	"path/filepath"
	"testing"
)

// A fake /sys: sdb1 on sdb, md0 (RAID 1) on sdc and sdd, dm-0 (LVM) on sde
// and sdf.
func fakeSys(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	devs := filepath.Join(root, "devices")
	mk := func(p, content string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := func(target, name string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(target, name); err != nil {
			t.Fatal(err)
		}
	}
	disk := func(name, model, serial string) string {
		d := filepath.Join(devs, "usb1", name)
		mk(filepath.Join(d, "device", "model"), model+"\n")
		mk(filepath.Join(d, "device", "vendor"), "ATA     \n")
		mk(filepath.Join(d, "device", "ioerr_cnt"), "0x2\n")
		if serial != "" {
			mk(filepath.Join(d, "device", "serial"), serial+"\n")
		}
		mk(filepath.Join(d, "size"), "7814037168\n")
		mk(filepath.Join(d, "queue", "rotational"), "1\n")
		mk(filepath.Join(d, "removable"), "0\n")
		mk(filepath.Join(d, "ro"), "0\n")
		link(d, filepath.Join(root, "class", "block", name))
		return d
	}
	sdb := disk("sdb", "WDC WD40EFRX", "")
	mk(filepath.Join(sdb, "sdb1", "partition"), "1\n")
	link(filepath.Join(sdb, "sdb1"), filepath.Join(root, "class", "block", "sdb1"))
	link(filepath.Join(sdb, "sdb1"), filepath.Join(root, "dev", "block", "8:17"))
	for _, n := range []string{"sdc", "sdd", "sde", "sdf"} {
		disk(n, "ST4000", "")
	}
	virt := func(name string, slaves []string, level string) {
		d := filepath.Join(devs, "virtual", "block", name)
		for _, s := range slaves {
			link(filepath.Join(root, "class", "block", s), filepath.Join(d, "slaves", s))
		}
		if level != "" {
			mk(filepath.Join(d, "md", "level"), level+"\n")
			mk(filepath.Join(d, "md", "degraded"), "1\n")
		}
		mk(filepath.Join(d, "ro"), "0\n")
		link(d, filepath.Join(root, "class", "block", name))
	}
	virt("md0", []string{"sdc", "sdd"}, "raid1")
	virt("dm-0", []string{"sde", "sdf"}, "")
	virt("dm-1", []string{"md0"}, "") // dm-crypt on the RAID
	return root
}

func TestResolveSysfs(t *testing.T) {
	sysRoot = fakeSys(t)
	defer func() { sysRoot = "/sys" }()
	if l, r, _, _ := resolve("sdb1", 0); len(l) != 1 || l[0] != "sdb" || r {
		t.Fatalf("partition: %v %v", l, r)
	}
	if l, r, lv, dg := resolve("md0", 0); len(l) != 2 || !r || lv != "raid1" || dg != 1 {
		t.Fatalf("raid1: %v %v %s %d", l, r, lv, dg)
	}
	if l, r, _, _ := resolve("dm-0", 0); len(l) != 2 || r {
		t.Fatalf("lvm on two disks: %v %v", l, r)
	}
	if l, r, _, _ := resolve("dm-1", 0); len(l) != 2 || !r {
		t.Fatalf("dm-crypt on raid1: %v %v", l, r)
	}
	if name, err := blockName("8:17"); err != nil || name != "sdb1" {
		t.Fatalf("block name: %q %v", name, err)
	}
	d := diskInfo("sdb", map[string][]string{"sdb": {"wwn-0x50014ee2b5", "ata-WDC_WD40EFRX_WD-WCC4E1234567"}})
	if d.Key != "id:ata-WDC_WD40EFRX_WD-WCC4E1234567" || d.Model != "WDC WD40EFRX" || !d.Rotational || d.SizeBytes != 7814037168*512 ||
		d.IOErrors == nil || *d.IOErrors != 2 {
		t.Fatalf("disk info: %+v", d)
	}
}

func TestMountOf(t *testing.T) {
	p := filepath.Join(t.TempDir(), "mountinfo")
	if err := os.WriteFile(p, []byte(`27 1 259:11 / / rw,noatime shared:1 - ext4 /dev/root rw,errors=remount-ro
40 27 8:17 / /mnt/films rw,relatime shared:5 - ext4 /dev/sdb1 rw
41 27 8:17 /series /mnt/media\040series ro,relatime shared:6 - ext4 /dev/sdb1 ro
42 27 8:17 / /srv/media ro,nosuid,nodev,relatime shared:8 - ext4 /dev/sdb1 rw
50 27 0:51 / /mnt/nas rw,relatime shared:7 - cifs //nas/films rw,vers=3.1.1
`), 0o644); err != nil {
		t.Fatal(err)
	}
	mountInfoPath = p
	defer func() { mountInfoPath = "/proc/self/mountinfo" }()
	m, err := mountOf("/mnt/media series/Les Revenants", 8, 17)
	if err != nil || m.point != "/mnt/media series" || !m.readOnly || m.source != "/dev/sdb1" {
		t.Fatalf("bind mount: %+v %v", m, err)
	}
	if m, err := mountOf("/mnt/films/Heat", 8, 17); err != nil || m.point != "/mnt/films" || m.readOnly {
		t.Fatalf("films: %+v %v", m, err)
	}
	// ReadOnlyPaths= or ProtectSystem=strict: the service sees the mount ro, the disk is not.
	if m, err := mountOf("/srv/media/Heat", 8, 17); err != nil || m.point != "/srv/media" || m.readOnly {
		t.Fatalf("sandboxed mount taken for a read-only disk: %+v %v", m, err)
	}
	if m, err := mountOf("/mnt/nas/x", 0, 51); err != nil || !networkFS[m.fstype] || m.source != "//nas/films" {
		t.Fatalf("share: %+v %v", m, err)
	}
}

// On the real machine: the root file system resolves to something.
func TestLocateThisSystem(t *testing.T) {
	v, err := locateSystem("/")
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("/: %+v", v)
	if v.Key == "" || !v.SpaceKnown || v.MountPoint != "/" {
		t.Fatalf("root: %+v", v)
	}
}
