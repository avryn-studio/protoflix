//go:build linux

package mounts

import (
	"os"
	"path/filepath"
	"testing"
)

func TestListKeepsDisksAndShares(t *testing.T) {
	dir := t.TempDir()
	films, music, share := filepath.Join(dir, "Mes films"), filepath.Join(dir, "musique"), filepath.Join(dir, "nas")
	// A folder of the films disk bound elsewhere; a folder bound in from a disk not mounted here (Docker).
	bound, docker := filepath.Join(dir, "series"), filepath.Join(dir, "media")
	hosts := filepath.Join(dir, "hosts")
	for _, d := range []string{films, music, share, bound, docker} {
		if err := os.Mkdir(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(hosts, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	dev := filepath.Join(dir, "sdb1")
	if err := os.WriteFile(dev, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	byLabelDir = filepath.Join(dir, "by-label")
	if err := os.Mkdir(byLabelDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(dev, filepath.Join(byLabelDir, `Films\x20HD`)); err != nil {
		t.Fatal(err)
	}
	esc := func(s string) string { // as the kernel writes a space
		out := ""
		for _, r := range s {
			if r == ' ' {
				out += `\040`
			} else {
				out += string(r)
			}
		}
		return out
	}
	info := "22 1 8:1 / / rw - ext4 /dev/sda1 rw\n" +
		"23 22 0:5 / /proc rw - proc proc rw\n" +
		"24 22 0:6 / /dev/shm rw - tmpfs tmpfs rw\n" +
		"30 22 8:17 / " + esc(films) + " rw - ext4 " + dev + " rw\n" +
		"31 22 8:33 / " + music + " rw - btrfs /dev/sdc1 rw\n" +
		"32 22 0:50 / " + share + " rw - nfs4 nas:/films rw\n" +
		"33 22 8:1 /etc/hosts " + hosts + " rw - ext4 /dev/sda1 rw\n" +
		"34 22 0:51 / " + filepath.Join(dir, "empty") + " rw - ext4 /dev/sdd1 rw\n" +
		"35 22 8:17 /series " + bound + " rw - ext4 " + dev + " rw\n" +
		"36 22 8:49 /films " + docker + " rw - ext4 " + dev + " rw\n"
	mountInfoPath = filepath.Join(dir, "mountinfo")
	if err := os.WriteFile(mountInfoPath, []byte(info), 0o644); err != nil {
		t.Fatal(err)
	}
	statfs = func(path string) (int64, int64, bool) {
		if path == filepath.Join(dir, "empty") {
			return 0, 0, false
		}
		return 4e12, 1e12, true
	}
	got := List()
	if len(got) != 4 {
		t.Fatalf("mounts: %+v", got)
	}
	if m := got[0]; m.Point != films || m.Label != "Films HD" || m.FSType != "ext4" || m.Total != 4e12 || m.Free != 1e12 || m.Network {
		t.Fatalf("labelled disk: %+v", m)
	}
	if m := got[1]; m.Point != music || m.Label != "" {
		t.Fatalf("unlabelled disk: %+v", m)
	}
	if m := got[2]; m.Point != share || !m.Network {
		t.Fatalf("share: %+v", m)
	}
	// The bound folder of the films disk is left out: the disk holds it. A folder bound in alone
	// stays, without the name of a disk it is only a part of.
	if m := got[3]; m.Point != docker || m.Label != "" {
		t.Fatalf("bound folder: %+v", m)
	}
}
