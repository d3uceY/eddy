# Windows port change backlog

This is the working record for the `port` branch. It covers changes made to the port after the phase log ended, with the open work that is still left. [The developer docs](../dev-docs/README.md) explain how the current architecture works; [desktop/PARITY.md](../desktop/PARITY.md) remains the parity checklist. Keep this file current as described in [AGENTS.md](../AGENTS.md).

Newest work goes first under **Done**. A useful entry says what was wrong, what changed, what was checked, and where to read more. Items move between **Open** and **Done** as they are worked on.

## Open

- [ ] Add the overlay interactions the reference has: hover close button, click to dismiss, window tracking, element tracking, and the confirm/stop controls.
- [ ] Add the remaining Drop states: state glyphs, bubbles, reduced-motion support, and state-aware hold behaviour.
- [ ] Work through the wider parity gaps in [desktop/PARITY.md](../desktop/PARITY.md): live mode, the Dexter pointer lane, self-update, and the macOS-style parent accessibility chain.
- [ ] Add a best-effort scan for unfocused password fields on Windows. The focused field is masked now; macOS also scans the front app's fields on a timer.

## Done

### 2026-12-19: Speech removed from the Windows app

**What changed.** Removed the Voice settings pane, the Voice/voice-model fields from settings and snapshot JSON, the Talk shortcut and hold-to-talk hotkey, Windows System.Speech input, SAPI spoken replies, speech model download/status/transcription, and the bridge speech ops. Deleted the speech-only Go files and tests, the bundled `eddy/audio` package, and ONNX Runtime, NumPy, onnx-asr and sympy from the embedded Python site-packages. The bundle builder installs only httpx now. Removed the Whisper Small downloads from `%USERPROFILE%\.eddy\models` and `.scratch\local-stt\models`. Updated the Windows docs and generated Wails models; onboarding no longer implies voice.

**Why.** The user does not want speech input or spoken replies in Eddy.

**Checks.** TODO

**Still left.** The upstream macOS/Python reference and `src/eddy` speech code are unchanged (out of scope for the Windows app); named live mode remains unported.

**Where to read.** [desktop/PARITY.md](../desktop/PARITY.md), [Windows README](../desktop/README.md), [Implicit state machines](../dev-docs/implicit-state-machines.md), [Python port audit](../dev-docs/python-port-audit.md).

### 2026-12-19: MCP back on stdio; in-app HTTP server reverted

**What changed.** Reverted the in-app MCP server and the Settings > General MCP card added earlier the same day. `eddy.exe mcp` is again the transport: it attaches to the running app through the loopback control channel, or starts a private headless App when no control channel answers. Removed `mcp_enabled`, `mcp_running` / `mcp_url` / `mcp_error`, `mcp.json`, the HTTP service and its tests, and restored the frontend and stdio-era docs. Rebuilt the executable. The DSH Eddy connector is back on its bundled `transport: stdio` definition and enabled.

**Why.** Streamable HTTP adds a loopback HTTP round trip to every MCP call. The user chose stdio for speed and asked to revert the HTTP implementation.

**Checks.** `go vet ./...`, `go test ./... -count=1`, `npm run build`, and `wails build -clean -nocolour` pass. Live check: after the rebuild port 8766 is closed, DSH starts `eddy.exe mcp` (stdio), and `eddy_tasks` answers through it. The HTTP-only `mcp_enabled` setting and `mcp.json` token file were removed.

**Still left.** The old stdio tradeoff is back: with the desktop app closed, an enabled connector can start a private headless `eddy.exe mcp` that outlives the GUI. Disable the connector to stop that. The Doop Settings frame still shows the MCP server card from the previous design pass; it is not implemented.

**Where to read.** [MCP and control](../dev-docs/mcp.md) and [runtime architecture](../dev-docs/architecture.md#startup-and-the-backend-lifecycle).

### 2026-12-19: MCP helper no longer brings back the tray icon after Quit

**What changed.** `eddy.exe mcp` now sets `App.headless` on its standalone fallback path. Headless startup still creates the overlay and backend, but `startHotkeysLocked` and `startTrayLocked` return early. This path runs when no desktop control channel answers.

**Why.** With the desktop app closed, the DeepSeek Harness `eddy-mcp` connector launches `eddy.exe mcp`. That helper used to construct a full App and install the same Eddy tray icon and global hotkeys. Clicking Quit on that icon called Wails Quit without a Wails context, the connector respawned the helper, and the icon came back, which looked like the app had restarted. The helper is not the desktop app; the fix removes its window chrome. The connector still starts one headless helper by design; disable the `eddy-mcp` plugin to stop that too.

**Checks.** `go test ./... -count=1` and `go vet ./...` pass. New `TestHeadlessModeSkipsTrayAndHotkeys` covers both guards; the rebuilt executable was checked with the connector respawning the helper.

**Where to read.** [MCP and control](../dev-docs/mcp.md) and [runtime architecture](../dev-docs/architecture.md#startup-and-the-backend-lifecycle).

### 2026-12-19: Finish the capture parity gaps: changed_rect, self-window, password field, Linux

**What changed.** The Go planner now consumes `frame.meta.changed_rect`. The session stores the rect and the client's window count on the frame and `PlanFrame` carries them. After the planner text returns, `planTask` applies the Python planner's `_replan_watch` tests: a rect under 2% of the frame or an empty heartbeat rect is small and ignored, areas already seen changing on their own are remembered (16, margin 8 px), and any other new frame asks the decider's `needs_replan` question. At p >= 0.6 the script is dropped and the loop re-plans from the new screenshot with the reference feedback. The bridge call is not streamed, so this check runs when it returns, not while the model writes. `let_model_see_eddy` now works: `ownwindows_windows.go` gives every top-level window of this process `WDA_EXCLUDEFROMCAPTURE` when the setting is off and clears the affinity when it is on; `startBackendLocked` applies it and the setting is backend-relevant. Windows password fields: `win/secure.rs` asks UI Automation for the focused element and, when `IsPassword` is true, takes only its bounding rectangle; `frame::mask_screen_rect` blacks that screen rect (2 px pad, clipped, scaled) out of the frame before JPEG encoding. The shared `eddy_client_core::gate::ChangeGate` moved out of the Windows crate; Linux X11 and Portal now use it too, their `Canvas::fit` caps the longer edge at 1280 (box filter, aspect kept; the `--max-width` flag name stays), and they poll at 250 ms with the 1 s heartbeat and send `changed_rect`. `clients/README.md` and both developer docs are updated.

**Why.** These were the four gaps listed as found-but-not-fixed in the entry above: the new changed rect went nowhere, the self-view toggle was dead, password pixels were not masked, and Linux still had the old width-only uncapped-by-height, un-gated capture.

**Checks.** `cargo check --workspace --all-targets --locked`, `cargo test -p eddy-client-core -p eddy-windows -p eddy-linux --locked`, `go vet ./...`, `go test ./... -count=1`, `go test -race ./internal/server ./internal/overlay -count=1` and the clean Wails build pass. New tests: Go changed-rect storage, small-change/exact-2% and window/size cases, already-changing areas; a real top-level window's display affinity; `mask_screen_rect` scaling, padding and clipping; the shared gate and the Linux 1280 long-edge sizes.

**Still left.** Windows masks only the focused password field; the macOS best-effort scan for other fields is not ported. The stale-plan check runs after the planner call returns (the Go bridge is not streamed), so a late frame is caught before commands run, not mid-stream. `WDA_EXCLUDEFROMCAPTURE` needs Windows 10 2004 or later.

**Where to read.** [Architecture](../dev-docs/architecture.md#wire-protocol-frames-and-coordinates), [request and planner flow](../dev-docs/request-flow.md), and the Linux section of [clients/README.md](../clients/README.md#linux-client).

### 2026-12-19: Windows frames at 1280 px, change-gated with a heartbeat

**What changed.** The Rust Windows client now uses the macOS capture defaults: 1280 px on the longer edge (was 1920) and JPEG quality 0.7. `frame::ChangeGate` ports macOS `FrameGate`: a 256 x 160 luma grid, a change when any point moves by more than 6, and the changed rect in frame pixels. `WinCapture::encode` gates before the JPEG encode. A changed frame goes out at most four times a second (the runner now reads `Capture::poll_interval`: 250 ms for Windows, the old 1 s for fake and Linux); an unchanged view is resent once a second with an empty `changed_rect` as the heartbeat. `Capture::grab` returns `Option<Frame>`, so a gated cycle sends no frame, does not advance the sequence, and does not send an accessibility table. `frame.meta.changed_rect` now carries the gate's rect. Also defaulted `server.Config.AppResponseTimeout` to 1.5 s and `ChangeThreshold` to 1.5: the built-in config had left both at zero. Rebuilt `desktop/bundled/eddy-windows.exe`; the Wails build failed on the running app's locked exe, so the old exe was renamed `desktop/build/bin/eddy.exe.running` and a non-clean build wrote the new `desktop/build/bin/eddy.exe`.

**Why.** At 1080p the Windows client sent the frame unscaled at 1920x1080, 2.25 times the pixels of the 1280x720 macOS frame. It also sent a frame every second whether or not the screen changed, never sent `changed_rect`, and the zero timeout/threshold meant the after-action fresh-frame wait and the changed-frame check never used the reference values outside tests.

**Checks.** `cargo check --workspace --all-targets --locked`, `cargo test -p eddy-client-core -p eddy-windows --lib --locked`, `cargo test -p eddy-client-core --test session_fake --locked`, `go test ./... -count=1`, `go vet ./...`, `go test -race ./internal/server ./internal/overlay -count=1`, and `git diff --check` pass. New tests cover the grid/luma sampling, threshold and accumulation, changed-rect scaling, the 1 s heartbeat, the new default thresholds, and a `None` grab sending nothing while keeping the sequence.

**Found at the time; all four were fixed the same day in the follow-up entry above (only the focused-field-only password limit remains open).** The Go planner ignored `frame.meta.changed_rect` (the Python planner's `_small_change` and `_already_changing` had no Go counterpart). `let_model_see_eddy` was a settings toggle with no Go use, and Windows full-screen capture included Eddy's own overlay windows (macOS excludes its own windows by default). Windows capture did not blank password-field pixels the way macOS `SecureFieldMask` does; UIA still never reads their values. The Linux client capped by width only at 1920 and did not change-gate.

**Where to read.** [Architecture](../dev-docs/architecture.md#wire-protocol-frames-and-coordinates) and [request and planner flow](../dev-docs/request-flow.md).

### 2026-12-19: Build the Doop UI in the Wails frontend

**What changed.** Rebuilt the React shell around the simplified Doop screens: a token-based stylesheet, local Geist and Geist Mono fonts, the cursor mark and icon components, the Home view, three onboarding steps and all seven settings panes. Home no longer shows brain internals. Provider, model, decider and API-key controls now live under an Advanced settings disclosure on Models, so no existing handler was dropped. The Wails window opens at 1320×900 (minimum 1000×700) with the new ground colour, and the built frontend assets were refreshed.

**Why.** Bring the reviewed design into the app and keep technical controls out of the main reading path.

**Checks.** `npm run build` and `go test ./... -count=1` pass. Captured every screen in headless Chrome with mocked Wails bindings at 1320×900, plus key screens at 1000×700. That caught a Home column collision at the minimum width; fixed it and recaptured. `git diff --check` passes.

**Still left.** The packaged Wails app was not opened in this pass. Mocked screenshots covered rendering and navigation, not live backend calls.

**Where to read.** [Developer docs](../dev-docs/README.md), [implicit state machines](../dev-docs/implicit-state-machines.md#10-onboarding-and-the-shell), and [AGENTS.md](../AGENTS.md).

### 2026-12-19: Plain-language UI copy and writing rule

**What changed.** Rewrote the Eddy Doop screens with the `humanizer` and `concise-text` skills: cut repeated lines, decorative kickers and breadcrumbs, dropped the dead updates toggle, and replaced implementation wording with plain labels. Added the rule to [AGENTS.md](../AGENTS.md): load both skills for UI copy, README text and docs.

**Why.** The screens were explaining the app instead of helping someone use it.

**Checks.** Read the final copy screen by screen. All 11 Doop frames pass `inspect_frame` with no problems. `git diff --check` passes. No app source changed.

**Still left.** No React UI strings were changed; this pass covers the Doop design and the agent rule.

**Where to read.** [AGENTS.md](../AGENTS.md), [developer docs](../dev-docs/README.md).

### 2026-12-19: Fix task run, Act cancellation, and held-input state

**What changed.** Closed the state leaks from the [implicit state machine audit](../dev-docs/implicit-state-machines.md). The stop paths now use `Server.stopTaskIfActive` so `Session.close` and `stopCurrent` cannot overwrite a task that is already `done`; `planTask` also exits before another turn when its task is terminal. `Act` now owns a cancellable context in `taskCancel`, so Stop, a client disconnect, or session close reaches an in-flight confirmation. `GateCheck` now receives the client's reported held keys, and the Rust sidecar normalizes those names with `reported_held`. Task end, the end of `Act`, and every input NACK call `clearHeldInput`, which clears the stored report and sends the gate's existing `release all`. Rebuilt and refreshed [eddy-brain-rs.exe](../desktop/bundled/eddy-brain-rs.exe). Also fixed the two UI leaks: a failed onboarding save now shows in the wizard, and the stop button's hover state is now set from the pointer tick.

**Tests.** Added [state_machine_test.go](../desktop/internal/server/state_machine_test.go) with four server tests (Act stop, terminal state after disconnect, reported held keys, and held clearing at task end and on NACK) and a Rust daemon test for `ctrl` to `control` normalization.

**Checks.** `go test ./... -count=1`, `go test -race ./internal/server -count=1`, `go vet ./...`, `cargo test -p eddy-brain-rs --locked --manifest-path Cargo.toml`, and the frontend `npm run build` pass.

**Still open.** The audit's mode copy between the server and the Rust client was not changed. Onboarding still has a copied draft, and no general task transition table was added.

**Where to read.** [Implicit state machines](../dev-docs/implicit-state-machines.md), [request flow](../dev-docs/request-flow.md), and [overlay and Drop](../dev-docs/overlay.md).

### 2026-12-19: Implicit state machine audit

**What changed.** Added [Implicit state machines](../dev-docs/implicit-state-machines.md), an inventory of the eleven places where flags, strings, timers, queues, or channel entries decide what happens next. It covers the task lifecycle, planner run and status label, confirmation and command waits, held input and the gate, the user-takeover kill switch, the Rust command queue, the Drop and drawing animations, backend lifecycle, onboarding, voice capture, and the copies of the mode state. The [developer docs index](../dev-docs/README.md) links to it.

**Found.** Two transitions were reproduced with temporary server tests, then those tests were removed. `Act` sets `busy` without setting `currentTask` or `taskCancel`, so `Server.Stop` does not cancel an in-flight confirmation; planner `task done` on the current task can be overwritten to `stopped` when the one-shot client closes before `currentTask` clears. The page also describes, without a reproduction, the held-key drift between the Rust client, the Go session, and the brain gate.

**Checks.** Traced the writers and readers of each state. Ran the two temporary Go tests in `desktop/internal/server`; both reproduced the gaps above. No app code changed.

**Follow-up.** The task/Act and held-input leaks, the onboarding error, and the stop-button hover were fixed later the same day; see the entry above. The mode copy is still open, and no general transition table was added.

**Where to read.** [Implicit state machines](../dev-docs/implicit-state-machines.md).

### 2026-12-19: Audit cleanup — dead Go helpers and the Python prompt fallback

**What changed.** Applied the ponytail-audit cuts after a green baseline run. Removed: `modes.PointerTolerance` and `pointer.go` (no caller); `brainrpc.Client.FlushStream`; `decider.AddressedToAgent`/`NeedsReplan`; `protocol.Bool`/`Flt`/`ValidModeName`; `Server.nowForSession`, `(*Session).modeSnapshot`; `overlay.mul`; and the write-only `Shape.Icon` field. The Python bridge's prompt fallback and `from eddy.brain.prompt import ...` are gone — Go always sends the messages. That let the bundled Python `eddy` tree shrink from 107 `.py` files to the 35-file import closure (providers, audio, config, redact, commands, draw, keys, tlds, safety/egress); the bundled bridge copy was synced. The duplicate bridge script copy was **not** removed: `go:embed all:bundled` needs it present before `build-bundle.ps1` runs, so deleting it would break `wails build`.

**Checks.** Ran `go vet ./...` and `go test ./... -count=1` before the cuts (all pass), then again afterwards (all pass). `go test ./internal/pybridge` passes against the trimmed bundle, and every kept provider module imports cleanly with the bundled Python 3.13 runtime.

### 2026-12-19: Planner prompt builder ported to Go

**What changed.** Ported `eddy/brain/prompt.py` to `desktop/internal/plannerprompt`: `SystemPrompt` and `BuildContext` mirror the Python keyword API, including the platform, guide, drawing, element, pointer, language and norm1000 options. The prompt text was generated verbatim from the Python constants (`prompt_data.go`) rather than retyped; `PlainNote` ports the note-marker regex and `LanguageName` the pure ISO name lookup from `audio.stt` (no audio code). `pybridge.Plan` now builds the system+user messages in Go (`planMessages`) and sends them in the request; the bridge's `_plan` uses `messages` when present and keeps the old prompt path as a fallback.

**Checks.** `internal/plannerprompt/testdata/prompt_golden.json` was generated by the bundled Python for 7 system-prompt configurations and 3 context cases; the Go test compares every output byte-for-byte and passes. The pybridge and plannerprompt tests pass, and the bridge script copy in `bundled/python` was synced.

**Not done.** The rest of the ranked list is still Python: `providers/*` (the bridge still starts Python for provider HTTP), `live/*`, `point/dexter.py`, `redact.py`, `accounts.py`, `catalog.py`. Audio and self-update stay out of scope.

**Where to read.** [Python to Go port audit](../dev-docs/python-port-audit.md).

### 2026-12-19: Python-to-Go audit

**What changed.** Added [dev-docs/python-port-audit.md](../dev-docs/python-port-audit.md): what the Go brain already owns, the six operations the Python bridge is still launched for (plan, chat and the speech helpers), and a ranked list of stdlib-only candidates. The prompt builder (`brain/prompt.py`) is first; provider adapters are next; live and Dexter need their runtime first; audio/voice models and self-update are out of scope.

**What was not done.** This pass is an audit only; no Python module was ported or removed and the bridge still serves the same six operations.

### 2026-12-19: Hover close, click-to-dismiss and the state label pill

**What changed.** The overlay now takes the pointer only where it matters. `interact_windows.go` ports `DrawHitTest`: the box interior and note cards stay click-through, strokes hit inside `max(12, width + 8)`, labels, step badges and text are solids and an answer card is a full target. A drawing's 18 px close button is drawn while it is hovered (the shape gets a `uid` hover key). `WS_EX_TRANSPARENT` is gone; `WM_NCHITTEST` returns `HTCLIENT` only on a hit and `HTTRANSPARENT` otherwise; `WM_LBUTTONDOWN` dismisses a hit shape, its close button or an answer card; `WM_MOUSEACTIVATE` returns `MA_NOACTIVATE`. `Overlay.SetOnDismiss` gives the server the removed `@id` (none when unnamed), and `Server.UserDismissedDraw` records the same planner note as a client `draw.event`.

`session.sendLabel` also feeds `Overlay.SetStateLabel`. The new `state_pill_windows.go` draws the reference's `LabelPill` under the Drop: state dot (amber for waiting/paused, red for error, green for done, otherwise the cursor blue), the state word, and an 18 px stop button. The stop button is part of the hit test; its callback is wired to `Server.StopAll` in `app.go`.

**Still open.** Window/element tracking, the answer card's Copy/close, Drop state glyphs, speech bubbles, reduced motion, the confirm pill, the drawing context menu and Esc-to-clear.

**Checks.** New `interact_windows_test.go` covers the close rects, the click-through interior, the stroke band, hover-only close hits, answer/note card targets, faded drawings and dismiss callbacks. `go vet ./...` and `go test ./... -count=1` pass. The app was rebuilt; a live hover on a box edge showed the close button, a real click on it dismissed the box, and a screenshot confirmed it.

**Where to read.** [Overlay and Drop: Drawing interactions](../dev-docs/overlay.md#drawing-interactions) and [State label and stop button](../dev-docs/overlay.md#state-label-and-stop-button).

### 2026-12-19: Soften the vector cursor shadow

**What changed.** The vector cursor's navy halo was too heavy at its reference-matched settings. Dialled it down: the shadow silhouette is 1.04× the body (was 1.15×), the three box-blur passes use radius 2 (was 3), gamma is 0.8 (was 0.25), and the shadow is composited at 30% opacity (was 95%). It now reads as a faint soft shadow instead of a dark outline. The shadow pixel test now counts low-alpha halo pixels (8–120), since its old predicate assumed the heavier shadow.

**Checks.** `go test ./internal/overlay -count=1` passes; the rendered preview and a live screenshot show the subtle halo.

**Where to read.** [Overlay and Drop: Cursor artwork](../dev-docs/overlay.md#cursor-artwork).

### 2026-12-19: Blue cursor drawn from vector paths instead of a sprite

**What changed.** Replaced the embedded `cursor.png` sprite with procedural art in `desktop/internal/overlay/cursor_art_windows.go`. Three closed contours — the pale-rimmed silhouette, the light-blue plate, and the deep inner fold — were traced from the supplied reference and scaled into the same 64×67 box. `closedCatmull` smooths them with the Catmull-Rom cubic used for ink. `drawDrop` transforms those paths through `dropPose` (the unchanged tilt and swell pose) and fills each with a linear gradient sampled from the reference: rim `#E8F1FE` → `#C7DAFB`, plate `#2B80FD` → `#4697FF`, fold `#0D5DF8` → `#0238C9`. `fillPolygonGradient` uses the rasterizer's per-pixel coverage for antialiasing. The shadow is a 1.15× silhouette run through three float box-blur passes and gamma-opened into the same soft navy halo as the reference.

The hotspot, centre, flight, hold, and trail are unchanged. Deleted `cursor.png`, `cursor_sprite_windows.go`, and the old sprite test. New `cursor_art_windows_test.go` checks the anchors, the tilt pose, gradient and blur helpers, and that a render has blue plate and shadow pixels.

**Checks.** Overlay tests pass, and a rendered preview was compared side by side with the reference at the same 64×67 scale. Full `go vet ./...` and `go test ./... -count=1` run below. The app was rebuilt and the live cursor checked.

**Where to read.** [Overlay and Drop: Cursor artwork](../dev-docs/overlay.md#cursor-artwork).

### 2026-12-19: Full draw-verb coverage in the Win32 overlay

**What changed.** The overlay now handles every draw verb the reference's `Draw.swift` parses: `stroke`, `pen`, `marker`, `step`, `card`, `answer`, `erase`, and the `el_*` element forms, on top of the circle, ellipse, box, highlight, arrow, line, label, text, and point_at it already drew. `overlayArgs` maps ink paths and element rectangles into screen points, turning `pen`/`marker` start-plus-moves into an absolute point list. `Shape` gained the ink path, step number, id, icon, element target, and connector fields.

Ink follows the reference's Catmull-Rom smoothing and length-based pace; markers default to width 16 at 38% opacity. Step badges are numbered discs with a pop and a label. Notes and answers are wrapped Freefall cards; answers parse the reference's markdown subset (headings, bullets, numbered steps, code blocks, rules). `erase @id` removes a named drawing, a redrawn `@id` replaces the old one, and `erase X Y W H` removes what the rectangle touches. Element shapes use `DrawGeometry.placeOnElement`, including the arrow-from-outside and the card leader. Painting now shifts shapes and the Drop into window coordinates when the virtual screen starts at a negative origin.

**Still open.** Cards are display-only: the hover close button, click-to-dismiss, window and element tracking, and the answer card's Copy/close actions are not wired. Free answers land at the virtual screen's top-right rather than the pointer's display. Card surfaces are translucent white without blur, and inline markdown markers are stripped instead of styled.

**Where to read.** [Overlay and Drop: Drawings](../dev-docs/overlay.md#drawings), with tests in `desktop/internal/overlay/draw_test.go`, `desktop/internal/overlay/shape.go`, `desktop/internal/overlay/draw_geometry.go`, and `desktop/internal/overlay/draw_cards_windows.go`.

**Checks.** `go vet ./...` and `go test ./... -count=1` pass in `desktop/`. The app was rebuilt and restarted. Live `eddy_act` runs drew a stroke, pen, marker, box with label, step badge, note card, and a markdown answer, confirmed in screen crops; `erase @id` removed a named circle and an erase rectangle removed the box.

### 2026-12-19: Blue reference cursor and overlay palette

**What changed.** Replaced the vector teardrop Drop with the supplied blue cursor image. `desktop/internal/overlay/cursor.png` is a 64×67 RGBA sprite cropped from that reference and resized with premultiplied alpha, keeping its gradient, pale outline, and shadow. `cursor_sprite_windows.go` decodes it once, swaps the channels for the painter's BGRA canvas, and measures the opaque body for two anchors: the top-left hotspot `(18,20)` and the rotation centre `(32.5,34.5)`. At rest the sprite is copied at its native size with the hotspot on the target. During flight it is scaled and tilted about the body centre with a bilinear transform; whole-pixel rest frames use a direct copy.

The rest of the overlay now uses the same blue palette: `defaultInkRGB` is `0x2C80FC`, `cursorEffectRGB` is `0x4A9BFF` for trails and ripples, `cursorOutlineRGB` is `0xD0E1FC` for label rims, and `cursorShadowRGB` is `0x111623` for halos and text shadows. Explicit `color` values on a draw line still override the default ink.

**Checks.** The overlay tests, including a sprite anchor and palette test, pass. `go vet ./...` and `go test ./... -count=1` pass. The app was rebuilt and restarted; live screenshots show the blue cursor at rest and after landing, plus the blue label and ripple. A new docs section in [dev-docs/overlay.md](../dev-docs/overlay.md#cursor-artwork) describes the sprite path.

### 2026-12-19: Developer docs split into `dev-docs/`

Replaced the single root `DEV.md` with [dev-docs/](../dev-docs/README.md). The guide is now split by topic: [runtime architecture](../dev-docs/architecture.md), [request and planner flow](../dev-docs/request-flow.md), [overlay and Drop](../dev-docs/overlay.md), [MCP and control](../dev-docs/mcp.md), [data and settings](../dev-docs/data-and-settings.md), and [build and test](../dev-docs/build-and-test.md). The [dev-docs index](../dev-docs/README.md) links them and holds the repository map.

Updated [AGENTS.md](../AGENTS.md), the root [README.md](../README.md), and every link in this backlog to use the new pages. All relative links and heading anchors were checked.

### 2026-12-19: Developer guide, change record, and humanizer skill

Added the developer guide to describe the port's process model, request path, planner loop, overlay, MCP control channel, data files, and build steps. Its current form is the [dev-docs directory](../dev-docs/README.md). This folder records dated changes and open work.

Cloned `https://github.com/blader/humanizer` and copied its `skills/humanizer/` folder to `.dsh/skills/humanizer/` at commit `a7d8ee0` (skill version 5.0.0, MIT). The humanizer skill is now available for prose edits. [AGENTS.md](../AGENTS.md) now asks future agents to keep this file current, point to the relevant dev-docs page, and use that skill when writing the notes. The root README links to both files under Contributing. The relative links and heading anchors resolve.

Related: [developer docs](../dev-docs/README.md), [AGENTS.md](../AGENTS.md).

### 2026-12-19: SwiftUI Drop and ink renderer

**What was wrong.** The overlay could map frame coordinates correctly, but its drawing was a GDI placeholder. A `point_at` was a red crosshair with raw red text, there was no moving cursor, and outlines appeared all at once. It did not resemble the SwiftUI overlay it was meant to port.

**What changed.**

- Added `desktop/internal/overlay/cursor.go`, a pure Go cursor model ported from the reference. It follows the pointer with a spring, flies along an upward quadratic Bézier with ease-in-out progress, a 12-dot trail, tilt, swell, landing ripple, and a hold before returning.
- Added `desktop/internal/overlay/render_windows.go`. It renders antialiased vector outlines, round caps and joins, curved arrows, a glow and dark halo, highlight fill, eased stroke-in motion, fading, and Freefall label pills. At that point the cursor shape came from `DropShape`; its label metrics and flight still follow `DrawMetrics` and `DrawRenderer`.
- Reworked `desktop/internal/overlay/overlay_windows.go`: per-pixel alpha via a 32-bit DIB and `UpdateLayeredWindow`, a 16 ms timer that advances animation state, and an always-on Drop created at app startup. It also reads labels, colour, width, and straight-arrow options from draw lines.
- Added `actionTarget` in `desktop/internal/server/framemap.go`. After the gate, pointer actions call `Overlay.FlyTo` with the mapped point before the wire command. `point_at` starts its own flight from `ApplyDraw`; draw verbs do not fly the Drop. `line`, `label`, and `text` now go through the overlay path as well.
- Added `golang.org/x/image` v0.41.0 for the vector rasterizer and text faces. Updated `desktop/README.md` and `desktop/PARITY.md` to match the new overlay.

**Checks.** `go vet ./...`, `go test ./... -count=1`, and `go test -race ./internal/overlay ./internal/server -count=1` pass. The app was rebuilt and restarted. Screen bursts captured the Drop in flight and the box, circle, and arrow appearing mid-stroke; after landing, the label pills were visible. The earlier `eddy_act` point test showed both the Drop and its label on the second monitor.

**Adapted from SwiftUI rather than copied exactly.** The Gaussian glow is approximated with stacked translucent strokes, and the Drop uses a solid fill plus a highlight instead of the exact gradient. Motion and shape are display-only; the action still runs at once, as in the reference.

Related: [Overlay and Drop](../dev-docs/overlay.md), [Runtime architecture: Wire protocol, frames, and coordinates](../dev-docs/architecture.md#wire-protocol-frames-and-coordinates), `desktop/internal/overlay/cursor_test.go`, and the framing tests in `desktop/internal/server/framemap_test.go`.

### 2026-12-18: Display-safe overlays and one lasting real client session

**What was wrong.** Overlay coordinates were treated as screen positions when they were really screenshot pixels, so marks landed in the wrong place on the second display. Also, the real Rust client was started per Submit, finished when the task ended, and left MCP with no live session to observe or act on.

**What changed.**

- Added `desktop/internal/server/framemap.go`. The session stores display geometry from `session.create` and a small per-sequence frame map from `frame.meta`. `overlayArgs` converts point, circle, box, arrow, line, label, and text coordinates into virtual-screen points, including private-region capture.
- Added the Rust client's `--idle` path in `clients/core/src/runner.rs`, with matching Windows and Linux backend checks. In idle mode the client stays connected, keeps capturing frames between tasks, and answers commands. `startPersistentRustClientLocked` in `desktop/rustclient.go` launches one client for the app; `App.startup` and `App.Submit` use that same session. The demo agent is not started alongside it, so there is only one live session for the UI and MCP.
- Rebuilt the Rust client and copied it to `desktop/bundled/eddy-windows.exe`. Rebuilt the app. The live config was switched to `use_rust_client: true`, `capture_mode: app`, `private_app: Brave`, and `mode: background`. A copy of the prior config is in `.scratch/eddy-config-before-fix.json`.

**Checks.** Go tests, `go vet`, and the Rust client tests passed. Through MCP, `eddy_observe` returned a real 1920×1160 Brave frame, a point drawn at frame (960, 580) landed on the secondary display over Brave, the accessibility pointer lane drew an element point, and scrolling changed the page and returned it to the top. Background input still needs the target window topmost; that refusal is intentional and matches the Rust client's safety check.

Related: [Runtime architecture: Startup and the backend lifecycle](../dev-docs/architecture.md#startup-and-the-backend-lifecycle), [Runtime architecture: Wire protocol, frames, and coordinates](../dev-docs/architecture.md#wire-protocol-frames-and-coordinates), [Overlay and Drop](../dev-docs/overlay.md).
