//go:build windows

// Command protoflix-tray is the icon of ProtoFlix beside the clock of Windows
// (ADR 0075, §9): whether the server runs, its page, its folders, and stopping
// or starting it. The server is a service and has no desktop, hence a program of
// its own, which each person's session starts.
//
// It holds one right, given to whoever installed ProtoFlix: starting and stopping
// the server. The rest, and that too for another account, is asked of the setup
// program, for which Windows wants an administrator.
//
//	protoflix-tray.exe        the icon
//	protoflix-tray.exe open   starts the server if it is stopped, and opens its page
package main

import (
	"context"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"

	"protoflix/server/internal/platform/winapp"
)

func main() {
	self, err := os.Executable()
	if err != nil {
		return
	}
	h := pc{dir: filepath.Dir(self)}
	opening := make(chan struct{})
	if len(os.Args) > 1 && os.Args[1] == winapp.TrayOpen {
		go func() {
			defer close(opening)
			startAndOpen(h, answers, time.Minute)
		}()
	} else {
		close(opening)
	}
	// One in each session. Kept until this program ends.
	lock, err := windows.CreateMutex(nil, false, utf16(`Local\ProtoFlixTray`))
	if err != nil {
		<-opening // the icon is there already, and shows the server starting
		return
	}
	t := &tray{h: h, replaced: replacement(self)}
	if t.run() != nil {
		os.Exit(1)
	}
	if t.again {
		// An update put another program under this name.
		_ = windows.CloseHandle(lock)
		if p, err := os.StartProcess(self, []string{self}, &os.ProcAttr{}); err == nil {
			_ = p.Release()
		}
	}
}

// replacement says whether another program took the place of this one, which
// was moved aside while it ran.
func replacement(self string) func() bool {
	mine, err := os.Stat(self)
	if err != nil || !os.SameFile(mine, mine) { // reads which file it is, now
		return func() bool { return false }
	}
	return func() bool {
		now, err := os.Stat(self)
		return err == nil && !os.SameFile(mine, now)
	}
}

// host is what the icon does to this PC. The tests have a false one.
type host interface {
	state() winapp.State
	open()
	setup(args string)
	control(what string)
}

type pc struct{ dir string }

func (pc) state() winapp.State { return winapp.ServiceState(winapp.Service) }
func (p pc) open()             { launch("open", winapp.PageAddress(p.dir), "") }

// setup runs the setup program, which asks for an administrator by itself.
func (p pc) setup(args string) { launch("open", filepath.Join(p.dir, winapp.Admin), args) }

// control starts or stops the server, itself when this account may.
func (p pc) control(what string) {
	if u := winapp.ServiceState(winapp.ServiceUpdate); what != winapp.SetupStop && u != winapp.StateStopped && u != winapp.StateAbsent {
		return // an update is at work: it starts the server itself, once its database is whole
	}
	if err := control(what); err != nil {
		p.setup(what)
	}
}

func control(what string) error {
	if what != winapp.SetupStart {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if err := winapp.Stop(ctx, winapp.Service); err != nil || what == winapp.SetupStop {
			return err
		}
	}
	return winapp.Start(winapp.Service)
}

// startAndOpen opens the page once the server answers. It opens it at the end of
// the wait all the same: the browser then says what is wrong.
func startAndOpen(h host, answers func() bool, within time.Duration) {
	if s := h.state(); s == winapp.StateStopped || s == winapp.StateStopping {
		h.control(winapp.SetupStart)
	}
	for end := time.Now().Add(within); !answers() && time.Now().Before(end); {
		time.Sleep(250 * time.Millisecond)
	}
	h.open()
}

// answers says whether the server takes connections.
func answers() bool {
	self, err := os.Executable()
	if err != nil {
		return true
	}
	u, err := url.Parse(winapp.PageAddress(filepath.Dir(self)))
	if err != nil {
		return true
	}
	c, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", u.Port()), time.Second)
	if err != nil {
		return false
	}
	_ = c.Close()
	return true
}

func launch(verb, what, args string) {
	_ = windows.ShellExecute(0, utf16(verb), utf16(what), utf16(args), nil, windows.SW_SHOWNORMAL)
}
