# MCP and control

`eddy.exe mcp` is a second process. It speaks MCP on stdio and reaches the running app through a loopback HTTP control channel. The app and MCP do not share memory or open a second session.

## How `eddy.exe mcp` attaches

`control.Serve` listens on `127.0.0.1` on an ephemeral port. It writes `{port, token}` to `%APPDATA%\Eddy\control.json`, beside the config folder. The server checks the bearer token in constant time. The endpoint exists only while the app is running.

The MCP process reads `control.json`, then sends the same operations the UI uses to `server.Server` and its active `Session`. That is why the current mode, confirmation rules, and safety gate apply to MCP actions too. If MCP starts before the app, there is no live session or control file to use; start the app first.

## Tools

The server exposes nine tools: `eddy_observe`, `eddy_run_task`, `eddy_task_status`, `eddy_tasks`, `eddy_act`, `eddy_point`, `eddy_decide`, `eddy_stop`, and `eddy_set_mode`. They are built on `github.com/mark3labs/mcp-go`; `desktop/internal/mcp` also has an HTTP handler behind a bearer check for the HTTP transport.

`eddy_observe` returns the latest JPEG frame, its sequence, the current mode and label, and task state. `eddy_act` parses each line and runs it through the same gate and mode checks as planner lines. `eddy_point` uses the accessibility pointer lane unless it is given coordinates or a draw line. See [Request and planner flow](request-flow.md) for the gate path and the pointer lane.

## Relations

- The control server is in `desktop/internal/control/`; its writer for the token file is `control.Serve`.
- The tool schemas and handlers are in `desktop/internal/mcp/`.
- The WebSocket session and `Session.Act` are in `desktop/internal/server/`.
- Runtime file locations are listed in [Data and settings](data-and-settings.md).
