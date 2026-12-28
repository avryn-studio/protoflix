package main

import (
	"errors"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// driver uses the window as a person does, off the screen: its controls are
// found by what a screen reader says of them.
type driver struct {
	t *testing.T
	w *window
	p *pages
}

func open(t *testing.T, f *falsePC) *driver {
	t.Helper()
	was := french
	french = false
	clipboard = func(windows.HWND, string) bool { return true }
	w, err := newWindow()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _, _ = destroyWindow.Call(uintptr(w.hwnd))
		w.pump(func() bool { return true }) // to its end
		french, clipboard = was, copyText
	})
	w.fit(1)
	return &driver{t, w, &pages{w: w, h: f}}
}

func said(h windows.HWND) string {
	n, _, _ := getTextLength.Call(uintptr(h))
	b := make([]uint16, n+1)
	_, _, _ = getText.Call(uintptr(h), uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return windows.UTF16ToString(b)
}

// until lets the window live until it says something.
func (d *driver) until(text string) {
	d.t.Helper()
	stop := time.Now().Add(20 * time.Second)
	_, _, _ = setTimer.Call(uintptr(d.w.hwnd), 2, 20, 0)
	found := false
	d.w.pump(func() bool {
		for _, c := range d.w.sheet.controls {
			found = found || strings.Contains(said(c.hwnd), text)
		}
		return !found && time.Now().Before(stop)
	})
	if !found {
		d.t.Fatalf("%q never shown; there is %s", text, d.all())
	}
}

func (d *driver) all() string {
	var all []string
	for _, c := range d.w.sheet.controls {
		all = append(all, said(c.hwnd))
	}
	return strings.Join(all, " | ")
}

func (d *driver) control(label string) *control {
	d.t.Helper()
	for _, c := range d.w.sheet.controls {
		if c.style != spoken && c.label == label {
			return c
		}
	}
	d.t.Fatalf("no %q; there is %s", label, d.all())
	return nil
}

func (d *driver) click(label string) {
	d.t.Helper()
	const click = 0x00F5
	send(d.control(label).hwnd, click, 0, 0)
}

func (d *driver) write(label, text string) {
	_, _, _ = setText.Call(uintptr(d.control(label).hwnd), uintptr(unsafe.Pointer(utf16(text))))
}

// key presses a key where the focus is, through the dialog's own rules.
func (d *driver) key(code uintptr) {
	now, _, _ := getFocus.Call()
	m := message{hwnd: windows.HWND(now), message: 0x0100, w: code, l: 1}
	if now == 0 {
		m.hwnd = d.w.hwnd
	}
	d.w.dialog(&m)
}

func (d *driver) focus() string {
	now, _, _ := getFocus.Call()
	if c := d.w.find(windows.HWND(now)); c != nil {
		return c.label
	}
	return ""
}

func TestInstallToFoldersAndNAS(t *testing.T) {
	f := newFalse()
	f.pace, f.p.what = 5*time.Millisecond, fresh
	d := open(t, f)
	d.p.p = f.p
	d.w.show(d.p.welcome)
	d.until("Your cinema, on this PC")
	if d.w.code != exitRefused {
		t.Errorf("closed before anything: %d", d.w.code)
	}
	d.click("Install")
	if !d.w.busy {
		t.Error("not busy during the work")
	}
	d.w.close() // must not cut it
	d.until("7K4M-2QXP")
	if d.w.code != exitOK || d.w.busy {
		t.Errorf("code %d, busy %v", d.w.code, d.w.busy)
	}

	if !f.icon {
		t.Error("the icon beside the clock is not started")
	}
	d.click("Open ProtoFlix")
	if !f.opened {
		t.Error("the page is not opened")
	}

	d.control("Code copied")
	d.click("Choose my folders")
	d.until("No folder yet")
	d.click("A NAS")
	d.write("Address of the share", "nas")
	d.click("Connect")
	d.until(`An address is written \\nas\films`)
	d.write("Address of the share", `\\nas\films\holidays`)
	d.write("User name", "camille")
	d.click("Connect")
	d.until("refuses this name or password")
	if got := d.p.user; got != "camille" {
		t.Errorf("what was typed is lost: %q", got)
	}
	d.write("Password", "secret")
	d.click("Connect")
	d.until("NAS or another PC")
	if d.p.password != "" {
		t.Error("the password is kept")
	}

	d.p.address, d.p.write = `D:\Films`, false
	d.w.show(d.p.folderRights)
	d.click("Read and put away")
	d.click("Open this folder")
	d.until(`D:\Films, Reading, and putting downloads away`)
	if len(f.list) != 2 || !f.list[1].write {
		t.Errorf("%+v", f.list)
	}
	d.click("Remove") // the first: the NAS
	stop := time.Now().Add(5 * time.Second)
	d.w.pump(func() bool { return d.p.slow != "" && time.Now().Before(stop) })
	if len(f.list) != 1 || f.list[0].path != `D:\Films` {
		t.Errorf("%+v", f.list)
	}
}

func TestRemovalAsksAndErases(t *testing.T) {
	f := newFalse()
	f.pace = 5 * time.Millisecond
	d := open(t, f)
	d.w.show(d.p.removal)
	d.until("Your films are not touched")
	d.click("Erase everything")
	d.click("Uninstall and erase everything")
	d.until("Its data is erased")
	if d.w.code != exitOK {
		t.Errorf("code %d", d.w.code)
	}
}

func TestFailureIsShown(t *testing.T) {
	d := open(t, newFalse())
	d.p.fail(refused{"port taken"})
	d.until("port taken")
	if d.w.code != exitRefused {
		t.Errorf("code %d", d.w.code)
	}
	d.p.fail(errors.New("disk full"))
	if d.until("disk full"); d.w.code != exitError {
		t.Errorf("code %d", d.w.code)
	}
}

// The keyboard is enough: Tab goes round, arrows change a choice, Enter presses
// the white button, Escape goes back.
func TestKeyboard(t *testing.T) {
	const tab, enter, escape, down = 0x09, 0x0D, 0x1B, 0x28
	d := open(t, newFalse())
	_, _, _ = showWindow.Call(uintptr(d.w.hwnd), 0)
	d.p.address = `D:\Films`
	d.w.show(d.p.folderRights)
	if got := d.focus(); got != "Open this folder" {
		t.Errorf("focus on %q", got)
	}
	seen := map[string]bool{}
	for range 3 {
		d.key(tab)
		seen[d.focus()] = true
	}
	if !d.w.keys {
		t.Error("the keyboard does not show where it is")
	}
	if len(seen) != 3 || !seen["Back"] {
		t.Errorf("Tab goes through %v", seen)
	}
	_, _, _ = setFocus.Call(uintptr(d.control("Read only").hwnd))
	d.key(down)
	d.w.lay(false)
	if !d.p.write {
		t.Error("the arrow did not change the choice")
	}
	d.key(escape)
	if d.w.sheet.name != "Where are your films?" {
		t.Errorf("Escape leads to %q", d.w.sheet.name)
	}
	d.p.wrong = ""
	d.click("A NAS")
	if got := d.focus(); got != "Address of the share" {
		t.Errorf("focus on %q", got)
	}
	d.write("Address of the share", "nothing")
	d.key(enter)
	d.until("An address is written")
}

func TestPathsAreShortenedInTheMiddle(t *testing.T) {
	w := open(t, newFalse()).w
	long := `C:\Users\Camille\Videos\` + strings.Repeat("Very long name ", 12) + `\2026`
	got := w.shorten(fStrong, long, 400)
	if w.width(fStrong, got) > 400 || !strings.HasPrefix(got, `C:\Users`) || !strings.HasSuffix(got, `\2026`) {
		t.Errorf("%q", got)
	}
	for _, l := range w.lines(fBody, strings.Repeat("x", 300)+" end", 200) {
		if w.width(fBody, l) > 200 {
			t.Errorf("%q is too wide", l)
		}
	}
}
