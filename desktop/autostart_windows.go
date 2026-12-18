//go:build windows

package main

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows/registry"
)

const runKeyPath = "Software\\Microsoft\\Windows\\CurrentVersion\\Run"

// applyLaunchAtLogin writes or removes the per-user Run entry used by the
// Settings > General "Open Eddy at login" toggle. HKCU-only: no admin.
func applyLaunchAtLogin(on bool) error {
	exe, err := os.Executable()
	if err != nil {
		return fmt.Errorf("find Eddy executable: %w", err)
	}
	return setRunEntry(runKeyPath, "Eddy", exe, on)
}

// setRunEntry is parameterised for a registry test that uses an isolated key.
func setRunEntry(keyPath, valueName, exe string, on bool) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, keyPath, registry.SET_VALUE|registry.QUERY_VALUE)
	if err != nil {
		return fmt.Errorf("open Windows Run key: %w", err)
	}
	defer key.Close()
	if !on {
		if err := key.DeleteValue(valueName); err != nil && !errors.Is(err, registry.ErrNotExist) {
			return fmt.Errorf("remove Windows Run entry: %w", err)
		}
		return nil
	}
	if err := key.SetStringValue(valueName, "\""+exe+"\""); err != nil {
		return fmt.Errorf("write Windows Run entry: %w", err)
	}
	return nil
}
