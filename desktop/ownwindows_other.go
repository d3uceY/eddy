//go:build !windows

package main

// setOwnWindowsCaptureExcluded is a no-op outside Windows: the macOS app
// excludes its own windows with the ScreenCaptureKit filter.
func setOwnWindowsCaptureExcluded(bool) int { return 0 }
