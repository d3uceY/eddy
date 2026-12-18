//go:build !windows

package main

type trayController struct{}

func (a *App) startTrayLocked() {}
func (a *App) stopTrayLocked()  {}
