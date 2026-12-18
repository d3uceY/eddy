//go:build windows

package main

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"

	"golang.design/x/hotkey"

	"github.com/d3uceY/eddy/desktop/internal/settings"
)

type runningHotkey struct {
	hk      *hotkey.Hotkey
	done    chan struct{}
	stopped chan struct{}
}

func (r *runningHotkey) close() {
	close(r.done)
	<-r.stopped // wait until the listener no longer reads the hotkey's channels
	_ = r.hk.Unregister()
}

type hotkeyManager struct{ running []*runningHotkey }

func (m *hotkeyManager) Stop() {
	for _, r := range m.running {
		r.close()
	}
	m.running = nil
}

func bindHotkey(chord string, action func()) (*runningHotkey, error) {
	mods, key, err := parseHotkeyChord(chord)
	if err != nil {
		return nil, err
	}
	hk := hotkey.New(mods, key)
	if err := hk.Register(); err != nil {
		return nil, fmt.Errorf("%q: %w", chord, err)
	}
	r := &runningHotkey{hk: hk, done: make(chan struct{}), stopped: make(chan struct{})}
	down := hk.Keydown()
	go func() {
		defer close(r.stopped)
		for {
			select {
			case <-down:
				action()
			case <-r.done:
				return
			}
		}
	}()
	return r, nil
}

// bindHoldHotkey listens to both press and release for hold-to-talk.
func bindHoldHotkey(chord string, down, up func()) (*runningHotkey, error) {
	mods, key, err := parseHotkeyChord(chord)
	if err != nil {
		return nil, err
	}
	hk := hotkey.New(mods, key)
	if err := hk.Register(); err != nil {
		return nil, fmt.Errorf("%q: %w", chord, err)
	}
	r := &runningHotkey{hk: hk, done: make(chan struct{}), stopped: make(chan struct{})}
	downCh := hk.Keydown()
	upCh := hk.Keyup()
	go func() {
		defer close(r.stopped)
		for {
			select {
			case <-downCh:
				down()
			case <-upCh:
				if up != nil {
					up()
				}
			case <-r.done:
				return
			}
		}
	}()
	return r, nil
}

// startHotkeys registers all three shortcuts from the Swift UI. Open and Stop
// use press events; Talk gets both edges for hold-to-talk.
func startHotkeys(sc settings.Shortcuts, onOpen, onStop, onTalkDown, onTalkUp func()) (*hotkeyManager, error) {
	m := &hotkeyManager{}
	if strings.TrimSpace(sc.Open) != "" {
		r, err := bindHotkey(sc.Open, onOpen)
		if err != nil {
			m.Stop()
			return nil, fmt.Errorf("Open shortcut: %w", err)
		}
		m.running = append(m.running, r)
	}
	if strings.TrimSpace(sc.Stop) != "" {
		r, err := bindHotkey(sc.Stop, onStop)
		if err != nil {
			m.Stop()
			return nil, fmt.Errorf("Stop shortcut: %w", err)
		}
		m.running = append(m.running, r)
	}
	if strings.TrimSpace(sc.Talk) != "" {
		r, err := bindHoldHotkey(sc.Talk, onTalkDown, onTalkUp)
		if err != nil {
			m.Stop()
			return nil, fmt.Errorf("Talk shortcut: %w", err)
		}
		m.running = append(m.running, r)
	}
	return m, nil
}

func parseHotkeyChord(chord string) ([]hotkey.Modifier, hotkey.Key, error) {
	parts := strings.Split(strings.TrimSpace(chord), "+")
	if len(parts) == 0 {
		return nil, 0, fmt.Errorf("empty shortcut")
	}
	keyToken := strings.TrimSpace(parts[len(parts)-1])
	if keyToken == "" {
		return nil, 0, fmt.Errorf("shortcut %q has no key", chord)
	}
	modSet := map[hotkey.Modifier]bool{}
	for _, raw := range parts[:len(parts)-1] {
		t := strings.ToLower(strings.TrimSpace(raw))
		if t == "" {
			continue
		}
		switch t {
		case "ctrl", "control":
			modSet[hotkey.ModCtrl] = true
		case "alt", "option":
			modSet[hotkey.ModAlt] = true
		case "shift":
			modSet[hotkey.ModShift] = true
		case "win", "windows", "super", "cmd", "command":
			modSet[hotkey.ModWin] = true
		default:
			return nil, 0, fmt.Errorf("shortcut %q has unknown modifier %q", chord, raw)
		}
	}
	key, err := parseHotkeyKey(keyToken)
	if err != nil {
		return nil, 0, fmt.Errorf("shortcut %q: %w", chord, err)
	}
	mods := make([]hotkey.Modifier, 0, len(modSet))
	// stable order for logging/tests
	for _, m := range []hotkey.Modifier{hotkey.ModCtrl, hotkey.ModAlt, hotkey.ModShift, hotkey.ModWin} {
		if modSet[m] {
			mods = append(mods, m)
		}
	}
	return mods, key, nil
}

func parseHotkeyKey(tok string) (hotkey.Key, error) {
	t := strings.TrimSpace(tok)
	low := strings.ToLower(t)
	if len([]rune(t)) == 1 {
		r := []rune(t)[0]
		if unicode.IsLetter(r) {
			return hotkey.Key(unicode.ToUpper(r)), nil
		}
		if r >= '0' && r <= '9' {
			return hotkey.Key(r), nil
		}
	}
	if strings.HasPrefix(low, "f") {
		if n, err := strconv.Atoi(low[1:]); err == nil && n >= 1 && n <= 24 {
			return hotkey.Key(0x70 + n - 1), nil
		}
	}
	switch low {
	case "space":
		return 0x20, nil
	case "tab":
		return 0x09, nil
	case "enter", "return":
		return 0x0D, nil
	case "esc", "escape":
		return 0x1B, nil
	case "backspace":
		return 0x08, nil
	case "delete", "del":
		return 0x2E, nil
	case "insert", "ins":
		return 0x2D, nil
	case "home":
		return 0x24, nil
	case "end":
		return 0x23, nil
	case "pageup", "pgup":
		return 0x21, nil
	case "pagedown", "pgdn":
		return 0x22, nil
	case "up":
		return 0x26, nil
	case "down":
		return 0x28, nil
	case "left":
		return 0x25, nil
	case "right":
		return 0x27, nil
	case "printscreen", "prtsc":
		return 0x2C, nil
	case "pause":
		return 0x13, nil
	}
	return 0, fmt.Errorf("unknown key %q", tok)
}
