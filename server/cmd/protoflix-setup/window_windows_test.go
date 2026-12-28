package main

import (
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"protoflix/server/internal/platform/winapp"
)

// The window with a false PC behind it: nothing is installed or changed.
//
//	PF_LOOK=<folder> go test -run TestLook ./cmd/protoflix-setup     every page, in PNG files
//	PF_WINDOW=install go test -run TestWindow ./cmd/protoflix-setup  to try it by hand (or uninstall, folders)
//
// PF_SCALE=1.5 is the density of the pictures, PF_LANG=en the language. Without
// rsrc_windows_amd64.syso (protoflix-release windows-resources) the buttons are
// those of Windows 95.
type falsePC struct {
	p    plan
	o    outcome
	list []medium
	on   bool
	pace time.Duration

	opened bool
	icon   bool
}

func (f *falsePC) look() (plan, error) { return f.p, nil }
func (f *falsePC) install(_ plan, begin func(int)) (outcome, error) {
	for i, d := range []time.Duration{1, 6, 5, 1} {
		begin(i)
		time.Sleep(d * f.pace)
	}
	return f.o, nil
}
func (f *falsePC) uninstall(purge bool, begin func(int)) error {
	for i := range 2 + b2u(purge) {
		begin(int(i))
		time.Sleep(2 * f.pace)
	}
	return nil
}
func (f *falsePC) openPage()        { f.opened = true }
func (f *falsePC) showIcon()        { f.icon = true }
func (f *falsePC) networkSettings() {}
func (f *falsePC) media() []medium  { return f.list }
func (f *falsePC) openFolder(path string, write bool) error {
	time.Sleep(f.pace)
	f.list = append(f.list, medium{path: path, write: write})
	return nil
}
func (f *falsePC) openShare(path, _, password string) error {
	time.Sleep(f.pace)
	if password == "" {
		return windows.ERROR_LOGON_FAILURE
	}
	f.list = append(f.list, medium{path: path, share: true})
	return nil
}
func (f *falsePC) forget(m medium) error {
	for i, x := range f.list {
		if x == m {
			f.list = append(f.list[:i:i], f.list[i+1:]...)
			break
		}
	}
	return nil
}
func (f *falsePC) running() bool            { return f.on }
func (f *falsePC) setRunning(on bool) error { f.on = on; return nil }

func newFalse() *falsePC {
	return &falsePC{p: plan{version: "1.5.0"}, o: outcome{code: "7K4M-2QXP"}, on: true, pace: time.Second}
}

func language(t *testing.T) {
	was := french
	t.Cleanup(func() { french = was })
	if v := os.Getenv("PF_LANG"); v != "" {
		french = v == "fr"
	}
}

func TestWindow(t *testing.T) {
	what := os.Getenv("PF_WINDOW")
	if what == "" {
		t.Skip("PF_WINDOW: by hand")
	}
	language(t)
	if _, err := start(newFalse(), options{uninstall: what == "uninstall", folders: what == "folders"}, nil); err != nil {
		t.Fatal(err)
	}
}

func TestLook(t *testing.T) {
	dir := os.Getenv("PF_LOOK")
	if dir == "" {
		t.Skip("PF_LOOK: a folder for the pictures")
	}
	language(t)
	if err := shots(newFalse(), dir); err != nil {
		t.Fatal(err)
	}
}

// rise measures one step of the rising day.
func (w *window) rise() time.Duration {
	began := time.Now()
	for i := range 20 {
		w.scene.Draw(w.pic, float64(i)/20, 0)
	}
	return time.Since(began) / 20
}

func shots(f *falsePC, dir string) error {
	w, err := newWindow()
	if err != nil {
		return err
	}
	scale := 1.0
	_, _ = fmt.Sscan(os.Getenv("PF_SCALE"), &scale)
	w.fit(scale)
	// Off the screen and without the focus: nobody sees it pass.
	const noActivate, noZOrder = 0x10, 4
	_, _, _ = setWindowPos.Call(uintptr(w.hwnd), 0, uintptr(9000), uintptr(0), uintptr(px(winW, scale)+16), uintptr(px(winH, scale)+48), noActivate|noZOrder)
	const showNoActivate = 4
	_, _, _ = showWindow.Call(uintptr(w.hwnd), showNoActivate)
	fmt.Println("one step of light:", w.rise())
	p := &pages{w: w, h: f}
	few := []medium{{path: `D:\Films`}, {path: `\\nas\series`, share: true}, {path: `C:\Users\Camille\Videos\Téléchargements terminés et à ranger\2026`, write: true}}
	at := 1
	n := 0
	shot := func(name string, light float64, page func(*sheet)) error {
		w.light, w.target, w.creep = light, light, 0
		w.show(page)
		n++
		until := time.Now().Add(350 * time.Millisecond)
		_, _, _ = setTimer.Call(uintptr(w.hwnd), 2, 100, 0)
		w.pump(func() bool { return time.Now().Before(until) })
		return w.save(filepath.Join(dir, fmt.Sprintf("%02d-%s.png", n, name)))
	}
	var all error
	add := func(err error) { all = errors.Join(all, err) }
	f.p.what = fresh
	p.p = f.p
	add(shot("welcome", .10, p.welcome))
	p.p.what, p.p.have = upgrade, "1.4.2"
	add(shot("upgrade", .10, p.welcome))
	p.p.what = repair
	add(shot("repair", .10, p.welcome))
	add(shot("progress", .5, p.progress(tr("Installation de ProtoFlix", "Installing ProtoFlix"), []string{tr("Dossiers et droits", "Folders and rights"), tr("Fichiers de ProtoFlix", "ProtoFlix's files"),
		tr("Premier démarrage", "First start"), tr("Pare-feu et menu Démarrer", "Firewall and Start menu")}, &at)))
	p.o = f.o
	add(shot("done", 1, p.done))
	p.o.publicHere = true
	add(shot("done-public", 1, p.done))
	add(shot("folders-none", 1, p.folders))
	f.list, p.settings = few, true
	add(shot("folders", .5, p.folders))
	p.wrong = p.explain(winapp.ErrTooWide)
	add(shot("folders-wrong", .5, p.folders))
	p.wrong = ""
	for i := range 6 {
		f.list = append(f.list, medium{path: fmt.Sprintf(`E:\Collection %d`, i+1)})
	}
	add(shot("folders-many", .5, p.folders))
	p.address = `D:\Films`
	add(shot("rights", .5, p.folderRights))
	(&driver{w: w}).key(0x09)
	(&driver{w: w}).key(0x09)
	add(shot("keyboard", .5, p.folderRights))
	p.address, p.user, p.password = `\\nas\films`, "camille", "secret"
	p.wrong = p.explain(windows.ERROR_LOGON_FAILURE)
	add(shot("nas", .5, p.nas))
	add(shot("removal", .9, p.removal))
	p.keep = 1
	add(shot("removal-all", .9, p.removal))
	p.failed = tr("Un autre programme utilise déjà le port 8097. Arrêtez-le, ou choisissez un autre port dans C:\\ProgramData\\ProtoFlix\\protoflix.env, puis recommencez.", "Another program already uses port 8097. Stop it, or choose another port in C:\\ProgramData\\ProtoFlix\\protoflix.env, then start again.")
	add(shot("failure", .3, p.failure))
	return all
}

// save has the window draw itself, controls included, into a file.
func (w *window) save(path string) error {
	pw, ph := px(winW, w.scale), px(winH, w.scale)
	info := bitmapInfo{size: 40, w: int32(pw), h: -int32(ph), planes: 1, bits: 32}
	dc, _, _ := createDC.Call(0)
	defer deleteDC.Call(dc)
	var bits unsafe.Pointer
	bmp, _, _ := createDIB.Call(dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	defer deleteObject.Call(bmp)
	_, _, _ = selectObject.Call(dc, bmp)
	const clientOnly = 1 // not the composed picture: late for a window off the screen
	if ok, _, err := user32.NewProc("PrintWindow").Call(uintptr(w.hwnd), dc, clientOnly); ok == 0 {
		return fmt.Errorf("print: %w", err)
	}
	pix := unsafe.Slice((*byte)(bits), pw*ph*4)
	img := image.NewRGBA(image.Rect(0, 0, pw, ph))
	for i := 0; i < len(pix); i += 4 {
		img.SetRGBA(i/4%pw, i/4/pw, color.RGBA{pix[i+2], pix[i+1], pix[i], 255})
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	return errors.Join(png.Encode(f, img), f.Close())
}
