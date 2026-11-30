//go:build linux

package guardian

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// What Linux shows to an unprivileged process (ADR 0032 §5). Variables so
// tests can point them at a fake tree.
var (
	mountInfoPath = "/proc/self/mountinfo"
	sysRoot       = "/sys"
	byIDDir       = "/dev/disk/by-id"
)

// networkFS are file systems served by another machine.
var networkFS = map[string]bool{"nfs": true, "nfs4": true, "cifs": true, "smb3": true, "smbfs": true, "fuse.sshfs": true,
	"ceph": true, "glusterfs": true, "fuse.glusterfs": true, "9p": true, "afs": true, "davfs": true, "fuse.rclone": true}

// redundantRAID are the md levels that survive one disk lost.
var redundantRAID = map[string]bool{"raid1": true, "raid4": true, "raid5": true, "raid6": true, "raid10": true}

// locateSystem finds the volume and disks of path.
func locateSystem(path string) (Volume, error) {
	var st unix.Stat_t
	if err := unix.Stat(path, &st); err != nil {
		return Volume{}, err
	}
	major, minor := unix.Major(uint64(st.Dev)), unix.Minor(uint64(st.Dev))
	m, err := mountOf(path, major, minor)
	if err != nil {
		return Volume{}, err
	}
	v := Volume{MountPoint: m.point, FSType: m.fstype, Device: m.source, ReadOnly: m.readOnly}
	var fs unix.Statfs_t
	if err := unix.Statfs(path, &fs); err == nil {
		v.Free, v.Total, v.SpaceKnown = int64(fs.Bavail)*int64(fs.Bsize), int64(fs.Blocks)*int64(fs.Bsize), true
	}
	if networkFS[m.fstype] {
		v.Kind, v.Key = KindNetwork, "net:"+m.source
		return v, nil
	}
	dev := fmt.Sprintf("%d:%d", major, minor)
	if _, err := os.Stat(filepath.Join(sysRoot, "dev", "block", dev)); err != nil && strings.HasPrefix(m.source, "/dev/") {
		// btrfs and others mount an anonymous device: the source names the disk.
		var ds unix.Stat_t
		if unix.Stat(m.source, &ds) == nil && ds.Mode&unix.S_IFMT == unix.S_IFBLK {
			dev = fmt.Sprintf("%d:%d", unix.Major(uint64(ds.Rdev)), unix.Minor(uint64(ds.Rdev)))
		}
	}
	name, err := blockName(dev)
	if err != nil {
		// FUSE (mergerfs), ZFS, overlay: the disks cannot be told.
		v.Kind, v.Key = KindVolume, "vol:"+m.fstype+":"+m.source
		return v, nil
	}
	ids := byIDNames()
	leaves, redundant, level, degraded := resolve(name, 0)
	v.Redundant, v.RaidLevel, v.Degraded = redundant, level, degraded
	v.Kind = KindDisk
	for _, l := range leaves {
		v.Disks = append(v.Disks, diskInfo(l, ids))
	}
	if len(v.Disks) == 0 {
		v.Kind, v.Key = KindVolume, "vol:"+m.fstype+":"+m.source
	} else {
		v.Key = v.Disks[0].Key
	}
	return v, nil
}

type mount struct {
	point, fstype, source string
	readOnly              bool
}

// mountOf returns the mount holding path among those of its device: the
// longest mount point that is a prefix of the path.
func mountOf(path string, major, minor uint32) (mount, error) {
	f, err := os.Open(mountInfoPath)
	if err != nil {
		return mount{}, err
	}
	defer f.Close()
	want := fmt.Sprintf("%d:%d", major, minor)
	abs, _ := filepath.Abs(path)
	var best mount
	found := false
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<10), 1<<20)
	for sc.Scan() {
		// id parent maj:min root mountpoint options [optional...] - fstype source superoptions
		fields := strings.Fields(sc.Text())
		sep := -1
		for i, x := range fields {
			if x == "-" {
				sep = i
				break
			}
		}
		if sep < 6 || len(fields) < sep+3 || fields[2] != want {
			continue
		}
		point := unescapeMount(fields[4])
		if !within(abs, point) || (found && len(point) <= len(best.point)) {
			continue
		}
		// Only the file system's own options say the disk is read-only: a
		// mount marked ro alone is the service's sandbox (ProtectSystem=strict,
		// ReadOnlyPaths), not a failing disk. An ext4 remounted ro after an
		// error changes its super options.
		best = mount{point: point, fstype: fields[sep+1], source: unescapeMount(fields[sep+2]),
			readOnly: hasOpt(fields[sep+3], "ro")}
		found = true
	}
	if err := sc.Err(); err != nil {
		return mount{}, err
	}
	if !found {
		return mount{}, errors.New("guardian: no mount for " + want)
	}
	return best, nil
}

func within(path, point string) bool {
	return point == "/" || path == point || strings.HasPrefix(path, strings.TrimSuffix(point, "/")+"/")
}

func hasOpt(opts, o string) bool {
	for _, x := range strings.Split(opts, ",") {
		if x == o {
			return true
		}
	}
	return false
}

// unescapeMount undoes the octal escapes of mountinfo (\040 for a space).
func unescapeMount(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) {
			if n, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// blockName returns the kernel name of a block device (sdb1, dm-0).
func blockName(dev string) (string, error) {
	p, err := filepath.EvalSymlinks(filepath.Join(sysRoot, "dev", "block", dev))
	if err != nil {
		return "", err
	}
	return filepath.Base(p), nil
}

func classBlock(name string) string { return filepath.Join(sysRoot, "class", "block", name) }

func readSys(p string) string {
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// resolve walks from a block device to its physical disks: a partition to
// its disk, a volume (LVM, md, dm-crypt) to its slaves.
func resolve(name string, depth int) (leaves []string, redundant bool, level string, degraded int) {
	if depth > 8 {
		return nil, false, "", 0
	}
	base := classBlock(name)
	if _, err := os.Stat(filepath.Join(base, "partition")); err == nil {
		real, err := filepath.EvalSymlinks(base)
		if err != nil {
			return nil, false, "", 0
		}
		return resolve(filepath.Base(filepath.Dir(real)), depth+1)
	}
	slaves, _ := os.ReadDir(filepath.Join(base, "slaves"))
	if len(slaves) == 0 {
		return []string{name}, false, "", 0
	}
	level = readSys(filepath.Join(base, "md", "level"))
	if level != "" {
		degraded, _ = strconv.Atoi(readSys(filepath.Join(base, "md", "degraded")))
	}
	all := true
	seen := map[string]bool{}
	for _, sl := range slaves {
		l, r, lv, dg := resolve(sl.Name(), depth+1)
		if level == "" && lv != "" {
			level, degraded = lv, dg
		}
		all = all && r
		for _, x := range l {
			if !seen[x] {
				seen[x] = true
				leaves = append(leaves, x)
			}
		}
	}
	// md RAID with redundancy, or a volume (dm-crypt, LVM) on redundant parts.
	redundant = redundantRAID[readSys(filepath.Join(base, "md", "level"))] || all
	return leaves, redundant, level, degraded
}

// diskInfo reads what anyone may read of a disk.
func diskInfo(name string, ids map[string][]string) Disk {
	base := classBlock(name)
	d := Disk{Name: name}
	d.Model = strings.TrimSpace(readSys(filepath.Join(base, "device", "vendor")) + " " + readSys(filepath.Join(base, "device", "model")))
	if m := readSys(filepath.Join(base, "device", "model")); d.Model == "" || strings.HasPrefix(strings.ToUpper(d.Model), "ATA ") {
		d.Model = m
	}
	d.Serial = readSys(filepath.Join(base, "device", "serial"))
	if n, err := strconv.ParseInt(readSys(filepath.Join(base, "size")), 10, 64); err == nil {
		d.SizeBytes = n * 512
	}
	d.Rotational = readSys(filepath.Join(base, "queue", "rotational")) == "1"
	d.Removable = readSys(filepath.Join(base, "removable")) == "1"
	d.ReadOnly = readSys(filepath.Join(base, "ro")) == "1"
	if s := readSys(filepath.Join(base, "device", "ioerr_cnt")); s != "" {
		if n, err := strconv.ParseInt(strings.TrimPrefix(s, "0x"), 16, 64); err == nil {
			d.IOErrors = &n
		}
	}
	d.Key = diskKey(name, ids[name], cleanWWID(readSys(filepath.Join(base, "wwid"))), cleanWWID(readSys(filepath.Join(base, "device", "wwid"))), d)
	return d
}

// diskKey names a disk so it is recognised after a reboot: its by-id name
// (model and serial), else its wwid, else model and serial, else its name.
func diskKey(name string, ids []string, wwid, devWWID string, d Disk) string {
	best := ""
	rank := func(s string) int {
		for i, p := range []string{"ata-", "nvme-", "usb-", "scsi-", "mmc-", "virtio-", "wwn-", "nvme-eui."} {
			if strings.HasPrefix(s, p) {
				if p == "nvme-" && strings.HasPrefix(s, "nvme-eui.") {
					return 7
				}
				return i
			}
		}
		return 9
	}
	for _, s := range ids {
		if best == "" || rank(s) < rank(best) || (rank(s) == rank(best) && s < best) {
			best = s
		}
	}
	switch {
	case best != "":
		return "id:" + best
	case wwid != "":
		return "wwid:" + wwid
	case devWWID != "":
		return "wwid:" + devWWID
	case d.Serial != "":
		return "serial:" + d.Model + ":" + d.Serial
	}
	return "dev:" + name
}

// cleanWWID drops the padding of a T10 identifier ("\0", spaces).
func cleanWWID(s string) string {
	return strings.Join(strings.Fields(strings.ReplaceAll(s, `\0`, " ")), " ")
}

// byIDNames maps a disk's kernel name to its /dev/disk/by-id names.
func byIDNames() map[string][]string {
	out := map[string][]string{}
	entries, err := os.ReadDir(byIDDir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if strings.Contains(e.Name(), "-part") {
			continue
		}
		t, err := os.Readlink(filepath.Join(byIDDir, e.Name()))
		if err != nil {
			continue
		}
		out[filepath.Base(t)] = append(out[filepath.Base(t)], e.Name())
	}
	return out
}
