//go:build unix

package mediaexec

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"testing"
)

// A job's folder is the server's and the service's group's only, when the
// socket is kept to a group; without one, others may write but not list.
func TestJobFolderOpenToTheServiceOnly(t *testing.T) {
	dir := t.TempDir()
	sock := filepath.Join(t.TempDir(), "s")
	l, err := Listen(sock, os.Getgid())
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	if g := socketGroup(sock); g != os.Getgid() {
		t.Fatalf("socket group %d", g)
	}
	if info, _ := os.Stat(sock); info.Mode().Perm() != 0o660 {
		t.Errorf("socket mode %v", info.Mode().Perm())
	}
	shareFolder(dir, socketGroup(sock))
	if info, _ := os.Stat(dir); info.Mode().Perm() != 0o770 {
		t.Errorf("with a group: %v", info.Mode().Perm())
	}
	open := filepath.Join(t.TempDir(), "open")
	l2, err := Listen(open, -1)
	if err != nil {
		t.Fatal(err)
	}
	defer l2.Close()
	if g := socketGroup(open); g != -1 {
		t.Fatalf("open socket: group %d", g)
	}
	shareFolder(dir, -1)
	if info, _ := os.Stat(dir); info.Mode().Perm() != 0o733 {
		t.Errorf("without a group: %v", info.Mode().Perm())
	}
}

// In the media service, the launcher gets the job's folder as its last
// inherited descriptor, and no path of the service's /proc.
func TestServiceEngineGetsItsFolderByDescriptor(t *testing.T) {
	old := current.Load()
	t.Cleanup(func() { current.Store(old) })
	current.Store(&config{launcher: "/opt/p/protoflix-engine", scratch: t.TempDir()})
	folder, err := os.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer folder.Close()
	input, err := os.Open(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	cmd := exec.Command("/bin/sh", "-c", "true")
	cmd.ExtraFiles = []*os.File{input}
	if !confineIn(cmd, folder) {
		t.Fatal("not confined")
	}
	if len(cmd.ExtraFiles) != 2 || cmd.ExtraFiles[1] != folder || cmd.Dir != "" {
		t.Fatalf("files %v, dir %q", cmd.ExtraFiles, cmd.Dir)
	}
	fd := ""
	for i, a := range cmd.Args {
		if a == "--data" {
			t.Errorf("a data path: %v", cmd.Args)
		}
		if a == "--data-fd" && i+1 < len(cmd.Args) {
			fd = cmd.Args[i+1]
		}
	}
	if fd != strconv.Itoa(4) {
		t.Errorf("data fd %q in %v", fd, cmd.Args)
	}
}
