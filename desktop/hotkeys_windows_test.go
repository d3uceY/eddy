//go:build windows

package main

import (
	"testing"

	"golang.design/x/hotkey"

	"github.com/d3uceY/eddy/desktop/internal/settings"
)

func TestParseHotkeyChord(t *testing.T) {
	mods, key, err := parseHotkeyChord("Ctrl+Shift+Space")
	if err != nil {
		t.Fatal(err)
	}
	if len(mods) != 2 || mods[0] != hotkey.ModCtrl || mods[1] != hotkey.ModShift || key != hotkey.KeySpace {
		t.Fatalf("mods=%v key=%v", mods, key)
	}
	mods, key, err = parseHotkeyChord("win+alt+ctrl+F12")
	if err != nil || len(mods) != 3 || key != hotkey.Key(0x70+11) {
		t.Fatalf("fkey: mods=%v key=%v err=%v", mods, key, err)
	}
	_, _, err = parseHotkeyChord("Ctrl+Shift+NotAKey")
	if err == nil {
		t.Fatal("unknown key accepted")
	}
	_, _, err = parseHotkeyChord("Ctrl+Hyper+A")
	if err == nil {
		t.Fatal("unknown modifier accepted")
	}
}

func TestStartHotkeysRejectsInvalidAndAllowsEmpty(t *testing.T) {
	if _, err := startHotkeys(settings.Shortcuts{Open: "Ctrl+Shift+NotAKey"}, func() {}, func() {}, func() {}, func() {}); err == nil {
		t.Fatal("invalid shortcut accepted")
	}
	m, err := startHotkeys(settings.Shortcuts{}, func() {}, func() {}, func() {}, func() {})
	if err != nil {
		t.Fatal(err)
	}
	m.Stop()
}
