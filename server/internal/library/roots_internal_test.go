package library

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"protoflix/server/internal/platform/mounts"
)

// V2, catalogue: the folder choice starts from the disks, with their name
// and size, rather than from /mnt or /srv.
func TestRootsAreTheDisks(t *testing.T) {
	defer func(f func() []mounts.Mount) { listMounts = f }(listMounts)
	if runtime.GOOS == "windows" {
		sys := filepath.VolumeName(os.Getenv("SystemRoot")) + `\`
		listMounts = func() []mounts.Mount {
			return []mounts.Mount{{Point: sys, Label: "Windows", Total: 5e11, Free: 1e11}, {Point: `Z:\`, Label: "Films", Total: 4e12, Free: 2e12, Network: true}}
		}
		got := browseRoots("")
		if len(got) != 2 || got[0].path != sys || got[0].disk == nil || !got[0].disk.System || got[0].disk.Label != "Windows" ||
			got[1].disk == nil || got[1].disk.System || !got[1].disk.Network || got[1].disk.TotalBytes != 4e12 || got[1].disk.FreeBytes != 2e12 {
			t.Fatalf("drives: %+v", got)
		}
		return
	}
	listMounts = func() []mounts.Mount {
		return []mounts.Mount{
			{Point: "/mnt/films", Label: "Films", Total: 4e12, Free: 1e12},
			{Point: "/boot/efi", Total: 1e9},
			{Point: "/var/lib/docker", Total: 1e9},
			{Point: "/mnt/films", Label: "Films", Total: 4e12, Free: 1e12},
		}
	}
	got := browseRoots("")
	if got[0].path != "/" || (got[0].disk != nil && !got[0].disk.System) {
		t.Fatalf("root first: %+v", got[0])
	}
	if len(got) < 2 || got[1].path != "/mnt/films" || got[1].disk == nil || got[1].disk.Label != "Films" {
		t.Fatalf("the disk: %+v", got)
	}
	for _, r := range got[2:] {
		if r.path == "/mnt" || r.path == "/boot/efi" || r.path == "/var/lib/docker" || r.path == "/mnt/films" {
			t.Fatalf("offered: %s in %+v", r.path, got)
		}
	}
}
