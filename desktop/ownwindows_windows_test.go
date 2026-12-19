//go:build windows

package main

import (
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A top-level window of this test process proves the affinity call reaches
// the windows the app owns. It is never shown.
func TestOwnWindowCaptureExclusionSetsAffinity(t *testing.T) {
	user32 := windows.NewLazySystemDLL("user32.dll")
	create := user32.NewProc("CreateWindowExW")
	destroy := user32.NewProc("DestroyWindow")
	getAffinity := user32.NewProc("GetWindowDisplayAffinity")
	class, _ := windows.UTF16PtrFromString("STATIC")
	title, _ := windows.UTF16PtrFromString("eddy own-window affinity test")
	hwnd, _, err := create.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(title)),
		0x80000000, // WS_POPUP, not shown
		0, 0, 100, 100, 0, 0, 0, 0)
	if hwnd == 0 {
		t.Fatalf("CreateWindowExW: %v", err)
	}
	defer destroy.Call(hwnd)
	readAffinity := func() uintptr {
		var a uintptr
		if r, _, e := getAffinity.Call(hwnd, uintptr(unsafe.Pointer(&a))); r == 0 {
			t.Fatalf("GetWindowDisplayAffinity: %v", e)
		}
		return a
	}
	if n := setOwnWindowsCaptureExcluded(true); n == 0 {
		t.Fatal("no own window accepted the exclusion")
	}
	if got := readAffinity(); got != wdaExcludeFromCapture {
		t.Fatalf("display affinity = %#x, want WDA_EXCLUDEFROMCAPTURE", got)
	}
	setOwnWindowsCaptureExcluded(false)
	if got := readAffinity(); got != 0 {
		t.Fatalf("display affinity after turning it off = %#x, want WDA_NONE", got)
	}
}
