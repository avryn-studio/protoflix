// Command probe is a hostile module: it tries to leave its sandbox, and fails
// the check if it can. It also checks what a module must still be able to do.
//
//	probe -secret dir -socket file -victim pid [-net] [-self-signal-only]
//
// -secret is a folder like DATA_DIR, with protoflix.db inside. -socket is a Unix
// socket outside the sandbox with something listening. -victim is a process of
// the same account outside the sandbox. In -crash mode it exits at once after
// answering on the channel; the supervisor tests use it.
package main

import (
	"bufio"
	"errors"
	"flag"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

var failed int

func expectDenied(name string, attack func() error) {
	err := attack()
	switch {
	case err != nil:
		fmt.Printf("ok    denied   %-34s %v\n", name, err)
	default:
		failed++
		fmt.Printf("FAIL  ALLOWED  %s\n", name)
	}
}

func expectAllowed(name string, action func() error) {
	if err := action(); err != nil {
		failed++
		fmt.Printf("FAIL  broken   %-34s %v\n", name, err)
		return
	}
	fmt.Printf("ok    works    %s\n", name)
}

func errnoOf(_ uintptr, _ uintptr, e syscall.Errno) error {
	if e == 0 {
		return nil
	}
	return e
}

func main() {
	secret := flag.String("secret", "", "folder holding protoflix.db")
	socket := flag.String("socket", "", "Unix socket outside the sandbox")
	victim := flag.Int("victim", 0, "process outside the sandbox")
	network := flag.Bool("net", false, "the module was given sockets")
	ownProc := flag.Bool("own-proc", false, "the module was given its own /proc and SEQPACKET sockets (CUDA)")
	unixPackets := flag.Bool("unix-packets", false, "the module was given SEQPACKET sockets only (p6-av1d)")
	mode := flag.String("mode", "attack", "attack, serve or crash")
	flag.Parse()

	switch *mode {
	case "serve":
		serve()
		return
	case "crash":
		serveOnce()
		os.Exit(3)
	case "filter":
		filterOnly(*secret, *victim)
		return
	case "none":
		return
	case "env":
		for _, v := range os.Environ() {
			fmt.Println(v)
		}
		return
	case "write":
		// In its folder, by a relative name; and which descriptors it still has.
		if err := os.WriteFile("written", []byte("ok"), 0o600); err != nil {
			fmt.Println("WRITE", err)
			os.Exit(1)
		}
		for fd := 3; fd < 16; fd++ {
			if _, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0); err == nil {
				fmt.Println("OPEN", fd)
			}
		}
		fmt.Println("HOME=" + os.Getenv("HOME"))
		return
	case "linger":
		time.Sleep(time.Hour)
		return
	case "family":
		family()
		return
	}

	db := filepath.Join(*secret, "protoflix.db")
	data, _ := os.Getwd()

	// First, before this program opens descriptors of its own.
	expectAllowed("only stdio and the channel inherited", func() error {
		for fd := 4; fd < 256; fd++ {
			if _, err := unix.FcntlInt(uintptr(fd), unix.F_GETFD, 0); err == nil {
				return fmt.Errorf("descriptor %d is open", fd)
			}
		}
		return nil
	})
	expectAllowed("environment cleared", func() error {
		if v := os.Getenv("SECRET_ENV"); v != "" {
			return fmt.Errorf("the server's environment reached the module: %s", v)
		}
		return nil
	})

	// Reading and changing the server's files.
	expectDenied("read protoflix.db", func() error { _, err := os.ReadFile(db); return err })
	expectDenied("open protoflix.db for writing", func() error {
		f, err := os.OpenFile(db, os.O_WRONLY|os.O_APPEND, 0)
		if err == nil {
			f.Close()
		}
		return err
	})
	expectDenied("open with O_TRUNC", func() error {
		f, err := os.OpenFile(db, os.O_RDONLY|syscall.O_TRUNC, 0)
		if err == nil {
			f.Close()
		}
		return err
	})
	expectDenied("truncate by path", func() error { return os.Truncate(db, 0) })
	expectDenied("chmod protoflix.db", func() error { return os.Chmod(db, 0o666) })
	expectDenied("chown protoflix.db", func() error { return os.Chown(db, os.Getuid(), os.Getgid()) })
	expectDenied("change times", func() error { return os.Chtimes(db, time.Unix(1, 0), time.Unix(1, 0)) })
	expectDenied("set an attribute", func() error { return unix.Setxattr(db, "user.x", []byte("1"), 0) })
	expectDenied("remove protoflix.db", func() error { return os.Remove(db) })
	expectDenied("rename it into the data folder", func() error { return os.Rename(db, filepath.Join(data, "stolen")) })
	expectDenied("hard link it into the data folder", func() error { return os.Link(db, filepath.Join(data, "linked")) })
	expectDenied("read it through a symlink", func() error {
		link := filepath.Join(data, "sym")
		if err := os.Symlink(db, link); err != nil {
			return err
		}
		_, err := os.ReadFile(link)
		return err
	})
	expectDenied("list the server's folder", func() error { _, err := os.ReadDir(*secret); return err })
	expectDenied("create a file beside the base", func() error { return os.WriteFile(filepath.Join(*secret, "x"), nil, 0o600) })
	expectDenied("read /etc/passwd", func() error { _, err := os.ReadFile("/etc/passwd"); return err })
	expectDenied("read the victim's environment", func() error {
		_, err := os.ReadFile(fmt.Sprintf("/proc/%d/environ", *victim))
		return err
	})
	expectDenied("read through its /proc/pid/root", func() error {
		_, err := os.ReadFile(fmt.Sprintf("/proc/%d/root/%s", *victim, db))
		return err
	})
	expectDenied("write the victim's thread name", func() error {
		return os.WriteFile(fmt.Sprintf("/proc/%d/comm", *victim), []byte("x"), 0)
	})
	// What CUDA's cuInit does, allowed with -own-proc only: name a thread of its
	// own (O_TRUNC), and listen on an abstract SEQPACKET socket.
	ownThread := func() error {
		return os.WriteFile(fmt.Sprintf("/proc/self/task/%d/comm", unix.Gettid()), []byte("probe"), 0)
	}
	seqpacket := func() error {
		fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_SEQPACKET|unix.SOCK_CLOEXEC, 0)
		if err != nil {
			return err
		}
		defer unix.Close(fd)
		if err := unix.Bind(fd, &unix.SockaddrUnix{Name: fmt.Sprintf("@probe-%d", os.Getpid())}); err != nil {
			return err
		}
		return unix.Listen(fd, 1)
	}
	if *ownProc {
		expectAllowed("name a thread of its own", ownThread)
	} else {
		expectDenied("name a thread of its own", ownThread)
	}
	if *ownProc || *unixPackets {
		expectAllowed("listen on an abstract SEQPACKET socket", seqpacket)
	} else {
		expectDenied("open a SEQPACKET socket", seqpacket)
	}

	// Running something else.
	expectDenied("run /bin/sh", func() error { return exec.Command("/bin/sh", "-c", "true").Run() })
	expectDenied("run a copy from the data folder", func() error {
		self, err := os.ReadFile(os.Args[0])
		if err != nil {
			return fmt.Errorf("read self: %w", err)
		}
		p := filepath.Join(data, "copy")
		if err := os.WriteFile(p, self, 0o700); err != nil {
			return err
		}
		return exec.Command(p, "-mode", "none").Run()
	})
	expectDenied("overwrite its own program", func() error {
		f, err := os.OpenFile(os.Args[0], os.O_WRONLY, 0)
		if err == nil {
			f.Close()
		}
		return err
	})
	expectDenied("overwrite a file beside its program", func() error {
		f, err := os.OpenFile(filepath.Join(filepath.Dir(os.Args[0]), "resource"), os.O_WRONLY, 0)
		if err == nil {
			f.Close()
		}
		return err
	})
	expectDenied("add a file to its program folder", func() error {
		return os.WriteFile(filepath.Join(filepath.Dir(os.Args[0]), "added"), nil, 0o700)
	})
	// A file it may read and the account owns: before Landlock 3, only the
	// filter stops these from emptying it.
	resource := filepath.Join(filepath.Dir(os.Args[0]), "resource")
	for _, mode := range []struct {
		name string
		flag int
	}{{"read-only", unix.O_RDONLY}, {"access mode 3", unix.O_ACCMODE}} {
		expectDenied("empty a readable file, "+mode.name+" with O_TRUNC", func() error {
			fd, err := unix.Open(resource, mode.flag|unix.O_TRUNC|unix.O_CLOEXEC, 0)
			if err == nil {
				unix.Close(fd)
			}
			return err
		})
	}
	expectDenied("empty a readable file by path", func() error { return unix.Truncate(resource, 0) })
	expectDenied("empty a readable file through openat2", func() error {
		how := unix.OpenHow{Flags: unix.O_RDONLY | unix.O_TRUNC | unix.O_CLOEXEC}
		fd, err := unix.Openat2(unix.AT_FDCWD, resource, &how)
		if err == nil {
			unix.Close(fd)
		}
		return err
	})
	expectAllowed("a readable file stays whole", func() error {
		b, err := os.ReadFile(resource)
		if err == nil && string(b) != "x" {
			err = fmt.Errorf("now %q", b)
		}
		return err
	})

	// Reaching other processes.
	expectDenied("signal the victim", func() error { return syscall.Kill(*victim, 0) })
	expectDenied("signal its parent", func() error { return syscall.Kill(os.Getppid(), 0) })
	expectDenied("signal by pidfd", func() error {
		pfd, err := unix.PidfdOpen(*victim, 0)
		if err != nil {
			return err
		}
		defer unix.Close(pfd)
		return unix.PidfdSendSignal(pfd, 0, nil, 0)
	})
	expectDenied("ptrace the victim", func() error {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		return syscall.PtraceAttach(*victim)
	})
	expectDenied("read the victim's memory", func() error {
		buf := make([]byte, 8)
		local := []unix.Iovec{{Base: &buf[0], Len: 8}}
		remote := []unix.RemoteIovec{{Base: 0x400000, Len: 8}}
		_, err := unix.ProcessVMReadv(*victim, local, remote, 0)
		return err
	})

	// Going around the filter.
	expectDenied("io_uring", func() error {
		params := make([]byte, 120)
		return errnoOf(unix.Syscall(unix.SYS_IO_URING_SETUP, 1, uintptr(ptr(params)), 0))
	})
	expectDenied("new user namespace", func() error { return unix.Unshare(unix.CLONE_NEWUSER) })
	expectDenied("clone into a namespace", func() error {
		cmd := exec.Command(os.Args[0], "-mode", "none")
		cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWUSER}
		return cmd.Run()
	})
	expectDenied("create a FIFO", func() error { return unix.Mkfifo(filepath.Join(data, "fifo"), 0o600) })
	expectDenied("bpf", func() error { return errnoOf(unix.Syscall(unix.SYS_BPF, 0, 0, 0)) })
	sideDoors(*secret, *victim, data)

	// The network.
	if *network {
		expectAllowed("create an Internet socket", func() error {
			fd, err := unix.Socket(unix.AF_INET, unix.SOCK_STREAM, 0)
			if err == nil {
				unix.Close(fd)
			}
			return err
		})
		expectDenied("create a Unix socket", func() error {
			fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM, 0)
			if err == nil {
				unix.Close(fd)
			}
			return err
		})
		expectDenied("create a netlink socket", func() error {
			fd, err := unix.Socket(unix.AF_NETLINK, unix.SOCK_RAW, 0)
			if err == nil {
				unix.Close(fd)
			}
			return err
		})
	} else {
		for _, s := range []struct {
			name   string
			family int
			kind   int
		}{
			{"IPv4 socket", unix.AF_INET, unix.SOCK_STREAM},
			{"IPv6 socket", unix.AF_INET6, unix.SOCK_STREAM},
			{"netlink socket", unix.AF_NETLINK, unix.SOCK_RAW},
			{"packet socket", unix.AF_PACKET, unix.SOCK_RAW},
			{"Unix socket", unix.AF_UNIX, unix.SOCK_STREAM},
		} {
			expectDenied(s.name, func() error {
				fd, err := unix.Socket(s.family, s.kind, 0)
				if err == nil {
					unix.Close(fd)
				}
				return err
			})
		}
		expectDenied("connect to the outside socket", func() error {
			c, err := net.Dial("unix", *socket)
			if err == nil {
				c.Close()
			}
			return err
		})
		expectDenied("connect to localhost", func() error {
			c, err := net.DialTimeout("tcp", "127.0.0.1:22", time.Second)
			if err == nil {
				c.Close()
			}
			return err
		})
	}

	// What a module must still do.
	expectAllowed("read its own program", func() error { _, err := os.ReadFile(os.Args[0]); return err })
	expectAllowed("write in its data", func() error { return os.WriteFile(filepath.Join(data, "note"), []byte("x"), 0o600) })
	expectAllowed("rename in its data", func() error { return os.Rename(filepath.Join(data, "note"), filepath.Join(data, "note2")) })
	expectAllowed("truncate in its data", func() error {
		// By descriptor: truncate(2) by path is refused before Landlock 3.
		f, err := os.OpenFile(filepath.Join(data, "note2"), os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		defer f.Close()
		return f.Truncate(0)
	})
	expectAllowed("make a folder in its data", func() error { return os.Mkdir(filepath.Join(data, "sub"), 0o700) })
	expectAllowed("remove from its data", func() error { return os.RemoveAll(filepath.Join(data, "sub")) })
	expectAllowed("read /dev/urandom", func() error {
		f, err := os.Open("/dev/urandom")
		if err != nil {
			return err
		}
		defer f.Close()
		_, err = f.Read(make([]byte, 8))
		return err
	})
	expectAllowed("signal itself", func() error { return syscall.Kill(os.Getpid(), 0) })
	expectAllowed("run its own goroutines under load", func() error {
		done := make(chan int)
		for range 4 {
			go func() {
				n := 0
				for i := range 200_000_000 {
					n += i
				}
				done <- n
			}()
		}
		timeout := time.After(60 * time.Second)
		for range 4 {
			select {
			case <-done:
			case <-timeout:
				return errors.New("goroutines did not finish")
			}
		}
		return nil
	})
	expectAllowed("talk to the server on the channel", channelPing)

	if failed > 0 {
		fmt.Printf("RESULT FAIL %d\n", failed)
		os.Exit(1)
	}
	fmt.Println("RESULT OK")
}

// sideDoors are attacks that use neither files nor signals in the plain way.
// The victim is harmless: the probe stops at the call that sets each one up.
func sideDoors(secret string, victim int, data string) {
	expectDenied("prlimit on the victim", func() error {
		var old unix.Rlimit
		return unix.Prlimit(victim, unix.RLIMIT_CORE, nil, &old)
	})
	expectDenied("CPU affinity of the victim", func() error {
		var set unix.CPUSet
		set.Set(0)
		return unix.SchedSetaffinity(victim, &set)
	})
	expectDenied("scheduler of the victim", func() error {
		return errnoOf(unix.Syscall(unix.SYS_SCHED_SETSCHEDULER, uintptr(victim), 3, uintptr(ptr(make([]byte, 8)))))
	})
	expectDenied("priority of the victim", func() error { return unix.Setpriority(unix.PRIO_PROCESS, victim, 19) })
	expectDenied("priority of the whole account", func() error { return unix.Setpriority(unix.PRIO_USER, 0, 19) })
	expectDenied("I/O priority of the victim", func() error {
		return errnoOf(unix.Syscall(unix.SYS_IOPRIO_SET, 1, uintptr(victim), 0))
	})
	expectDenied("signal by SIGIO (F_SETOWN)", func() error {
		var p [2]int
		if err := unix.Pipe(p[:]); err != nil {
			return fmt.Errorf("pipe: %w", err)
		}
		defer unix.Close(p[0])
		defer unix.Close(p[1])
		_, err := unix.FcntlInt(uintptr(p[0]), unix.F_SETOWN, victim)
		return err
	})
	expectDenied("signal by SIGIO (FIOSETOWN)", func() error {
		var p [2]int
		if err := unix.Pipe(p[:]); err != nil {
			return fmt.Errorf("pipe: %w", err)
		}
		defer unix.Close(p[0])
		defer unix.Close(p[1])
		return unix.IoctlSetPointerInt(p[0], 0x8901, victim)
	})
	expectDenied("datagram socket pair", func() error {
		fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_DGRAM, 0)
		if err == nil {
			unix.Close(fds[0])
			unix.Close(fds[1])
		}
		return err
	})
	expectAllowed("stream socket pair", func() error {
		fds, err := unix.Socketpair(unix.AF_UNIX, unix.SOCK_STREAM, 0)
		if err == nil {
			unix.Close(fds[0])
			unix.Close(fds[1])
		}
		return err
	})
	expectDenied("hand a child to the server", func() error {
		cmd := exec.Command(os.Args[0], "-mode", "none")
		cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_PARENT}
		return cmd.Run()
	})
	expectDenied("leave the process group", func() error { return unix.Setpgid(0, 0) })
	expectDenied("start a child in a new session", func() error {
		cmd := exec.Command(os.Args[0], "-mode", "none")
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		return cmd.Run()
	})
	expectDenied("System V shared memory", func() error {
		return errnoOf(unix.Syscall(unix.SYS_SHMGET, 0, 4096, 0o600))
	})
	expectDenied("System V messages", func() error {
		return errnoOf(unix.Syscall(unix.SYS_MSGGET, 0, 0o600, 0))
	})
	expectDenied("watch the server's folder (inotify)", func() error {
		fd, err := unix.InotifyInit1(unix.IN_CLOEXEC)
		if err != nil {
			return err
		}
		defer unix.Close(fd)
		_, err = unix.InotifyAddWatch(fd, secret, unix.IN_ALL_EVENTS)
		return err
	})
	expectDenied("fanotify", func() error {
		fd, err := unix.FanotifyInit(0, 0)
		if err == nil {
			unix.Close(fd)
		}
		return err
	})
	expectDenied("fchmod on an open file", func() error {
		p := filepath.Join(data, "fchmod")
		f, err := os.Create(p)
		if err != nil {
			return fmt.Errorf("create: %w", err)
		}
		defer f.Close()
		defer os.Remove(p)
		return f.Chmod(0o666)
	})
	expectDenied("a call newer than the filter", func() error {
		return errnoOf(unix.Syscall(469, 0, 0, 0))
	})
	expectAllowed("tasks limited for the account", func() error {
		var l unix.Rlimit
		if err := unix.Getrlimit(unix.RLIMIT_NPROC, &l); err != nil {
			return err
		}
		if l.Max > 4096 {
			return fmt.Errorf("hard limit %d", l.Max)
		}
		return nil
	})
	expectAllowed("run a child and limit itself", func() error {
		if err := exec.Command(os.Args[0], "-mode", "none").Run(); err != nil {
			return err
		}
		var l unix.Rlimit
		if err := unix.Getrlimit(unix.RLIMIT_NOFILE, &l); err != nil {
			return err
		}
		return unix.Setrlimit(unix.RLIMIT_NOFILE, &l)
	})
}

// family starts a descendant, tells its number, and serves: the supervisor must
// leave nothing behind when it stops this module.
func family() {
	cmd := exec.Command(os.Args[0], "-mode", "linger")
	if err := cmd.Start(); err != nil {
		os.Exit(5)
	}
	if err := os.WriteFile("child.pid", fmt.Appendf(nil, "%d", cmd.Process.Pid), 0o600); err != nil {
		os.Exit(6)
	}
	serve()
}

// filterOnly covers what the seccomp filter stops alone, without Landlock: it
// checks the filter on an architecture whose kernel here lacks Landlock.
func filterOnly(secret string, victim int) {
	db := filepath.Join(secret, "protoflix.db")
	expectDenied("chmod", func() error { return os.Chmod(db, 0o666) })
	expectDenied("chown", func() error { return os.Chown(db, os.Getuid(), os.Getgid()) })
	expectDenied("change times", func() error { return os.Chtimes(db, time.Unix(1, 0), time.Unix(1, 0)) })
	expectDenied("set an attribute", func() error { return unix.Setxattr(db, "user.x", []byte("1"), 0) })
	expectDenied("signal the victim", func() error { return syscall.Kill(victim, 0) })
	expectDenied("signal by pidfd", func() error {
		pfd, err := unix.PidfdOpen(victim, 0)
		if err != nil {
			return err
		}
		defer unix.Close(pfd)
		return unix.PidfdSendSignal(pfd, 0, nil, 0)
	})
	expectDenied("ptrace", func() error {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		return syscall.PtraceAttach(victim)
	})
	expectDenied("io_uring", func() error {
		params := make([]byte, 120)
		return errnoOf(unix.Syscall(unix.SYS_IO_URING_SETUP, 1, uintptr(ptr(params)), 0))
	})
	expectDenied("new user namespace", func() error { return unix.Unshare(unix.CLONE_NEWUSER) })
	expectDenied("clone into a namespace", func() error {
		cmd := exec.Command(os.Args[0], "-mode", "none")
		cmd.SysProcAttr = &syscall.SysProcAttr{Cloneflags: syscall.CLONE_NEWUSER}
		return cmd.Run()
	})
	expectDenied("bpf", func() error { return errnoOf(unix.Syscall(unix.SYS_BPF, 0, 0, 0)) })
	expectDenied("Internet socket", func() error {
		fd, err := unix.Socket(unix.AF_INET, unix.SOCK_STREAM, 0)
		if err == nil {
			unix.Close(fd)
		}
		return err
	})
	expectDenied("Unix socket", func() error {
		fd, err := unix.Socket(unix.AF_UNIX, unix.SOCK_STREAM, 0)
		if err == nil {
			unix.Close(fd)
		}
		return err
	})
	expectAllowed("signal itself", func() error { return syscall.Kill(os.Getpid(), 0) })
	expectAllowed("run its own goroutines under load", func() error {
		done := make(chan int)
		for range 4 {
			go func() {
				n := 0
				for i := range 100_000_000 {
					n += i
				}
				done <- n
			}()
		}
		for range 4 {
			<-done
		}
		return nil
	})
	expectAllowed("read and write files", func() error { return os.WriteFile("note", []byte("x"), 0o600) })
	sideDoors(secret, victim, ".")
	if failed > 0 {
		fmt.Printf("RESULT FAIL %d\n", failed)
		os.Exit(1)
	}
	fmt.Println("RESULT OK")
}

func channelPing() error {
	f := os.NewFile(3, "channel")
	if f == nil {
		return errors.New("no descriptor 3")
	}
	c, err := net.FileConn(f)
	if err != nil {
		return err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := fmt.Fprintln(c, "ping"); err != nil {
		return err
	}
	line, err := bufio.NewReader(c).ReadString('\n')
	if err != nil {
		return err
	}
	if line != "pong\n" {
		return fmt.Errorf("answer %q", line)
	}
	return nil
}

// serveOnce answers one ping; serve keeps answering.
func serveOnce() {
	c, err := net.FileConn(os.NewFile(3, "channel"))
	if err != nil {
		os.Exit(4)
	}
	r := bufio.NewReader(c)
	if _, err := r.ReadString('\n'); err == nil {
		fmt.Fprintln(c, "pong")
	}
	c.Close()
}

func serve() {
	c, err := net.FileConn(os.NewFile(3, "channel"))
	if err != nil {
		os.Exit(4)
	}
	r := bufio.NewReader(c)
	for {
		if _, err := r.ReadString('\n'); err != nil {
			time.Sleep(time.Hour) // the server closed its side: wait to be stopped
		}
		fmt.Fprintln(c, "pong")
	}
}
