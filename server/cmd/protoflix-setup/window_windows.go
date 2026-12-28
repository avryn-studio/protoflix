package main

import (
	"bytes"
	_ "embed"
	"math"
	"runtime"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"protoflix/server/internal/platform/brandart"
)

// The window: ProtoFlix's dark room (DESIGN.md), drawn here over real controls
// of Windows, so that the keyboard and screen readers know them. Sizes are in
// pixels at 100 %, multiplied by scale.
const (
	winW, winH = 920.0, 580.0
	left       = 56.0
	column     = 452.0
	footY      = winH - 40 // where the row of buttons ends
)

// Colours of web/src/styles/tokens.css.
var (
	cBg        = brandart.Hex(0x0a0a0b)
	cSurface   = brandart.Hex(0x19191b)
	cSurface3  = brandart.Hex(0x212124)
	cText      = brandart.Hex(0xf5f5f6)
	cSecondary = brandart.Hex(0xc9c9cd)
	cMuted     = brandart.Hex(0xa3a3aa)
	cDim       = brandart.Hex(0x8a8a91)
	cMark      = brandart.Hex(0xd4d4d8)
	cSuccess   = brandart.Hex(0x2fca7d)
	cWarning   = brandart.Hex(0xf2a93b)
	cDanger    = brandart.Hex(0xff4d5e)
	cWhite     = brandart.Hex(0xffffff)
)

// Geist, SIL Open Font License 1.1 (fonts/OFL.txt).
var (
	//go:embed fonts/geist_regular.ttf
	geistRegular []byte
	//go:embed fonts/geist_medium.ttf
	geistMedium []byte
	//go:embed fonts/geist_semibold.ttf
	geistSemibold []byte
)

type font struct {
	face    string
	size    float64
	spacing float64 // between letters, in parts of the size
}

var (
	fTitle  = font{"Geis3", 34, -0.03}
	fHead   = font{"Geis3", 26, -0.022}
	fWord   = font{"Geis3", 22, -0.02}
	fCode   = font{"Geis3", 30, 0.06}
	fBody   = font{"Geis1", 15, 0}
	fStrong = font{"Geis2", 15, 0}
	fSmall  = font{"Geis1", 13, 0}
	fLabel  = font{"Geis2", 13, 0}
)

// loadFonts gives the fonts to this process alone. The files all call themselves
// "Geist Regular": each gets a name of its own, of the same length.
func loadFonts() {
	name := func(last byte) []byte { return []byte{0, 'G', 0, 'e', 0, 'i', 0, 's', 0, last} }
	for i, f := range [][]byte{geistRegular, geistMedium, geistSemibold} {
		f = bytes.ReplaceAll(f, name('t'), name(byte('1'+i)))
		var n uint32
		_, _, _ = addFont.Call(uintptr(unsafe.Pointer(&f[0])), uintptr(len(f)), 0, uintptr(unsafe.Pointer(&n)))
	}
}

type style int

const (
	contrast  style = iota // white: the one that goes on
	secondary              // a light veil
	ghost                  // text alone
	danger                 // erases
	choice                 // a round button, with what it means
	tick                   // a box to tick
	input                  // a line to type
	spoken                 // a text drawn by the page, for screen readers
)

type box struct{ x, y, w, h float64 }

type control struct {
	style   style
	box     box
	label   string
	detail  string
	icon    icon
	on      func()
	value   *string // input
	secret  bool
	cue     string
	checked *bool
	pick    *int // choice: the one chosen
	index   int
	group   bool
	off     bool
	hwnd    windows.HWND
}

type window struct {
	hwnd  windows.HWND
	scale float64
	dpi   uint32

	dc    windows.Handle
	bmp   windows.Handle
	old   windows.Handle
	pic   *brandart.Canvas // the same memory as bmp
	scene *brandart.Scene
	still []byte // the scene as last drawn
	drawn [2]float64
	fonts map[font]windows.Handle
	brush windows.Handle

	page     func(*sheet)
	sheet    *sheet
	busy     bool   // work that must not be cut
	busyNote string // said when someone tries to close
	note     string // said at the bottom of the page of the work
	light    float64
	target   float64
	creep    float64 // where the light slowly goes while a long step lasts
	calm     bool    // no animation
	focused  windows.HWND
	keys     bool // the keyboard is in use: it shows where it is
	ticking  bool

	mu    sync.Mutex
	calls []func()
	code  int
}

const windowClass = "ProtoFlixSetup"

// theWindow is the only one: Windows calls back without saying which.
var theWindow *window

func px(v, scale float64) int { return int(math.Round(v * scale)) }

// newWindow makes the window without showing it.
func newWindow() (*window, error) {
	runtime.LockOSThread()
	const perMonitorV2 = ^uintptr(3) // -4
	_, _, _ = setDpiAwareness.Call(perMonitorV2)
	_ = windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED)
	icc := [2]uint32{8, 0x4000} // the standard controls
	_, _, _ = initControls.Call(uintptr(unsafe.Pointer(&icc)))
	loadFonts()

	w := &window{fonts: map[font]windows.Handle{}, code: exitRefused}
	theWindow = w
	var animate int32 = 1
	const clientAreaAnimation = 0x1042
	_, _, _ = systemParameters.Call(clientAreaAnimation, 0, uintptr(unsafe.Pointer(&animate)), 0)
	w.calm = animate == 0
	var cues int32
	const keyboardCues = 0x100A // asked for at all times, in the accessibility settings
	_, _, _ = systemParameters.Call(keyboardCues, 0, uintptr(unsafe.Pointer(&cues)), 0)
	w.keys = cues != 0

	inst, _, _ := getModule.Call(0)
	arrow, _, _ := loadCursor.Call(0, 32512)
	const isIcon, fromSystemSize = 1, 0x40
	big, _, _ := loadImage.Call(inst, 1, isIcon, 0, 0, fromSystemSize)
	small, _, _ := loadImage.Call(inst, 1, isIcon, 16, 16, 0)
	class := utf16(windowClass)
	wc := wndClass{proc: windows.NewCallback(windowProc), instance: windows.Handle(inst), cursor: windows.Handle(arrow),
		icon: windows.Handle(big), iconSmall: windows.Handle(small), name: class}
	wc.size = uint32(unsafe.Sizeof(wc))
	if r, _, err := registerClass.Call(uintptr(unsafe.Pointer(&wc))); r == 0 && err != windows.ERROR_CLASS_ALREADY_EXISTS {
		return nil, err
	}
	h, _, err := createWindow.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(utf16("ProtoFlix"))),
		wsFrame|wsClipChild, 0x80000000, 0x80000000, 100, 100, 0, 0, inst, 0)
	if h == 0 {
		return nil, err
	}
	w.hwnd = windows.HWND(h)
	// A dark title bar, one with the room. Windows 10 knows the first only.
	for id, v := range map[uintptr]uint32{20: 1, 35: uint32(colorRef(cBg.R, cBg.G, cBg.B)), 36: uint32(colorRef(cSecondary.R, cSecondary.G, cSecondary.B))} {
		_, _, _ = setAttribute.Call(h, id, uintptr(unsafe.Pointer(&v)), 4)
	}
	b, _, _ := createBrush.Call(colorRef(cSurface.R, cSurface.G, cSurface.B))
	w.brush = windows.Handle(b)
	d, _, _ := getDpi.Call(h)
	w.resize(uint32(d), true)
	return w, nil
}

// textScale is the size of text chosen in Windows' accessibility settings.
func textScale() float64 {
	k, err := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Accessibility`, registry.QUERY_VALUE)
	if err != nil {
		return 1
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("TextScaleFactor")
	if err != nil {
		return 1
	}
	return min(max(float64(v)/100, 1), 2.25)
}

// resize follows the screen: its density, the size of text, and its room.
func (w *window) resize(dpi uint32, center bool) {
	w.dpi = dpi
	var work windows.Rect
	const workArea = 0x30
	_, _, _ = systemParameters.Call(workArea, 0, uintptr(unsafe.Pointer(&work)), 0)
	var frame windows.Rect
	_, _, _ = adjustRect.Call(uintptr(unsafe.Pointer(&frame)), wsFrame, 0, 0, uintptr(dpi))
	fw, fh := float64(frame.Right-frame.Left), float64(frame.Bottom-frame.Top)
	roomW, roomH := float64(work.Right-work.Left)-fw, float64(work.Bottom-work.Top)-fh
	w.fit(min(float64(dpi)/96*textScale(), roomW/winW, roomH/winH))
	fullW, fullH := float64(px(winW, w.scale))+fw, float64(px(winH, w.scale))+fh
	const noZOrder, noActivate, noMove = 4, 0x10, 2
	flags := uintptr(noZOrder | noActivate)
	if !center {
		flags |= noMove
	}
	x := float64(work.Left) + (float64(work.Right-work.Left)-fullW)/2
	y := float64(work.Top) + (float64(work.Bottom-work.Top)-fullH)/2
	_, _, _ = setWindowPos.Call(uintptr(w.hwnd), 0, uintptr(int(x)), uintptr(int(y)), uintptr(int(fullW)), uintptr(int(fullH)), flags)
}

// fit makes the picture and forgets the fonts of the former size.
func (w *window) fit(scale float64) {
	for f, h := range w.fonts {
		_, _, _ = deleteObject.Call(uintptr(h))
		delete(w.fonts, f)
	}
	if w.dc != 0 {
		_, _, _ = selectObject.Call(uintptr(w.dc), uintptr(w.old))
		_, _, _ = deleteObject.Call(uintptr(w.bmp))
		_, _, _ = deleteDC.Call(uintptr(w.dc))
	}
	w.scale = scale
	pw, ph := px(winW, scale), px(winH, scale)
	info := bitmapInfo{size: 40, w: int32(pw), h: -int32(ph), planes: 1, bits: 32}
	dc, _, _ := createDC.Call(0)
	var bits unsafe.Pointer
	bmp, _, _ := createDIB.Call(dc, uintptr(unsafe.Pointer(&info)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	old, _, _ := selectObject.Call(dc, bmp)
	w.dc, w.bmp, w.old = windows.Handle(dc), windows.Handle(bmp), windows.Handle(old)
	w.pic = &brandart.Canvas{W: pw, H: ph, Pix: unsafe.Slice((*byte)(bits), pw*ph*4)}
	w.scene, w.still = brandart.NewScene(pw, ph), nil
	const transparent = 1
	_, _, _ = setBkMode.Call(dc, transparent)
}

func (w *window) font(f font) windows.Handle {
	h, ok := w.fonts[f]
	if !ok {
		const antialiased = 4
		r, _, _ := createFont.Call(uintptr(-px(f.size, w.scale)), 0, 0, 0, 0, 0, 0, 0, 1, 0, 0, antialiased, 0, uintptr(unsafe.Pointer(utf16(f.face))))
		h = windows.Handle(r)
		w.fonts[f] = h
	}
	return h
}

func (w *window) use(f font) {
	_, _, _ = selectObject.Call(uintptr(w.dc), uintptr(w.font(f)))
	_, _, _ = setExtra.Call(uintptr(w.dc), uintptr(int32(math.Round(f.spacing*f.size*w.scale))))
}

func (w *window) width(f font, s string) float64 {
	if s == "" {
		return 0
	}
	w.use(f)
	u, _ := windows.UTF16FromString(s)
	var size [2]int32
	_, _, _ = textExtent.Call(uintptr(w.dc), uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1), uintptr(unsafe.Pointer(&size)))
	return float64(size[0]) / w.scale
}

// write puts one line of text, y being the top of its line.
func (w *window) write(f font, k brandart.Color, x, y float64, s string) {
	if s == "" {
		return
	}
	w.use(f)
	u, _ := windows.UTF16FromString(s)
	_, _, _ = setTextColor.Call(uintptr(w.dc), colorRef(k.R, k.G, k.B))
	_, _, _ = textOut.Call(uintptr(w.dc), uintptr(px(x, w.scale)), uintptr(px(y, w.scale)), uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1))
	_, _, _ = gdiFlush.Call() // before the picture is touched from here again
}

// lines cuts a text to a width. A no-break space does not cut.
func (w *window) lines(f font, s string, wide float64) []string {
	var out []string
	for _, para := range strings.Split(s, "\n") {
		line := ""
		for _, word := range strings.Split(para, " ") {
			next := word
			if line != "" {
				next = line + " " + word
			}
			if line != "" && w.width(f, next) > wide {
				out, next = append(out, line), word
			}
			// A word longer than the line: an address, a path.
			for w.width(f, next) > wide {
				r := []rune(next)
				n := len(r) - 1
				for n > 1 && w.width(f, string(r[:n])) > wide {
					n--
				}
				if n < 1 {
					break
				}
				out, next = append(out, string(r[:n])), string(r[n:])
			}
			line = next
		}
		out = append(out, line)
	}
	return out
}

// shorten keeps both ends of a path.
func (w *window) shorten(f font, s string, wide float64) string {
	r := []rune(s)
	for cut := 1; w.width(f, s) > wide && cut < len(r)-4; cut++ {
		half := (len(r) - cut) / 2
		s = string(r[:half]) + "…" + string(r[half+cut:])
	}
	return s
}

// do runs f in the window's thread: from the work under way.
func (w *window) do(f func()) {
	w.mu.Lock()
	w.calls = append(w.calls, f)
	w.mu.Unlock()
	_, _, _ = postMessage.Call(uintptr(w.hwnd), wmCall, 0, 0)
}

// show puts a page in place of the one there.
func (w *window) show(page func(*sheet)) {
	w.page = page
	w.lay(true)
}

// lay makes the page's controls; fresh puts the focus where the page wants it.
func (w *window) lay(fresh bool) {
	if w.page == nil {
		return
	}
	at := -1
	if w.sheet != nil {
		now, _, _ := getFocus.Call()
		for i, c := range w.sheet.controls {
			if !fresh { // another page starts from what it is given: not a password just forgotten
				w.keep(c)
			}
			if uintptr(c.hwnd) == now {
				at = i
			}
		}
	}
	before := w.sheet
	// Twice: once to know its height, for the pages that rest on their buttons.
	dry := &sheet{w: w}
	w.page(dry)
	s := &sheet{w: w, top: dry.anchor()}
	w.page(s)
	w.sheet = s
	// One page then the other, with nothing of Windows' own in between.
	seen, _, _ := isVisible.Call(uintptr(w.hwnd))
	if seen != 0 {
		send(w.hwnd, wmSetRedraw, 0, 0)
	}
	if before != nil {
		for _, c := range before.controls {
			_, _, _ = destroyWindow.Call(uintptr(c.hwnd))
		}
	}
	title := "ProtoFlix"
	if s.name != "" {
		title = s.name + " - ProtoFlix"
	}
	_, _, _ = setText.Call(uintptr(w.hwnd), uintptr(unsafe.Pointer(utf16(title))))
	for i, c := range s.controls {
		w.make(c, 100+i)
	}
	w.repaint()
	if seen != 0 {
		send(w.hwnd, wmSetRedraw, 1, 0)
		const invalidate, allChildren, updateNow = 0x1, 0x80, 0x100
		_, _, _ = redrawWindow.Call(uintptr(w.hwnd), 0, 0, invalidate|allChildren|updateNow)
	}
	target := windows.HWND(0)
	for i, c := range s.controls {
		if c.style == spoken || c.off {
			continue
		}
		if !fresh && i == at || fresh && (target == 0 || c.style == contrast && s.first == nil || c == s.first) {
			target = c.hwnd
		}
	}
	if target != 0 {
		w.focused = target
		_, _, _ = setFocus.Call(uintptr(target))
	}
}

// keep reads what was typed.
func (w *window) keep(c *control) {
	if c.style != input || c.hwnd == 0 {
		return
	}
	n, _, _ := getTextLength.Call(uintptr(c.hwnd))
	b := make([]uint16, n+1)
	_, _, _ = getText.Call(uintptr(c.hwnd), uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	*c.value = windows.UTF16ToString(b)
}

func (w *window) read() {
	for _, c := range w.sheet.controls {
		w.keep(c)
	}
}

const ringRoom = 4 // around a button, for the ring of the focus

func (w *window) make(c *control, id int) {
	class, kind, b := "BUTTON", uintptr(wsChild|wsVisible|wsTabStop), c.box
	text := c.label
	switch c.style {
	case choice:
		kind |= bsRadio
	case tick:
		kind |= bsCheck
	case input:
		class, text = "EDIT", *c.value
		kind |= esAutoHScroll
		if c.secret {
			kind |= esPassword
		}
		b = box{b.x + 14, b.y + 12, b.w - 28, 20}
	case spoken:
		class, kind = "STATIC", wsChild|wsVisible|ssOwnerDraw|ssNoPrefix
	default:
		b = box{b.x - ringRoom, b.y - ringRoom, b.w + 2*ringRoom, b.h + 2*ringRoom}
	}
	if c.detail != "" {
		text += ". " + c.detail
	}
	if c.group {
		kind |= wsGroup
	}
	if c.off {
		kind |= 0x08000000 // disabled
	}
	h, _, _ := createWindow.Call(0, uintptr(unsafe.Pointer(utf16(class))), uintptr(unsafe.Pointer(utf16(text))), kind,
		uintptr(px(b.x, w.scale)), uintptr(px(b.y, w.scale)), uintptr(px(b.w, w.scale)), uintptr(px(b.h, w.scale)), uintptr(w.hwnd), uintptr(id), 0, 0)
	c.hwnd = windows.HWND(h)
	switch c.style {
	case input:
		send(c.hwnd, wmSetFont, uintptr(w.font(fBody)), 0)
		send(c.hwnd, emSetCue, 1, uintptr(unsafe.Pointer(utf16(c.cue))))
		send(c.hwnd, emLimitText, 260, 0)
	case tick:
		if *c.checked {
			send(c.hwnd, bmSetCheck, 1, 0)
		}
	case choice:
		if *c.pick == c.index {
			send(c.hwnd, bmSetCheck, 1, 0)
		}
	}
}

// repaint draws the whole page again in memory, then has Windows show it.
func (w *window) repaint() {
	now := [2]float64{w.light, w.sheet.shade}
	// While the light only creeps, a step nobody would see is not worth the work.
	if w.still == nil || w.drawn[1] != now[1] || math.Abs(w.drawn[0]-now[0]) > 0.008 || w.light == w.target && w.drawn != now {
		w.scene.Draw(w.pic, w.light, w.sheet.shade)
		w.still, w.drawn = append(w.still[:0], w.pic.Pix...), now
	} else {
		copy(w.pic.Pix, w.still)
	}
	for _, d := range w.sheet.draws {
		d()
	}
	_, _, _ = invalidateRect.Call(uintptr(w.hwnd), 0, 0)
	for _, c := range w.sheet.controls {
		if c.style != input && c.hwnd != 0 {
			_, _, _ = invalidateRect.Call(uintptr(c.hwnd), 0, 0)
		}
	}
	if !w.ticking && (w.light != w.target || w.sheet.spins) {
		w.ticking = true
		_, _, _ = setTimer.Call(uintptr(w.hwnd), 1, 66, 0)
	}
}

// tick moves the light, a little more slowly as it nears its goal.
func (w *window) tick() {
	w.target = max(w.target, w.target+(w.creep-w.target)*0.012)
	if w.calm {
		w.light = w.target
	} else {
		w.light += (w.target - w.light) * 0.11
	}
	if math.Abs(w.target-w.light) < 0.002 {
		w.light = w.target
	}
	if w.light == w.target && !w.sheet.spins {
		w.ticking = false
		_, _, _ = killTimer.Call(uintptr(w.hwnd), 1)
	}
	w.repaint()
}

// blit copies a part of the picture to a control placed at x, y.
func (w *window) blit(dc windows.Handle, b box) {
	_, _, _ = bitBlt.Call(uintptr(dc), 0, 0, uintptr(px(b.w, w.scale)+1), uintptr(px(b.h, w.scale)+1), uintptr(w.dc), uintptr(px(b.x, w.scale)), uintptr(px(b.y, w.scale)), 0x00CC0020)
}

// paintControl draws a button in memory, copies it, and gives the page back.
func (w *window) paintControl(c *control, dc windows.Handle, state uint32) {
	b := box{c.box.x - ringRoom, c.box.y - ringRoom, c.box.w + 2*ringRoom, c.box.h + 2*ringRoom}
	if c.style == choice || c.style == tick {
		b = c.box
	}
	x0, y0, x1, y1 := px(b.x, w.scale), px(b.y, w.scale), px(b.x+b.w, w.scale)+1, px(b.y+b.h, w.scale)+1
	x0, y0, x1, y1 = max(x0, 0), max(y0, 0), min(x1, w.pic.W), min(y1, w.pic.H)
	row := (x1 - x0) * 4
	saved := make([]byte, 0, row*(y1-y0))
	for y := y0; y < y1; y++ {
		at := (y*w.pic.W + x0) * 4
		saved = append(saved, w.pic.Pix[at:at+row]...)
	}
	state |= stateDisabled * b2u(c.off)
	now, _, _ := getFocus.Call() // what the drawing is told of it is not reliable
	focus := now == uintptr(c.hwnd) && w.keys
	w.drawControl(c, state, focus)
	w.blit(dc, b)
	for y := y0; y < y1; y++ {
		copy(w.pic.Pix[(y*w.pic.W+x0)*4:], saved[(y-y0)*row:(y-y0+1)*row])
	}
}

func b2u(b bool) uint32 {
	if b {
		return 1
	}
	return 0
}

func (w *window) find(h windows.HWND) *control {
	if w.sheet == nil {
		return nil
	}
	for _, c := range w.sheet.controls {
		if c.hwnd == h {
			return c
		}
	}
	return nil
}

func (w *window) press(c *control) {
	if w.sheet == nil || c.off {
		return
	}
	switch {
	case c.checked != nil:
		*c.checked = send(c.hwnd, bmGetCheck, 0, 0) == 1
	case c.pick != nil:
		*c.pick = c.index
	}
	if c.on != nil {
		w.read()
		c.on()
	} else {
		w.repaint()
	}
}

func windowProc(h windows.HWND, msg uint32, wp, lp uintptr) uintptr {
	w := theWindow
	switch msg {
	case wmEraseBkgnd:
		return 1
	case wmPaint, wmPrintClient:
		if w.pic == nil {
			break
		}
		if msg == wmPrintClient {
			w.blit(windows.Handle(wp), box{0, 0, winW, winH})
			return 0
		}
		var ps paintStruct
		dc, _, _ := beginPaint.Call(uintptr(h), uintptr(unsafe.Pointer(&ps)))
		w.blit(windows.Handle(dc), box{0, 0, winW, winH})
		_, _, _ = endPaint.Call(uintptr(h), uintptr(unsafe.Pointer(&ps)))
		return 0
	case wmDrawItem:
		d := (*drawItem)(pointer(lp))
		if c := w.find(d.hwnd); c != nil {
			w.blit(d.hdc, c.box)
			return 1
		}
	case wmNotify:
		d := (*customDraw)(pointer(lp))
		if d.code == nmCustomDraw && d.stage == drawPrepaint {
			if c := w.find(d.from); c != nil {
				w.paintControl(c, d.hdc, d.state)
				return drawSkipDefault
			}
		}
	case wmCtlColorEdit, wmCtlColorStatic:
		_, _, _ = setTextColor.Call(wp, colorRef(cText.R, cText.G, cText.B))
		_, _, _ = setBkColor.Call(wp, colorRef(cSurface.R, cSurface.G, cSurface.B))
		return uintptr(w.brush)
	case dmGetDefID:
		// Enter presses the white button.
		if w.sheet != nil {
			for i, c := range w.sheet.controls {
				if c.style == contrast && !c.off {
					return 0x534B<<16 | uintptr(100+i)
				}
			}
		}
		return 0
	case wmCommand:
		if wp == 2 && lp == 0 { // Escape
			if w.sheet != nil && w.sheet.back != nil {
				w.sheet.back()
			}
			return 0
		}
		if c := w.find(windows.HWND(lp)); c != nil {
			switch code := uint32(wp >> 16); {
			case c.style == input && (code == enSetFocus || code == enKillFocus):
				w.repaint()
			case c.style != input && code == bnClicked:
				w.press(c)
			}
		} else if lp == 0 && w.sheet != nil {
			if i := int(wp&0xffff) - 100; i >= 0 && i < len(w.sheet.controls) {
				w.press(w.sheet.controls[i])
			}
		}
		return 0
	case wmMouseWheel:
		if w.sheet != nil && w.sheet.wheel != nil {
			w.sheet.wheel(int16(wp>>16) < 0)
		}
		return 0
	case wmTimer:
		w.tick()
		return 0
	case wmCall:
		w.mu.Lock()
		calls := w.calls
		w.calls = nil
		w.mu.Unlock()
		for _, f := range calls {
			f()
		}
		return 0
	case wmDpiChanged:
		w.resize(uint32(wp&0xffff), false)
		w.lay(false)
		return 0
	case wmActivate:
		if wp&0xffff == 0 {
			now, _, _ := getFocus.Call()
			w.focused = windows.HWND(now)
		} else if w.focused != 0 {
			_, _, _ = setFocus.Call(uintptr(w.focused))
		}
		return 0
	case wmQueryEnd: // Windows is about to end
		if w.busy {
			return 0
		}
		return 1
	case wmClose:
		if w.busy {
			w.note = w.busyNote
			w.lay(false)
			return 0
		}
		_, _, _ = destroyWindow.Call(uintptr(h))
		return 0
	case wmDestroy:
		_, _, _ = postQuit.Call(0)
		return 0
	}
	r, _, _ := defWindowProc.Call(uintptr(h), uintptr(msg), wp, lp)
	return r
}

func (w *window) close() { _, _, _ = postMessage.Call(uintptr(w.hwnd), wmClose, 0, 0) }

// run shows the window until it is closed, and returns the exit code.
func (w *window) run() int {
	_, _, _ = showWindow.Call(uintptr(w.hwnd), windows.SW_SHOWNORMAL)
	_, _, _ = setForeground.Call(uintptr(w.hwnd))
	w.pump(func() bool { return true })
	return w.code
}

func (w *window) pump(more func() bool) {
	var m message
	for more() {
		if r, _, _ := getMessage.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0); int32(r) <= 0 {
			return
		}
		if m.message == wmMouseWheel { // goes to the control under the focus
			m.hwnd = w.hwnd
		}
		if w.dialog(&m) {
			continue
		}
		_, _, _ = translateMessage.Call(uintptr(unsafe.Pointer(&m)))
		_, _, _ = dispatchMessage.Call(uintptr(unsafe.Pointer(&m)))
	}
}

// dialog gives a message to the rules of the keyboard.
func (w *window) dialog(m *message) bool {
	const keyDown, tab, leftArrow, downArrow = 0x0100, 0x09, 0x25, 0x28
	if m.message == keyDown && (m.w == tab || m.w >= leftArrow && m.w <= downArrow) && !w.keys {
		w.keys = true
		w.repaint()
	}
	r, _, _ := isDialogMessage.Call(uintptr(w.hwnd), uintptr(unsafe.Pointer(m)))
	return r != 0
}

// spin is where a turning mark is, in turns.
func spin() float64 { return float64(time.Now().UnixMilli()%1100) / 1100 }
