//go:build linux

package mounts

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// Variables so tests can point them at a fake tree.
var (
	mountInfoPath = "/proc/self/mountinfo"
	byLabelDir    = "/dev/disk/by-label"
	statfs        = func(path string) (total, free int64, ok bool) { return space(path) }
)

// pseudoFS hold no files of anyone's: kernel views, memory, images, layers.
var pseudoFS = map[string]bool{"proc": true, "sysfs": true, "tmpfs": true, "devtmpfs": true, "devpts": true, "cgroup": true,
	"cgroup2": true, "securityfs": true, "pstore": true, "bpf": true, "debugfs": true, "tracefs": true, "mqueue": true,
	"hugetlbfs": true, "configfs": true, "fusectl": true, "autofs": true, "overlay": true, "squashfs": true, "nsfs": true,
	"efivarfs": true, "binfmt_misc": true, "rpc_pipefs": true, "ramfs": true, "selinuxfs": true, "fuse.gvfsd-fuse": true,
	"fuse.portal": true, "fuse.lxcfs": true, "iso9660": true, "udf": true, "shm": true, "nfsd": true}

// networkFS are file systems served by another machine.
var networkFS = map[string]bool{"nfs": true, "nfs4": true, "cifs": true, "smb3": true, "smbfs": true, "fuse.sshfs": true,
	"ceph": true, "glusterfs": true, "fuse.glusterfs": true, "9p": true, "afs": true, "davfs": true, "fuse.rclone": true}

func list() []Mount {
	f, err := os.Open(mountInfoPath)
	if err != nil {
		return nil
	}
	defer f.Close()
	labels := deviceLabels()
	var all []entry
	at := map[string]int{}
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
		if sep < 6 || len(fields) < sep+3 {
			continue
		}
		point, fstype, source := unescape(fields[4]), fields[sep+1], unescape(fields[sep+2])
		if point == "/" || pseudoFS[fstype] {
			continue
		}
		total, free, ok := statfs(point)
		if !ok || total == 0 {
			continue
		}
		if st, err := os.Stat(point); err != nil || !st.IsDir() { // a file bound in (/etc/hosts in a container)
			continue
		}
		m := Mount{Point: point, FSType: fstype, Total: total, Free: free, Network: networkFS[fstype]}
		// A folder of a disk bound elsewhere (root not "/"): not the disk, so not its name.
		if real, err := filepath.EvalSymlinks(source); err == nil && fields[3] == "/" {
			m.Label = labels[real]
		}
		e := entry{m, fields[2], fields[3] != "/"}
		if i, seen := at[point]; seen { // mounted over: the last one is what is seen
			all[i] = e
			continue
		}
		at[point] = len(all)
		all = append(all, e)
	}
	// The folders of a disk bound elsewhere go when the disk itself is offered: it holds them.
	whole := map[string]bool{}
	for _, e := range all {
		if !e.bound {
			whole[e.device] = true
		}
	}
	var out []Mount
	for _, e := range all {
		if e.bound && whole[e.device] {
			continue
		}
		out = append(out, e.Mount)
	}
	return out
}

// entry is a mount as read, with its device (maj:min) and whether it binds
// a folder of that device rather than the whole of it.
type entry struct {
	Mount
	device string
	bound  bool
}

// deviceLabels maps a device (/dev/sdb1) to its volume label.
func deviceLabels() map[string]string {
	out := map[string]string{}
	entries, err := os.ReadDir(byLabelDir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		real, err := filepath.EvalSymlinks(filepath.Join(byLabelDir, e.Name()))
		if err != nil {
			continue
		}
		out[real] = unescapeLabel(e.Name())
	}
	return out
}

func space(path string) (total, free int64, ok bool) {
	var fs unix.Statfs_t
	if unix.Statfs(path, &fs) != nil {
		return 0, 0, false
	}
	return int64(fs.Blocks) * int64(fs.Bsize), int64(fs.Bavail) * int64(fs.Bsize), true
}

// unescape undoes the octal escapes of mountinfo (\040 for a space).
func unescape(s string) string {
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

// unescapeLabel undoes udev's \x20 escapes in /dev/disk/by-label.
func unescapeLabel(s string) string {
	if !strings.Contains(s, `\x`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && s[i+1] == 'x' {
			if n, err := strconv.ParseUint(s[i+2:i+4], 16, 8); err == nil {
				b.WriteByte(byte(n))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
