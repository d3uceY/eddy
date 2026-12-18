//go:build !windows

package main

import "github.com/d3uceY/eddy/desktop/internal/settings"

type hotkeyManager struct{}

func (m *hotkeyManager) Stop() {}
func startHotkeys(sc settings.Shortcuts, onOpen, onStop func()) (*hotkeyManager, error) {
	return &hotkeyManager{}, nil
}
