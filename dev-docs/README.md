# Eddy Windows port developer docs

These pages cover the Windows port on the `port` branch. The macOS app and the Python brain in `reference/eddy/` and `src/eddy/` are the reference implementation; do not edit the copy under `reference/eddy/`.

The port is a Go and Wails desktop app. Its Go session server talks to a Rust parser and gate sidecar, an embedded Python provider bridge, and a Rust Windows capture and input client. A Win32 overlay in the Go process owns the visible ink and the Drop.

## Pages

| Page | Read it for |
|---|---|
| [Architecture](architecture.md) | The process model, startup order, loopback servers, frames, and coordinate mapping. |
| [Request and planner flow](request-flow.md) | How a request becomes parsed lines, passes the gate, and reaches a client or the overlay. |
| [Implicit state machines](implicit-state-machines.md) | The state carried by flags, strings, timers, and queues across the server, Rust client, overlay, and UI. |
| [Overlay and Drop](overlay.md) | The layered window, vector renderer, animation state, and SwiftUI-derived movement. |
| [MCP and control](mcp.md) | How `eddy.exe mcp` reaches the running app and which tools exist. |
| [Data and settings](data-and-settings.md) | Where settings, keys, memory, and runtime files live, and when they change. |
| [Build and test](build-and-test.md) | Build commands, test commands, bundle refreshes, and how to run the app. |

## Related records

- [desktop/PARITY.md](../desktop/PARITY.md) is the parity checklist and the list of known gaps.
- [desktop/README.md](../desktop/README.md) has the phase-by-phase history.
- [changes/BACKLOG.md](../changes/BACKLOG.md) is the dated record of recent work and open items.
- [Python to Go port audit](python-port-audit.md) lists what still runs in Python and what is worth moving next.
- [AGENTS.md](../AGENTS.md) explains when and how to update these docs.

Current as of 2026-12-19.

## Repository map

| Path | What lives there |
|---|---|
| `desktop/` | The Windows app: Go control plane, Wails entry point, embedded assets, bundle extraction, settings, and the React UI in `desktop/frontend/`. |
| `desktop/internal/server/` | The WebSocket session server: handshake, frames, tasks, planner loop, gates, confirmations, accessibility queries, and the pointer lane. |
| `desktop/internal/modes/`, `desktop/internal/decider/` | Mode policy and the typed decision backends. |
| `desktop/internal/brainrpc/` | JSON Lines client for the Rust line parser and hard gate. |
| `desktop/internal/pybridge/` | JSON Lines client for the embedded Python provider bridge. |
| `desktop/internal/overlay/` | The Win32 layered overlay, vector renderer, and Drop animation. |
| `desktop/internal/control/` | Loopback HTTP control channel for a separate `eddy.exe mcp` process. |
| `desktop/internal/mcp/` | The nine MCP tools and the stdio and HTTP transports. |
| `clients/core/` | Rust session engine shared by the Windows and Linux clients. |
| `clients/windows/` | Rust Windows capture and input client: Windows.Graphics.Capture, UIA, SendInput, and hooks. |
| `clients/brain/` | Rust brain pieces: line parser, gate rules, compatibility code, and the `eddy-brain-rs` sidecar. |
| `src/eddy/` | The original Python provider adapters, prompts, and related code that the bridge calls. |
| `protocol/eddy-protocol.v1.json` | The client and brain WebSocket contract. Change this first when an envelope or payload changes. |
| `.dsh/skills/` | Project-local skill installs. The humanizer skill used for prose changes is in `.dsh/skills/humanizer/SKILL.md`. This folder is local and ignored by git. |
| `changes/BACKLOG.md` | Dated record of changes made to the port, plus current open work. |
| `reference/eddy/` | Read-only checkout of the upstream `main` branch, for comparing behaviour and constants. |

## Reading the code

Start with `desktop/main.go` for the two entry paths, then `desktop/app.go` for startup and the backend lifecycle. From there:

- The command and planner path runs through `desktop/internal/server/planning.go`.
- Frame storage, handshake, and command results live in `desktop/internal/server/session.go`.
- Coordinate conversion is in `desktop/internal/server/framemap.go`.
- The overlay timer, window, state, and presentation are in `desktop/internal/overlay/overlay_windows.go`; the Drop math is in `cursor.go`; the drawing types, geometry, and renderers are in `shape.go`, `draw_geometry.go`, `render_windows.go`, and `draw_cards_windows.go`.
- The Rust client entry point is `clients/core/src/runner.rs`, with Windows capture and input in `clients/windows/src/`.

Before changing a contract shape, edit `protocol/eddy-protocol.v1.json`, update both implementations, and update the spec tests. Before changing a drawing verb, check reference files such as `Draw.swift`, `DrawGeometry.swift`, and `DrawLayer.swift` in `reference/eddy/app/Sources/`. For the Drop's flight, read `Flight.swift`, `BuddyModel.swift`, and `Overlay.swift`. The visible cursor artwork is drawn from the contours in `desktop/internal/overlay/cursor_art_windows.go`.
