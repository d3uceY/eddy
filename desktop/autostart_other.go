//go:build !windows

package main

// The desktop target is Windows; the registry startup toggle is a no-op in
// the non-Windows developer build used only for package tests.
func applyLaunchAtLogin(on bool) error { return nil }
