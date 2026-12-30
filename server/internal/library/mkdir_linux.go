package library

import (
	"io/fs"
	"os"
	"runtime"
	"syscall"

	"golang.org/x/sys/unix"
)

// makeDir makes a folder with exactly these rights. The service's umask would
// close it to whoever files films by hand, and chmod cannot put it right: the
// packaged unit (RestrictSUIDSGID) refuses to say the setgid bit again, which
// shared folders pass on. So the umask is lifted, for one thread that has it
// for itself and ends there: the rest of the server keeps its own.
func makeDir(dir *os.Root, name string, perm fs.FileMode) error {
	done := make(chan error, 1)
	go func() {
		runtime.LockOSThread() // never unlocked: the thread goes with the goroutine
		if err := unix.Unshare(unix.CLONE_FS); err != nil {
			done <- makeDirThenOpen(dir, name, perm) // a container may refuse it, and lets chmod through
			return
		}
		syscall.Umask(0)
		done <- dir.Mkdir(name, perm)
	}()
	return <-done
}

func makeDirThenOpen(dir *os.Root, name string, perm fs.FileMode) error {
	if err := dir.Mkdir(name, perm); err != nil {
		return err
	}
	if st, err := dir.Stat(name); err == nil { // the setgid bit it was given goes if left out
		_ = dir.Chmod(name, perm|st.Mode()&fs.ModeSetgid)
	}
	return nil
}
