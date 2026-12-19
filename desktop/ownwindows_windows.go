//go:build windows

package main

import (
	"golang.org/x/sys/windows"
)

// WDA_EXCLUDEFROMCAPTURE (Windows 10 2004+): the window stays on screen but
// is left out of Windows.Graphics.Capture. This is how Eddy hides its own
// window and drawing overlay from the model unless "Show Eddy its own window"
// is on.
const wdaExcludeFromCapture = 0x00000011

var procSetWindowDisplayAffinity = windows.NewLazySystemDLL("user32.dll").NewProc("SetWindowDisplayAffinity")

// setOwnWindowsCaptureExcluded sets the display affinity of every top-level
// window this process owns. Returns how many windows accepted it.
func setOwnWindowsCaptureExcluded(exclude bool) int {
	affinity := uintptr(0) // WDA_NONE
	if exclude {
		affinity = wdaExcludeFromCapture
	}
	pid := windows.GetCurrentProcessId()
	n := 0
	cb := windows.NewCallback(func(hwnd windows.HWND, _ uintptr) uintptr {
		var owner uint32
		if _, err := windows.GetWindowThreadProcessId(hwnd, &owner); err != nil || owner != pid {
			return 1
		}
		if r, _, _ := procSetWindowDisplayAffinity.Call(uintptr(hwnd), affinity); r != 0 {
			n++
		}
		return 1 // continue enumeration
	})
	_ = windows.EnumWindows(cb, nil)
	return n
}
