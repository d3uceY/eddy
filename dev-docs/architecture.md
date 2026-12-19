# Runtime architecture

The Windows port runs as one Go executable with a Wails UI and a small set of helper processes. This page covers how those pieces fit together, what starts them, and how frames and screen coordinates move between them.

## One executable, several processes

`desktop/main.go` starts Wails with the compiled React UI embedded in the executable. With no arguments, the app runs as a normal Windows GUI. The same `eddy.exe mcp` command starts an MCP stdio bridge instead; `runCLI` in `desktop/cli.go` handles the CLI paths. The bridge forwards to the running app's control channel when it can, or starts a headless private brain when no desktop app answers.

```text
eddy.exe (Go, Wails)
  React UI in WebView2  <-->  App bindings
  Go server.Server  <--ws-->  eddy-windows.exe (Rust real client)
     |  brainrpc.Client  <--stdio JSONL-->  eddy-brain-rs.exe
     |  pybridge.Client  <--stdio JSONL-->  python.exe + eddy_pybridge.py
     |  decider, modes
     |  overlay.Overlay  (Win32 layered window, same process)
  control HTTP server  <--loopback+token-->  eddy.exe mcp
```

The bundled runtimes are not linked into the Go binary. `desktop/bundle.go` verifies and extracts the contents of `desktop/bundled/` to `%LOCALAPPDATA%\Eddy\runtime\<bundle-hash>\bundled\` on first use. Each boundary uses a small protocol: JSON Lines over pipes for Rust and Python, the WebSocket v1 protocol for clients, and an HTTP JSON control channel for MCP. The app builds with `CGO_ENABLED=0`; no C ABI is involved.

The process boundaries and their owners:

- **Go app and server:** the Wails app owns the UI bindings, settings, and server lifecycle. `server.Server` owns sessions, tasks, gates, confirmations, and the latest frame.
- **`eddy-brain-rs.exe`:** one sidecar for the Rust line parser and hard gate rules. Go talks to it through `brainrpc.Client`.
- **Python bridge:** optional child process that calls the original provider adapters and prompt code. Go reaches it through `pybridge.Client`.
- **`eddy-windows.exe`:** the real Windows client. It captures frames, executes input, and connects back to the server over loopback WebSocket.
- **`eddy.exe mcp`:** a second process that bridges MCP tools to the app's control HTTP server, or to a private headless App when the desktop app is not running.

## Startup and the backend lifecycle

`NewApp` loads settings, secrets, and memory. Wails calls `App.startup`, which:

1. Creates `overlay.New()`. That starts the always-on layered window before the backend does any work, so the Drop can follow the pointer at launch.
2. Starts the backend through `startBackendLocked`: starts the `eddy-brain-rs` sidecar, creates an owner token, starts the Python bridge when available, builds the decider, starts the loopback `server.Server`, and starts the control server.
3. In the desktop app, starts hotkeys and the tray controller. The MCP-only fallback is headless and skips both, so it cannot recreate the app's tray icon after a quit.

The server listens on `127.0.0.1`, usually port 8765, and tries the next port if that one is busy. `control.Serve` uses an ephemeral port and writes `{port, token}` to `%APPDATA%\Eddy\control.json` for the MCP process.

After the server starts, the backend picks one client path:

- **Demo:** when the provider is a `fake:` provider and `UseRustClient` is off, an in-process `demoagent` connects to the server and depends entirely on generated JPEG frames. It never posts desktop input.
- **Real Windows client:** when `UseRustClient` is on, `startPersistentRustClientLocked` launches one long-lived `eddy-windows.exe --idle` with the owner token in its environment. No demo agent is started. The same live session serves the app's Submit and MCP observe/act calls.

The Rust client is started with `--seconds 86400 --yes --idle`. `--idle` keeps it connected between tasks and keeps capturing frames. The real client runs in `dry-run`, `guide`, or private `background` mode; Background needs an app selected under Privacy > Share. Drive has no Windows consent flow yet. `Submit` only starts a task on this existing session; it does not start another short-lived client.

Changing a backend-relevant setting calls `startBackendLocked` again. That stops the old server and child processes and starts them around the new settings. You do not need to move an active session around by hand.

## Wire protocol, frames, and coordinates

The contract is `protocol/eddy-protocol.v1.json`. Text WebSocket messages are JSON envelopes `{type, id, session, ts, data}`; binary messages carry media behind a 13-byte header. The Rust and Go types are generated or checked against the schema, and spec tests exercise both sides.

A session begins with a handshake that carries the client's capabilities, modes, and displays. The Rust Windows client then sends JPEG frames with `frame.meta`: sequence, width, height, display id, region when it is in private mode, and capture time. The server remembers the latest frame and a small ring of per-sequence frame mappings.

Windows and Linux frames use the macOS capture defaults: at most 1280 px on the longer edge, JPEG quality 0.7. Both clients change-gate before encoding: a 256 x 160 luma grid, a change when one point moves by more than 6, and a changed rectangle in `frame.meta.changed_rect`. A changed frame goes out at most four times a second (the 250 ms `Capture::poll_interval`), and an unchanged frame is resent once a second as a heartbeat with an empty rect. A gated cycle returns `None` from `Capture::grab`, so it does not send a frame, advance the sequence number, or send an accessibility table. `eddy_client_core::gate::ChangeGate` holds the gate; each capture backend feeds it its own luma grid before the JPEG encode. The fake backend does not gate.

`AppResponseTimeout` (1.5 s) and `ChangeThreshold` (1.5) default to the Python brain's values in `server.Config.defaults`. The first bounds the wait for a frame after an action; the 1 s heartbeat fits inside it. The second is the mean abs difference a frame must reach to count as changed.

The planner stores `changed_rect` and the client's window count on each `PlanFrame`. After a planner call returns, a newer frame whose rect is neither small (under 2% of the frame, or empty for a heartbeat) nor inside an area already seen changing asks the decider's `needs_replan` question. At 0.6 or more the loop asks for a re-plan from the new screenshot instead of running the stale plan. The Python planner watches while the model streams; the Go bridge call is not streamed, so this check runs when the call returns.

Two capture privacy rules. With `let_model_see_eddy` off (the default), `startBackendLocked` gives this process's top-level windows `WDA_EXCLUDEFROMCAPTURE` display affinity, so a monitor capture leaves out Eddy's own window and drawing overlay; turning the setting on clears the affinity. Before the JPEG encode, `WinCapture` asks UI Automation for the focused element and, when `IsPassword` is true, blacks its rectangle out of the frame. Only `IsPassword` and the bounding rectangle are read, never a value. The macOS best-effort scan for other, unfocused password fields has no Windows counterpart yet.

The mapping matters because screenshot pixels are not screen points. `desktop/internal/server/framemap.go` converts a pixel in a frame to a point on the virtual desktop, using the frame's display origin and point size (or the private region) and the frame size. A box start is adjusted by half a pixel, circles and points use the pixel centre, and a missing mapping falls back to one point per pixel. Both pointer actions and drawing verbs go through this conversion.

The command path that starts after this is covered in [Request and planner flow](request-flow.md).
