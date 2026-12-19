//go:build windows

package overlay

import (
	"encoding/json"
	"fmt"
	"image"
	"math"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

type Overlay struct {
	mu      sync.Mutex
	shapes  []Shape
	hwnd    uintptr
	width   int
	height  int
	originX int
	originY int
	cursor  cursorModel

	hover     uint64
	nextUID   uint64
	onDismiss func(ids []string)
	onStop    func()

	once     sync.Once
	ready    chan struct{}
	startErr error
	closed   bool

	// Owned by the window thread after runWindow sets them up.
	frame  *image.RGBA
	memDC  uintptr
	hbmp   uintptr
	oldObj uintptr
	bits   unsafe.Pointer
}

func New() *Overlay {
	o := &Overlay{ready: make(chan struct{})}
	// The Drop is a companion from launch, not only after the first drawing.
	// Starting the layered window here is what makes it follow the pointer.
	_ = o.ensureStarted()
	return o
}

func iarg(args map[string]json.RawMessage, k string) (int, bool) {
	b, ok := args[k]
	if !ok {
		return 0, false
	}
	var f float64
	if err := json.Unmarshal(b, &f); err != nil {
		return 0, false
	}
	return int(math.Round(f)), true
}

func farg(args map[string]json.RawMessage, k string) (float64, bool) {
	b, ok := args[k]
	if !ok {
		return 0, false
	}
	var f float64
	if err := json.Unmarshal(b, &f); err != nil {
		return 0, false
	}
	return f, true
}

func sarg(args map[string]json.RawMessage, k string) string {
	b, ok := args[k]
	if !ok {
		return ""
	}
	var s string
	_ = json.Unmarshal(b, &s)
	return s
}

func barg(args map[string]json.RawMessage, k string) bool {
	b, ok := args[k]
	if !ok {
		return false
	}
	var v bool
	_ = json.Unmarshal(b, &v)
	return v
}

// ApplyDraw records a validated draw line and asks the overlay to repaint.
// Every SwiftUI draw verb lands here: shapes, ink, step badges, note and
// answer cards, erase/clear, point_at and the el_* element forms.
func (o *Overlay) ApplyDraw(verb string, args map[string]json.RawMessage) {
	if o == nil {
		return
	}
	if verb == "clear" {
		o.mu.Lock()
		o.shapes = nil
		o.mu.Unlock()
		if o.ensureStarted() == nil {
			o.invalidate()
		}
		return
	}
	if verb == "erase" {
		o.applyErase(args)
		return
	}
	now := time.Now()
	s, ok := shapeFromDraw(verb, args, now)
	if !ok {
		return
	}
	o.mu.Lock()
	if s.ID != "" {
		kept := o.shapes[:0]
		for _, old := range o.shapes {
			if old.ID != s.ID {
				kept = append(kept, old)
			}
		}
		o.shapes = kept
	}
	o.nextUID++
	s.uid = o.nextUID
	o.shapes = append(o.shapes, s)
	if len(o.shapes) > 24 {
		for i := range o.shapes {
			if !o.shapes[i].keep {
				o.shapes = append(o.shapes[:i], o.shapes[i+1:]...)
				break
			}
		}
		if len(o.shapes) > 24 {
			o.shapes = o.shapes[len(o.shapes)-24:]
		}
	}
	if verb == "point_at" {
		o.flyToLocked(float64(s.X+s.W/2), float64(s.Y+s.H/2), now, 6*time.Second)
	}
	o.mu.Unlock()
	if o.ensureStarted() == nil {
		o.invalidate()
	}
}

// shapeFromDraw builds one Shape from the parser's arguments. Element forms
// (el_box ...) carry the mapped element rect and use placeOnElement.
func shapeFromDraw(verb string, args map[string]json.RawMessage, now time.Time) (Shape, bool) {
	s := Shape{Kind: verb, start: now}
	if base, ok := strings.CutPrefix(verb, "el_"); ok {
		s.Kind = base
		s.OnElement = true
	}
	if s.OnElement {
		var el struct{ X, Y, W, H float64 }
		if json.Unmarshal(args["element"], &el) != nil || el.W <= 0 || el.H <= 0 {
			return s, false
		}
		var bounds *frect
		var b [4]float64
		if json.Unmarshal(args["bounds"], &b) == nil && b[2] > 0 && b[3] > 0 {
			bounds = &frect{b[0], b[1], b[2], b[3]}
		}
		if !placeOnElement(&s, frect{el.X, el.Y, el.W, el.H}, bounds) {
			return s, false
		}
	}
	switch s.Kind {
	case "circle":
		if !s.OnElement {
			x, ok1 := iarg(args, "x")
			y, ok2 := iarg(args, "y")
			r, ok3 := iarg(args, "r")
			if !ok1 || !ok2 || !ok3 || r <= 0 {
				return s, false
			}
			s.X, s.Y, s.W, s.H = x-r, y-r, 2*r, 2*r
		}
	case "arrow", "line":
		if !s.OnElement {
			x1, ok1 := iarg(args, "x1")
			y1, ok2 := iarg(args, "y1")
			x2, ok3 := iarg(args, "x2")
			y2, ok4 := iarg(args, "y2")
			if !ok1 || !ok2 || !ok3 || !ok4 {
				return s, false
			}
			s.X, s.Y, s.W, s.H = x1, y1, x2, y2
		}
	case "point_at":
		x, ok1 := iarg(args, "x")
		y, ok2 := iarg(args, "y")
		if !ok1 || !ok2 {
			return s, false
		}
		s.X, s.Y, s.W, s.H = x-20, y-20, 40, 40
	case "highlight", "box", "ellipse":
		if !s.OnElement {
			x, ok1 := iarg(args, "x")
			y, ok2 := iarg(args, "y")
			w, ok3 := iarg(args, "w")
			h, ok4 := iarg(args, "h")
			if !ok1 || !ok2 || !ok3 || !ok4 {
				return s, false
			}
			s.X, s.Y, s.W, s.H = x, y, w, h
		}
	case "label", "text":
		if !s.OnElement {
			x, ok1 := iarg(args, "x")
			y, ok2 := iarg(args, "y")
			if !ok1 || !ok2 {
				return s, false
			}
			s.X, s.Y = x, y
		}
	case "stroke", "pen", "marker":
		pts := drawPointsFromArgs(args)
		if len(pts) < 2 {
			return s, false
		}
		s.Pts = pts
	case "step":
		if n, ok := iarg(args, "n"); ok {
			s.Step = n
		}
		if s.Step < 1 {
			s.Step = 1
		}
		if !s.OnElement {
			x, ok1 := iarg(args, "x")
			y, ok2 := iarg(args, "y")
			if !ok1 || !ok2 {
				return s, false
			}
			s.X, s.Y = x, y
		}
	case "card":
		if !s.OnElement {
			x, ok1 := iarg(args, "x")
			y, ok2 := iarg(args, "y")
			if !ok1 || !ok2 {
				return s, false
			}
			s.X, s.Y = x, y
			s.Connector = true
		}
	case "answer":
		if !s.OnElement {
			if x, ok1 := iarg(args, "x"); ok1 {
				if y, ok2 := iarg(args, "y"); ok2 {
					s.X, s.Y = x, y
					s.Connector = true
				}
			}
		}
	default:
		return s, false
	}
	s.ID = sarg(args, "id")
	s.Straight = barg(args, "straight")
	switch s.Kind {
	case "label", "text", "card", "answer":
		s.Label = sarg(args, "text")
	default:
		s.Label = sarg(args, "label")
	}
	if s.Color = parseDrawColor(sarg(args, "color")); s.Color == 0 {
		s.Color = 0xFF000000 | defaultInkRGB
	}
	if w, ok := farg(args, "width"); ok && w > 0 {
		s.Width = w
	}
	s.keep = barg(args, "keep")
	switch s.Kind {
	case "stroke", "pen", "marker":
		speed := 0.0
		if v, ok := farg(args, "speed"); ok && v > 0 {
			speed = v
		}
		if speed == 0 {
			speed = 700
			if s.Kind == "stroke" {
				speed = 1400
			} else if s.Kind == "marker" {
				speed = 900
			}
		}
		s.drawTime = inkDuration(s.Pts, speed)
	default:
		if s.Kind != "point_at" {
			s.drawTime = shapeDrawTime
		}
	}
	if s.Kind != "answer" && !s.keep {
		s.until = now.Add(s.drawTime + shapeLife)
	}
	return s, true
}

// drawPointsFromArgs reads the absolute path overlayArgs produced. A call
// that bypassed mapping (no frame geometry) still writes pen/marker as a start
// plus relative moves, so both forms are accepted.
func drawPointsFromArgs(args map[string]json.RawMessage) []vec {
	var pts [][2]float64
	if raw, ok := args["pts"]; ok && json.Unmarshal(raw, &pts) == nil && len(pts) > 0 {
		out := make([]vec, len(pts))
		for i, p := range pts {
			out[i] = vec{p[0], p[1]}
		}
		return out
	}
	x, ok1 := farg(args, "x")
	y, ok2 := farg(args, "y")
	if !ok1 || !ok2 {
		return nil
	}
	out := []vec{{x, y}}
	var moves [][2]float64
	if json.Unmarshal(args["moves"], &moves) != nil {
		return out
	}
	cx, cy := x, y
	for _, m := range moves {
		cx, cy = cx+m[0], cy+m[1]
		out = append(out, vec{cx, cy})
	}
	return out
}

// applyErase removes a named drawing (@id) or every drawing the rectangle
// touches, matching DrawBoard.erase(name:) and erase(touching:).
func (o *Overlay) applyErase(args map[string]json.RawMessage) {
	if o == nil {
		return
	}
	o.mu.Lock()
	id := sarg(args, "id")
	if id == "" {
		x, ok1 := farg(args, "x")
		y, ok2 := farg(args, "y")
		w, ok3 := farg(args, "w")
		h, ok4 := farg(args, "h")
		if !ok1 || !ok2 || !ok3 || !ok4 {
			o.mu.Unlock()
			return
		}
		r := frect{x, y, w, h}.clientBounds()
		kept := o.shapes[:0]
		for _, s := range o.shapes {
			if s.bounds().inset(-2, -2).intersects(r) || r.contains(s.anchor()) {
				continue
			}
			kept = append(kept, s)
		}
		o.shapes = kept
		o.mu.Unlock()
		o.invalidate()
		return
	}
	kept := o.shapes[:0]
	for _, s := range o.shapes {
		if s.ID != id {
			kept = append(kept, s)
		}
	}
	o.shapes = kept
	o.mu.Unlock()
	o.invalidate()
}

// DrawEvent lets a cleared/paused/dismissed draw event clear our overlay too.
func (o *Overlay) DrawEvent(kind string) {
	if o == nil {
		return
	}
	if kind == "cleared" || kind == "dismissed" || kind == "paused" {
		o.mu.Lock()
		o.shapes = nil
		o.mu.Unlock()
		o.invalidate()
	}
}

// FlyTo starts the SwiftUI-style upward arc of the Drop to a global screen
// point. It does not move the real pointer. The action itself is not delayed.
func (o *Overlay) FlyTo(x, y int) {
	if o == nil {
		return
	}
	now := time.Now()
	o.mu.Lock()
	o.flyToLocked(float64(x), float64(y), now, 1600*time.Millisecond)
	o.mu.Unlock()
	o.invalidate()
}

func cursorPoint() (x, y float64, ok bool) {
	var pt winPoint
	r, _, _ := pGetCursorPos.Call(uintptr(unsafe.Pointer(&pt)))
	if r == 0 {
		return 0, 0, false
	}
	return float64(pt.X), float64(pt.Y), true
}

func (o *Overlay) flyToLocked(x, y float64, now time.Time, hold time.Duration) {
	if !o.cursor.Ready {
		px, py, ok := cursorPoint()
		if !ok {
			px, py = 0, 0
		}
		o.cursor.init(now, px, py)
	}
	o.cursor.flyTo(x, y, now, hold)
}

func (o *Overlay) invalidate() {
	o.mu.Lock()
	h := o.hwnd
	o.mu.Unlock()
	if h == 0 {
		return
	}
	pInvalidate.Call(h, 0, 0)
	pUpdateWindow.Call(h)
}

// invalidateSoon queues a paint without waiting for UpdateWindow. Callers on
// the session handshake path use it so the gate creation is not held up.
func (o *Overlay) invalidateSoon() {
	o.mu.Lock()
	h := o.hwnd
	o.mu.Unlock()
	if h != 0 {
		pInvalidate.Call(h, 0, 0)
	}
}

func (o *Overlay) ensureStarted() error {
	o.once.Do(func() { go o.runWindow() })
	select {
	case <-o.ready:
	case <-time.After(5 * time.Second):
		o.startErr = fmt.Errorf("overlay window did not start")
	}
	return o.startErr
}

func (o *Overlay) Close() {
	if o == nil {
		return
	}
	o.mu.Lock()
	h := o.hwnd
	o.closed = true
	o.mu.Unlock()
	if h != 0 {
		pPostMessage.Call(h, wmClose, 0, 0)
	}
}

func (o *Overlay) runWindow() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	hinst, _, _ := pGetModuleHandleW.Call(0)
	name, _ := windows.UTF16PtrFromString("EddyDrawOverlay")
	title, _ := windows.UTF16PtrFromString("Eddy drawing overlay")
	wc := wndClassEx{CbSize: uint32(unsafe.Sizeof(wndClassEx{})), LpfnWndProc: syscall.NewCallback(overlayWndProc), HInstance: hinst, LpszClassName: name}
	atom, _, err := pRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 && err != nil && err != windows.ERROR_CLASS_ALREADY_EXISTS {
		o.startErr = fmt.Errorf("RegisterClassExW: %w", err)
		close(o.ready)
		return
	}

	x := metric(76) // SM_XVIRTUALSCREEN
	y := metric(77) // SM_YVIRTUALSCREEN
	w := metric(78) // SM_CXVIRTUALSCREEN
	h := metric(79) // SM_CYVIRTUALSCREEN
	if w <= 0 || h <= 0 {
		w, h = metric(0), metric(1)
	}

	// No WS_EX_TRANSPARENT: WM_NCHITTEST returns HTTRANSPARENT everywhere except
	// over a drawing, which is what makes the close button and click-to-dismiss
	// work without blocking the app underneath.
	const exStyle = 0x00080000 | 0x00000080 | 0x08000000 | 0x00000008 // layered, toolwindow, noactivate, topmost
	const style = 0x80000000 | 0x10000000                             // popup, visible
	hwnd, _, err := pCreateWindowExW.Call(exStyle, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(title)), style,
		uintptr(x), uintptr(y), uintptr(w), uintptr(h), 0, 0, hinst, 0)
	if hwnd == 0 {
		o.startErr = fmt.Errorf("CreateWindowExW: %w", err)
		close(o.ready)
		return
	}
	o.mu.Lock()
	o.hwnd = hwnd
	o.originX = x
	o.originY = y
	o.width = w
	o.height = h
	o.mu.Unlock()
	if err := o.initSurface(hwnd, w, h); err != nil {
		o.startErr = err
		close(o.ready)
		return
	}
	global.Store(o)
	if timerID, _, _ := pSetTimer.Call(hwnd, 1, 16, 0); timerID == 0 {
		o.startErr = fmt.Errorf("SetTimer failed")
		close(o.ready)
		return
	}
	close(o.ready)
	pInvalidate.Call(hwnd, 0, 0)

	var msg msg
	for {
		r, _, _ := pGetMessage.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		pTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		pDispatchMessage.Call(uintptr(unsafe.Pointer(&msg)))
	}
}

// initSurface creates the top-down 32bpp DIB that UpdateLayeredWindow reads
// (premultiplied BGRA) and the image.RGBA we draw into. Our tint() swaps R and
// B so no per-frame channel conversion is needed.
func (o *Overlay) initSurface(hwnd uintptr, w, h int) error {
	memDC, _, _ := pCreateCompatibleDC.Call(0)
	if memDC == 0 {
		return fmt.Errorf("CreateCompatibleDC failed")
	}
	bi := bitmapInfoHeader{Size: 40, Width: int32(w), Height: -int32(h), Planes: 1, BitCount: 32, SizeImage: uint32(w * h * 4)}
	// Height is negative so the DIB is top-down, matching image.RGBA.
	var bits unsafe.Pointer
	hbmp, _, _ := pCreateDIBSection.Call(memDC, uintptr(unsafe.Pointer(&bi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbmp == 0 || bits == nil {
		pDeleteDC.Call(memDC)
		return fmt.Errorf("CreateDIBSection failed")
	}
	old, _, _ := pSelectObject.Call(memDC, hbmp)
	o.memDC, o.hbmp, o.oldObj, o.bits = memDC, hbmp, old, bits
	o.frame = image.NewRGBA(image.Rect(0, 0, w, h))
	return nil
}

var global atomicOverlay

type atomicOverlay struct{ v unsafe.Pointer }

func (a *atomicOverlay) Store(o *Overlay) { a.v = unsafe.Pointer(o) }
func (a *atomicOverlay) Load() *Overlay   { return (*Overlay)(a.v) }

func overlayWndProc(hwnd uintptr, msg uint32, wp, lp uintptr) uintptr {
	o := global.Load()
	switch msg {
	case wmPaint:
		if o == nil {
			break
		}
		o.paint(hwnd)
		return 0
	case wmTimer:
		if o != nil {
			o.tick()
		}
		return 0
	case wmEraseBkgnd:
		return 1
	case wmNCHitTest:
		if o == nil {
			break
		}
		px, py, ok := cursorPoint()
		if !ok {
			return ^uintptr(0) // HTTRANSPARENT
		}
		_, uid, hit := o.pointerHit(px, py)
		o.setHover(uid)
		if hit {
			return 1 // HTCLIENT
		}
		return ^uintptr(0) // HTTRANSPARENT
	case wmMouseActivate:
		return 3 // MA_NOACTIVATE: clicking a drawing must not focus the overlay
	case wmLButtonDown:
		if o == nil {
			break
		}
		px, py, ok := cursorPoint()
		if !ok {
			break
		}
		kind, uid, hit := o.pointerHit(px, py)
		if hit && kind == "stop" {
			o.triggerStop()
			return 0
		}
		if hit && (kind == "shape" || kind == "close" || kind == "answer") {
			o.dismissUID(uid)
			return 0
		}
	case wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, uintptr(msg), wp, lp)
	return r
}

type winPoint struct{ X, Y int32 }
type winSize struct{ W, H int32 }
type blendFunction struct{ BlendOp, BlendFlags, SourceConstantAlpha, AlphaFormat byte }

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type rect struct{ Left, Top, Right, Bottom int32 }
type paintStruct struct {
	Hdc                  uintptr
	FErase               int32
	RcPaint              rect
	FRestore, FIncUpdate int32
	Reserved             [32]byte
}
type msg struct {
	Hwnd           uintptr
	Message        uint32
	WParam, LParam uintptr
	Time           uint32
	Pt             struct{ X, Y int32 }
	LPrivate       uint32
}
type wndClassEx struct {
	CbSize                                   uint32
	Style                                    uint32
	LpfnWndProc                              uintptr
	CbClsExtra, CbWndExtra                   int32
	HInstance, HIcon, HCursor, HbrBackground uintptr
	LpszMenuName, LpszClassName              *uint16
	HIconSm                                  uintptr
}

const (
	wmDestroy       = 0x0002
	wmPaint         = 0x000F
	wmClose         = 0x0010
	wmEraseBkgnd    = 0x0014
	wmMouseActivate = 0x0021
	wmNCHitTest     = 0x0084
	wmTimer         = 0x0113
	wmLButtonDown   = 0x0201
)

func (o *Overlay) tick() {
	now := time.Now()
	px, py, ok := cursorPoint()
	o.mu.Lock()
	if !ok && o.cursor.Ready {
		px, py = o.cursor.X-restOffsetX, o.cursor.Y-restOffsetY
	}
	changed := o.advanceLocked(now, px, py)
	fs := inkFontSetUp()
	kind, hover := hitShapes(o.shapes, vec{px, py}, now, o.hover, fs, o.width, o.height)
	if hover != o.hover {
		o.hover = hover
		changed = true
	}
	stopHover := false
	if kind == "" && o.cursor.Label != "" {
		_, stop := statePillGeometry(&o.cursor, fs)
		stopHover = stop.contains(vec{px, py})
	}
	if o.cursor.StopHover != stopHover {
		o.cursor.StopHover = stopHover
		changed = true
	}
	h := o.hwnd
	o.mu.Unlock()
	if changed && h != 0 {
		pInvalidate.Call(h, 0, 0)
	}
}

func (o *Overlay) advanceLocked(now time.Time, px, py float64) bool {
	changed := false
	if len(o.shapes) > 0 {
		kept := o.shapes[:0]
		for _, s := range o.shapes {
			if !s.keep && !s.until.IsZero() && now.After(s.until.Add(shapeFadeOut)) {
				changed = true
				continue
			}
			kept = append(kept, s)
			age := now.Sub(s.start)
			if age < shapeFadeIn+50*time.Millisecond || (s.drawTime > 0 && age < s.drawTime+50*time.Millisecond) {
				changed = true
			}
			if !s.keep && !s.until.IsZero() && now.After(s.until) {
				changed = true
			}
		}
		o.shapes = kept
	}
	if o.cursor.step(now, px, py) {
		changed = true
	}
	return changed
}

func (o *Overlay) paint(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if o.frame == nil {
		return
	}
	o.mu.Lock()
	shapes := append([]Shape(nil), o.shapes...)
	c := o.cursor
	ox, oy, hover := o.originX, o.originY, o.hover
	o.mu.Unlock()
	if ox != 0 || oy != 0 {
		for i := range shapes {
			shapes[i] = shapes[i].translated(-ox, -oy)
		}
		c = c.translated(-float64(ox), -float64(oy))
	}
	p := &painter{img: o.frame, w: o.width, h: o.height}
	renderOverlay(p, shapes, &c, time.Now(), inkFontSetUp(), hover)
	o.present()
}

func (o *Overlay) present() {
	if o.frame == nil || o.bits == nil || o.memDC == 0 {
		return
	}
	n := o.width * o.height * 4
	copy(unsafe.Slice((*byte)(o.bits), n), o.frame.Pix)
	screenDC, _, _ := pGetDC.Call(0)
	if screenDC == 0 {
		return
	}
	defer pReleaseDC.Call(0, screenDC)
	dst := winPoint{X: int32(o.originX), Y: int32(o.originY)}
	sz := winSize{W: int32(o.width), H: int32(o.height)}
	src := winPoint{}
	blend := blendFunction{BlendOp: 0, BlendFlags: 0, SourceConstantAlpha: 255, AlphaFormat: 1}
	pUpdateLayeredWindow.Call(o.hwnd, screenDC, uintptr(unsafe.Pointer(&dst)), uintptr(unsafe.Pointer(&sz)),
		o.memDC, uintptr(unsafe.Pointer(&src)), 0, uintptr(unsafe.Pointer(&blend)), 2 /* ULW_ALPHA */)
}

func metric(i uintptr) int { r, _, _ := pGetSystemMetrics.Call(i); return int(int32(r)) }

var (
	user32               = windows.NewLazySystemDLL("user32.dll")
	gdi32                = windows.NewLazySystemDLL("gdi32.dll")
	kernel32             = windows.NewLazySystemDLL("kernel32.dll")
	pGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
	pRegisterClassExW    = user32.NewProc("RegisterClassExW")
	pCreateWindowExW     = user32.NewProc("CreateWindowExW")
	pDefWindowProc       = user32.NewProc("DefWindowProcW")
	pGetMessage          = user32.NewProc("GetMessageW")
	pTranslateMessage    = user32.NewProc("TranslateMessage")
	pDispatchMessage     = user32.NewProc("DispatchMessageW")
	pPostQuitMessage     = user32.NewProc("PostQuitMessage")
	pPostMessage         = user32.NewProc("PostMessageW")
	pInvalidate          = user32.NewProc("InvalidateRect")
	pUpdateWindow        = user32.NewProc("UpdateWindow")
	pGetSystemMetrics    = user32.NewProc("GetSystemMetrics")
	pBeginPaint          = user32.NewProc("BeginPaint")
	pEndPaint            = user32.NewProc("EndPaint")
	pSetTimer            = user32.NewProc("SetTimer")
	pGetCursorPos        = user32.NewProc("GetCursorPos")
	pGetDC               = user32.NewProc("GetDC")
	pReleaseDC           = user32.NewProc("ReleaseDC")
	pUpdateLayeredWindow = user32.NewProc("UpdateLayeredWindow")
	pCreateCompatibleDC  = gdi32.NewProc("CreateCompatibleDC")
	pCreateDIBSection    = gdi32.NewProc("CreateDIBSection")
	pSelectObject        = gdi32.NewProc("SelectObject")
	pDeleteDC            = gdi32.NewProc("DeleteDC")
)
