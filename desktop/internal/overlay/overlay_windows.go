//go:build windows

package overlay

import (
	"encoding/json"
	"fmt"
	"math"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	keyColor    = 0x00FF00FF // magenta: transparent via LWA_COLORKEY
	hlColor     = 0x0000D7FF // BGR: warm yellow
	lineColor   = 0x001A1AFF // BGR: coral red for emphasis
	penWidth    = 4
	highlightPx = 3
)

type Shape struct {
	Kind       string
	X, Y, W, H int
	Label      string
}

type Overlay struct {
	mu      sync.Mutex
	shapes  []Shape
	hwnd    uintptr
	width   int
	height  int
	originX int
	originY int

	once     sync.Once
	ready    chan struct{}
	startErr error
	closed   bool
}

func New() *Overlay { return &Overlay{ready: make(chan struct{})} }

// ApplyDraw records a validated legacy drawing line and asks the overlay to repaint.
func (o *Overlay) ApplyDraw(verb string, args map[string]json.RawMessage) {
	if o == nil {
		return
	}
	var s Shape
	switch verb {
	case "clear":
		o.mu.Lock()
		o.shapes = nil
		o.mu.Unlock()
		if o.ensureStarted() == nil {
			o.invalidate()
		}
		return
	case "circle":
		x, ok1 := iarg(args, "x")
		y, ok2 := iarg(args, "y")
		r, ok3 := iarg(args, "r")
		if !ok1 || !ok2 || !ok3 {
			return
		}
		s = Shape{Kind: verb, X: x - r, Y: y - r, W: 2 * r, H: 2 * r}
	case "arrow":
		x1, ok1 := iarg(args, "x1")
		y1, ok2 := iarg(args, "y1")
		x2, ok3 := iarg(args, "x2")
		y2, ok4 := iarg(args, "y2")
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return
		}
		s = Shape{Kind: verb, X: x1, Y: y1, W: x2, H: y2}
	case "point_at":
		x, ok1 := iarg(args, "x")
		y, ok2 := iarg(args, "y")
		if !ok1 || !ok2 {
			return
		}
		var label string
		_ = json.Unmarshal(args["label"], &label)
		s = Shape{Kind: verb, X: x - 20, Y: y - 20, W: 40, H: 40, Label: label}
	case "highlight", "box", "ellipse":
		x, ok1 := iarg(args, "x")
		y, ok2 := iarg(args, "y")
		w, ok3 := iarg(args, "w")
		h, ok4 := iarg(args, "h")
		if !ok1 || !ok2 || !ok3 || !ok4 {
			return
		}
		s = Shape{Kind: verb, X: x, Y: y, W: w, H: h}
	default:
		return
	}
	o.mu.Lock()
	o.shapes = append(o.shapes, s)
	if len(o.shapes) > 24 {
		o.shapes = o.shapes[len(o.shapes)-24:]
	}
	o.mu.Unlock()
	if o.ensureStarted() == nil {
		o.invalidate()
	}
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

	x := metric(76)
	y := metric(77)
	w := metric(78)
	h := metric(79)
	if w <= 0 || h <= 0 {
		w, h = metric(0), metric(1)
	}

	const exStyle = 0x00080000 | 0x00000020 | 0x00000080 | 0x08000000 | 0x00000008 // layered, transparent, toolwindow, noactivate, topmost
	const style = 0x80000000 | 0x10000000                                          // popup, visible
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
	global.Store(o)
	pSetLayeredWindowAttributes.Call(hwnd, keyColor, 0, 1)
	close(o.ready)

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
	case wmEraseBkgnd:
		return 1
	case wmNCHitTest:
		return ^uintptr(0) // HTTRANSPARENT
	case wmDestroy:
		pPostQuitMessage.Call(0)
		return 0
	}
	r, _, _ := pDefWindowProc.Call(hwnd, uintptr(msg), wp, lp)
	return r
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
	wmPaint      = 0x000F
	wmClose      = 0x0010
	wmEraseBkgnd = 0x0014
	wmDestroy    = 0x0002
	wmNCHitTest  = 0x0084
)

func (o *Overlay) paint(hwnd uintptr) {
	var ps paintStruct
	hdc, _, _ := pBeginPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	if hdc == 0 {
		return
	}
	defer pEndPaint.Call(hwnd, uintptr(unsafe.Pointer(&ps)))
	r := rect{0, 0, int32(o.width), int32(o.height)}
	brush, _, _ := pCreateSolidBrush.Call(keyColor)
	pFillRect.Call(hdc, uintptr(unsafe.Pointer(&r)), brush)
	pDeleteObject.Call(brush)
	pSetBkMode.Call(hdc, 1) // TRANSPARENT
	o.mu.Lock()
	shapes := append([]Shape(nil), o.shapes...)
	ox, oy := o.originX, o.originY
	o.mu.Unlock()
	for _, s := range shapes {
		drawShape(hdc, s, ox, oy)
	}
}

func drawShape(hdc uintptr, s Shape, ox, oy int) {
	switch s.Kind {
	case "point_at":
		cx, cy := s.X+20, s.Y+20
		pen, _, _ := pCreatePen.Call(0, penWidth, lineColor)
		old, _, _ := pSelectObject.Call(hdc, pen)
		null, _, _ := pGetStockObject.Call(5)
		oldb, _, _ := pSelectObject.Call(hdc, null)
		pEllipse.Call(hdc, uintptr(s.X-ox), uintptr(s.Y-oy), uintptr(s.X+s.W-ox), uintptr(s.Y+s.H-oy))
		pMoveToEx.Call(hdc, uintptr(cx-24-ox), uintptr(cy-oy), 0)
		pLineTo.Call(hdc, uintptr(cx+24-ox), uintptr(cy-oy))
		pMoveToEx.Call(hdc, uintptr(cx-ox), uintptr(cy-24-oy), 0)
		pLineTo.Call(hdc, uintptr(cx-ox), uintptr(cy+24-oy))
		pSelectObject.Call(hdc, old)
		pSelectObject.Call(hdc, oldb)
		pDeleteObject.Call(pen)
		if s.Label != "" {
			pSetTextColor.Call(hdc, lineColor)
			t, _ := windows.UTF16PtrFromString(s.Label)
			pTextOutW.Call(hdc, uintptr(cx+26-ox), uintptr(cy-9-oy), uintptr(unsafe.Pointer(t)), uintptr(len([]rune(s.Label))))
		}
	case "circle", "ellipse", "box":
		pen, _, _ := pCreatePen.Call(0, penWidth, lineColor)
		old, _, _ := pSelectObject.Call(hdc, pen)
		null, _, _ := pGetStockObject.Call(5) // NULL_BRUSH
		oldb, _, _ := pSelectObject.Call(hdc, null)
		if s.Kind == "circle" {
			pEllipse.Call(hdc, uintptr(s.X-ox), uintptr(s.Y-oy), uintptr(s.X+s.W-ox), uintptr(s.Y+s.H-oy))
		} else {
			pRectangle.Call(hdc, uintptr(s.X-ox), uintptr(s.Y-oy), uintptr(s.X+s.W-ox), uintptr(s.Y+s.H-oy))
		}
		pSelectObject.Call(hdc, old)
		pSelectObject.Call(hdc, oldb)
		pDeleteObject.Call(pen)
	case "highlight":
		hb, _, _ := pCreateHatchBrush.Call(3, hlColor) // HS_BDIAGONAL
		r := rect{int32(s.X - ox), int32(s.Y - oy), int32(s.X + s.W - ox), int32(s.Y + s.H - oy)}
		pFillRect.Call(hdc, uintptr(unsafe.Pointer(&r)), hb)
		pDeleteObject.Call(hb)
		pen, _, _ := pCreatePen.Call(0, highlightPx, hlColor)
		old, _, _ := pSelectObject.Call(hdc, pen)
		null, _, _ := pGetStockObject.Call(5)
		oldb, _, _ := pSelectObject.Call(hdc, null)
		pRectangle.Call(hdc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom))
		pSelectObject.Call(hdc, old)
		pSelectObject.Call(hdc, oldb)
		pDeleteObject.Call(pen)
	case "arrow":
		pen, _, _ := pCreatePen.Call(0, penWidth, lineColor)
		old, _, _ := pSelectObject.Call(hdc, pen)
		x1, y1, x2, y2 := int32(s.X-ox), int32(s.Y-oy), int32(s.W-ox), int32(s.H-oy)
		pMoveToEx.Call(hdc, uintptr(x1), uintptr(y1), 0)
		pLineTo.Call(hdc, uintptr(x2), uintptr(y2))
		ang := math.Atan2(float64(y2-y1), float64(x2-x1))
		hd := 18.0
		for _, a := range []float64{ang + math.Pi + 0.45, ang + math.Pi - 0.45} {
			pMoveToEx.Call(hdc, uintptr(x2), uintptr(y2))
			pLineTo.Call(hdc, uintptr(x2+int32(hd*math.Cos(a))), uintptr(y2+int32(hd*math.Sin(a))))
		}
		pSelectObject.Call(hdc, old)
		pDeleteObject.Call(pen)
	}
}

var (
	user32                      = windows.NewLazySystemDLL("user32.dll")
	gdi32                       = windows.NewLazySystemDLL("gdi32.dll")
	kernel32                    = windows.NewLazySystemDLL("kernel32.dll")
	pGetModuleHandleW           = kernel32.NewProc("GetModuleHandleW")
	pRegisterClassExW           = user32.NewProc("RegisterClassExW")
	pCreateWindowExW            = user32.NewProc("CreateWindowExW")
	pDefWindowProc              = user32.NewProc("DefWindowProcW")
	pGetMessage                 = user32.NewProc("GetMessageW")
	pTranslateMessage           = user32.NewProc("TranslateMessage")
	pDispatchMessage            = user32.NewProc("DispatchMessageW")
	pPostQuitMessage            = user32.NewProc("PostQuitMessage")
	pPostMessage                = user32.NewProc("PostMessageW")
	pSetLayeredWindowAttributes = user32.NewProc("SetLayeredWindowAttributes")
	pInvalidate                 = user32.NewProc("InvalidateRect")
	pUpdateWindow               = user32.NewProc("UpdateWindow")
	pGetSystemMetrics           = user32.NewProc("GetSystemMetrics")
	pBeginPaint                 = user32.NewProc("BeginPaint")
	pEndPaint                   = user32.NewProc("EndPaint")
	pFillRect                   = user32.NewProc("FillRect")
	pCreateSolidBrush           = gdi32.NewProc("CreateSolidBrush")
	pCreateHatchBrush           = gdi32.NewProc("CreateHatchBrush")
	pCreatePen                  = gdi32.NewProc("CreatePen")
	pSelectObject               = gdi32.NewProc("SelectObject")
	pGetStockObject             = gdi32.NewProc("GetStockObject")
	pDeleteObject               = gdi32.NewProc("DeleteObject")
	pSetBkMode                  = gdi32.NewProc("SetBkMode")
	pEllipse                    = gdi32.NewProc("Ellipse")
	pRectangle                  = gdi32.NewProc("Rectangle")
	pMoveToEx                   = gdi32.NewProc("MoveToEx")
	pLineTo                     = gdi32.NewProc("LineTo")
	pTextOutW                   = gdi32.NewProc("TextOutW")
	pSetTextColor               = gdi32.NewProc("SetTextColor")
)

func metric(i uintptr) int { r, _, _ := pGetSystemMetrics.Call(i); return int(int32(r)) }
