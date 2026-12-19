package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/d3uceY/eddy/desktop/internal/control"
	"github.com/d3uceY/eddy/desktop/internal/mcp"
	"github.com/d3uceY/eddy/desktop/internal/settings"
)

// runCLI handles the headless modes of the same executable. With no flags
// the Wails window starts. The MCP server runs against the same Go brain and
// sidecars, so no separate Python/Go installations are needed.
func runCLI(args []string) (int, bool) {
	if len(args) == 0 {
		return 0, false
	}
	switch args[0] {
	case "help", "--help", "-h":
		fmt.Fprintln(os.Stdout, "Eddy for Windows\n  eddy                         open the desktop window\n  eddy mcp                     MCP over stdio\n  eddy mcp --http 127.0.0.1:8766  MCP streamable HTTP (needs EDDY_MCP_TOKEN, 32+ chars)\n  eddy version")
		return 0, true
	case "version", "--version":
		fmt.Fprintln(os.Stdout, AppVersion)
		return 0, true
	case "mcp":
		return runMCP(args[1:]), true
	default:
		fmt.Fprintln(os.Stderr, "eddy: unknown argument", args[0], "(try: eddy help)")
		return 2, true
	}
}

func runMCP(args []string) int {
	httpAddr := ""
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--http":
			if i+1 >= len(args) {
				fmt.Fprintln(os.Stderr, "eddy mcp: --http needs ADDR (127.0.0.1:8766)")
				return 2
			}
			httpAddr = args[i+1]
			i++
		case strings.HasPrefix(args[i], "--http="):
			httpAddr = strings.TrimPrefix(args[i], "--http=")
		default:
			fmt.Fprintln(os.Stderr, "eddy mcp: unknown argument", args[i])
			return 2
		}
	}
	var token string
	if httpAddr != "" {
		token = os.Getenv("EDDY_MCP_TOKEN")
		if err := mcp.ValidateToken(token); err != nil {
			fmt.Fprintln(os.Stderr, "eddy mcp:", err)
			return 2
		}
	}

	// Prefer the desktop app's running Go brain via its authenticated loopback
	// control channel. Only when no app is running do we start a private local
	// brain with the same embedded runtimes.
	cfgPath := os.Getenv("EDDY_CONFIG_PATH")
	if cfgPath == "" {
		cfgPath, _ = settings.DefaultPath()
	}
	if cfgPath != "" {
		if info, err := control.ReadInfo(control.InfoPath(cfgPath)); err == nil {
			rc := control.NewClient(info)
			pctx, pcancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
			perr := rc.Ping(pctx)
			pcancel()
			if perr == nil {
				return serveMCP(control.RemoteController{C: rc}, httpAddr, token)
			}
		}
	}

	a := NewApp()
	if a.initErr != "" {
		fmt.Fprintln(os.Stderr, "eddy mcp: settings:", a.initErr)
		return 1
	}
	a.noControl = true // this process is an MCP client, not another desktop app
	a.headless = true  // no tray icon or global hotkeys: it is not the desktop window
	a.startup(context.Background())
	defer a.shutdown(context.Background())
	if a.srv == nil {
		fmt.Fprintln(os.Stderr, "eddy mcp: brain did not start:", a.backendNote)
		return 1
	}
	// Give the in-process Demo client a moment to attach, since the MCP tools
	// operate on a connected session (just like the Python control channel).
	deadline := time.Now().Add(5 * time.Second)
	for a.srv.SessionCount() == 0 && time.Now().Before(deadline) {
		time.Sleep(25 * time.Millisecond)
	}
	return serveMCP(mcp.ForServer(a.srv), httpAddr, token)
}

func serveMCP(ctrl mcp.Controller, httpAddr, token string) int {
	var err error
	if httpAddr != "" {
		fmt.Fprintln(os.Stderr, "eddy mcp: listening on http://"+httpAddr+"/mcp")
		err = mcp.ServeHTTP(context.Background(), ctrl, httpAddr, token)
	} else {
		err = mcp.ServeStdio(ctrl)
	}
	if err != nil && !errors.Is(err, context.Canceled) {
		fmt.Fprintln(os.Stderr, "eddy mcp:", err)
		return 1
	}
	return 0
}
