package main

import (
	"embed"
	"fmt"
	"os"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	if code, handled := runCLI(os.Args[1:]); handled {
		if code != 0 {
			os.Exit(code)
		}
		return
	}
	app := NewApp()
	err := wails.Run(&options.App{
		Title:             "Eddy",
		Width:             1320,
		Height:            900,
		MinWidth:          1000,
		MinHeight:         700,
		AssetServer:       &assetserver.Options{Assets: assets},
		BackgroundColour:  &options.RGBA{R: 243, G: 243, B: 241, A: 255},
		OnStartup:         app.startup,
		OnShutdown:        app.shutdown,
		HideWindowOnClose: true,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               "eddy-windows-desktop-v1",
			OnSecondInstanceLaunch: func(_ options.SecondInstanceData) { app.ShowWindow() },
		},
		Bind: []interface{}{app},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, "Eddy:", err)
		os.Exit(1)
	}
}
