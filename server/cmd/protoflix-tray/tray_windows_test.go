package main

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
	"unsafe"

	"protoflix/server/internal/platform/winapp"
)

type falsePC struct {
	states []winapp.State // one a look, the last one stays
	asked  []string
}

func (f *falsePC) state() winapp.State {
	s := f.states[0]
	if len(f.states) > 1 {
		f.states = f.states[1:]
	}
	return s
}
func (f *falsePC) open()            { f.asked = append(f.asked, "page") }
func (f *falsePC) setup(a string)   { f.asked = append(f.asked, a) }
func (f *falsePC) control(a string) { f.asked = append(f.asked, a) }

// Windows refuses the icon when the size is not the one it knows.
func TestIconDataIsWindowsOwn(t *testing.T) {
	if n := unsafe.Sizeof(iconData{}); n != 976 {
		t.Fatalf("NOTIFYICONDATAW is 976 bytes, not %d", n)
	}
}

func TestMenuFollowsTheServer(t *testing.T) {
	for _, c := range []struct {
		state winapp.State
		main  string // what the line in bold does
		asks  []string
	}{
		{winapp.StateRunning, "page", []string{"page", "folders", "restart", "stop", "stop"}}, // the last stop: quit
		{winapp.StateStopped, "start", []string{"start", "folders"}},
		{winapp.StateStarting, "", []string{"folders", "stop"}},
		{winapp.StateStopping, "", []string{"folders", "stop"}},
	} {
		pc := &falsePC{}
		tr := &tray{h: pc, now: c.state}
		list := tr.menu()
		main := ""
		for _, it := range list {
			if it.do == nil {
				continue
			}
			it.do()
			for tr.busy.Load() { // an order is given apart from the icon
				time.Sleep(time.Millisecond)
			}
			if it.main {
				main = pc.asked[len(pc.asked)-1]
			}
		}
		if main != c.main || !slices.Equal(pc.asked, c.asks) {
			t.Errorf("state %d: bold %q, asks %q", c.state, main, pc.asked)
		}
	}
}

// The shortcuts start a stopped server, wait for it, and open its page once.
func TestOpenStartsTheServer(t *testing.T) {
	for _, c := range []struct {
		state winapp.State
		asks  []string
	}{
		{winapp.StateStopped, []string{"start", "page"}},
		{winapp.StateRunning, []string{"page"}},
		{winapp.StateStarting, []string{"page"}},
	} {
		pc, looks := &falsePC{states: []winapp.State{c.state}}, 0
		startAndOpen(pc, func() bool { looks++; return looks > 2 }, time.Minute)
		if !slices.Equal(pc.asked, c.asks) || looks != 3 {
			t.Errorf("state %d: asks %q after %d looks", c.state, pc.asked, looks)
		}
	}
	pc := &falsePC{states: []winapp.State{winapp.StateRunning}}
	startAndOpen(pc, func() bool { return false }, 0)
	if !slices.Equal(pc.asked, []string{"page"}) {
		t.Errorf("a server that does not answer: %q", pc.asked)
	}
}

// Quitting stops the server first: the icon goes with it, not before.
func TestQuitWaitsForTheServer(t *testing.T) {
	pc := &falsePC{states: []winapp.State{winapp.StateRunning, winapp.StateRunning, winapp.StateStopping, winapp.StateStopped}}
	tr := &tray{h: pc}
	done := make(chan error, 1)
	go func() { done <- tr.run() }()
	time.Sleep(300 * time.Millisecond)
	if tr.hwnd == 0 {
		t.Skip("no desktop here")
	}
	tr.quit()
	for i := range 3 {
		select {
		case <-done:
			t.Fatalf("gone after %d looks, before the server", i)
		default:
		}
		_, _, _ = postMessage.Call(uintptr(tr.hwnd), wmTimer, 1, 0)
		time.Sleep(100 * time.Millisecond)
	}
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the icon did not leave")
	}
}

func TestDrawingsFitTheScreen(t *testing.T) {
	for _, size := range []int{16, 20, 24, 28, 32, 40, 48} {
		for i, b := range drawings(size) {
			img, err := png.Decode(bytes.NewReader(b))
			if err != nil || img.Bounds().Dx() != size {
				t.Errorf("size %d, icon %d: %v, %v", size, i, img.Bounds(), err)
			}
		}
	}
	if dir := os.Getenv("PROTOFLIX_TRAY_LOOK"); dir != "" {
		for i, b := range drawings(32) {
			_ = os.WriteFile(filepath.Join(dir, []string{"on.png", "off.png"}[i]), b, 0o600)
		}
	}
}

func TestReplaced(t *testing.T) {
	self := filepath.Join(t.TempDir(), "protoflix-tray.exe")
	if err := os.WriteFile(self, []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	f := replacement(self)
	if f() {
		t.Error("replaced by itself")
	}
	if err := os.Rename(self, self+".old"); err != nil {
		t.Fatal(err)
	}
	if f() { // between the two, or uninstalled: the service says which
		t.Error("replaced by nothing")
	}
	if err := os.WriteFile(self, []byte("b"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !f() {
		t.Error("the new program was not seen")
	}
}

// The real icon, in the taskbar of whoever runs this, and its end.
func TestIconComesAndGoes(t *testing.T) {
	seen := make(chan bool, 1)
	pc := &falsePC{states: []winapp.State{winapp.StateRunning, winapp.StateStopped}}
	if os.Getenv("PROTOFLIX_TRAY_LOOK") != "" {
		pc.states = pc.states[:1]
	}
	tr := &tray{h: pc}
	done := make(chan error, 1)
	go func() { done <- tr.run() }()
	go func() {
		wait := 500 * time.Millisecond
		if os.Getenv("PROTOFLIX_TRAY_LOOK") != "" {
			wait = 6 * time.Second
			go func() { // its menu, to look at
				time.Sleep(time.Second)
				_, _, _ = postMessage.Call(uintptr(tr.hwnd), wmIcon, 500<<16|100, 1<<16|wmContextMenu)
				time.Sleep(4 * time.Second)
				const cancelMode = 0x001F
				_, _, _ = postMessage.Call(uintptr(tr.hwnd), cancelMode, 0, 0)
			}()
		}
		time.Sleep(wait)
		seen <- tr.hwnd != 0 && tr.icons[0] != 0 && tr.icons[1] != 0
		// As the setup program closes it.
		winapp.CloseWindow(winapp.TrayClass, 5*time.Second)
	}()
	if !<-seen {
		t.Error("no icon was made")
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the icon did not leave")
	}
	if !tr.shown {
		t.Log("the taskbar refused the icon: no desktop here?")
	}
}
