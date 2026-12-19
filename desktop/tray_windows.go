//go:build windows

package main

import (
	_ "embed"
	"runtime"
	"sync"
	"time"

	"github.com/energye/systray"
)

//go:embed tray.ico
var trayIconData []byte

type trayController struct {
	ready    chan struct{}
	done     chan struct{}
	stopOnce sync.Once
}

// startTrayController runs systray.Run on its own OS thread. Run in a bare
// goroutine would create the hidden window and call GetMessage on different
// threads (the documented external-loop bug on Windows).
func startTrayController(a *App) *trayController {
	t := &trayController{ready: make(chan struct{}), done: make(chan struct{})}
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(t.done)
		systray.Run(func() {
			systray.SetIcon(trayIconData)
			systray.SetTooltip("Eddy")
			systray.SetTitle("Eddy")
			show := systray.AddMenuItem("Show Eddy", "Open the Eddy window")
			show.Click(func() { go a.ShowWindow() })
			systray.AddSeparator()
			quit := systray.AddMenuItem("Quit Eddy", "Exit Eddy")
			quit.Click(func() { go a.Quit() })
			close(t.ready)
		}, func() {})
	}()
	select {
	case <-t.ready:
	case <-time.After(2 * time.Second):
		// The tray is optional window chrome; never block startup on it.
	}
	return t
}

func (t *trayController) stop() {
	t.stopOnce.Do(func() {
		systray.Quit()
		select {
		case <-t.done:
		case <-time.After(time.Second):
		}
	})
}

func (a *App) startTrayLocked() {
	if a.tray != nil || a.noTray || a.headless {
		return
	}
	a.tray = startTrayController(a)
}

func (a *App) stopTrayLocked() {
	if a.tray != nil {
		a.tray.stop()
		a.tray = nil
	}
}
