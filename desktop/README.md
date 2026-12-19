# Eddy for Windows (Wails port)

A Windows desktop port of Eddy. One executable, built with **CGO_ENABLED=0**, embeds:

- the **Go** control plane (Wails app, WebSocket v1 server, MCP via mcp-go, modes, deciders, tasks, config, key storage);
- the **Rust** brain sidecar (streamed command-line grammar, gate rules) and the original Rust Windows capture/input client;
- a **Python 3.13** runtime with the original provider adapters and a tiny JSONL planner bridge.

The original Swift/macOS app and Python brain remain the reference. Nothing under reference/ is modified.

## Build

~~~powershell
cd desktop
go test ./...
wails build              # CGO_ENABLED=0 works; Windows only
~~~

The built single file is desktop/build/bin/eddy.exe. To regenerate the embedded runtimes as well:

~~~powershell
powershell -File desktop/scripts/build-bundle.ps1 -HostPython <python-with-pip>
~~~

The script builds both Rust release binaries, downloads the hash-pinned python.org embeddable 3.13.11 archive, installs httpx for the provider bridge, copies the eddy package and calls wails build. The bundle under desktop/bundled is the output of that script.

## How the three runtimes fit in one binary

~~~text
eddy.exe
  Go + Wails/WebView2 + embedded React UI
  embedded bundled/
    eddy-brain-rs.exe      Rust: line parser + gate rules (JSONL stdio RPC)
    eddy-windows.exe       Rust: Windows.Graphics.Capture, UIA, SendInput, hooks
    python/                    CPython 3.13 embeddable + original eddy package + httpx
      eddy_pybridge.py     JSONL stdio RPC: provider adapters -> planner text
~~~

On first launch the Go app verifies a content hash of the embedded bundle and extracts it below
%LOCALAPPDATA%\Eddy\runtime\<hash>\bundled\. This is the only way three runtimes share one .exe without
cgo: typed JSON Lines over stdin/stdout. Rust never links to Go; Go never links to C.

Runtime data:

| What | Where |
|---|---|
| Settings JSON (all Swift settings fields; created on first load) | %APPDATA%\Eddy\config\config.json |
| API keys (encrypted per-user with Windows DPAPI) | %APPDATA%\Eddy\secrets.json |
| Extracted Rust/Python runtimes | %LOCALAPPDATA%\Eddy\runtime\<bundle-hash>\bundled\ |
| Built executable | desktop\build\bin\eddy.exe |

API keys are never written to config.json. config.json is created when the app loads if it is missing, using the same defaults as the Swift AppState (Windows chords: Ctrl+Space and Ctrl+Shift+Space).

## Live request path

1. Go's server listens only on loopback at ws://127.0.0.1:8765/v1/session (next port if busy) with an owner token.
2. The in-process Demo WebSocket client (demoagent) sends a generated JPEG and answers protocol commands; it never posts input.
3. Submit calls the Python planner bridge. The bridge uses the original
   eddy.brain.prompt.build_context/system_prompt and eddy.providers.get_provider, so hosted adapters can be used with the same prompts as the reference. The selected provider's key is read from DPAPI and passed only to that child.
4. Python returns planner text. Go feeds it to the Rust stream parser over JSONL. Complete lines come back incrementally; the Rust gate checks hard rules, Go's decider scores risk, modes/confirmations decide, and the Window client acknowledges each command.
5. If the Python runtime or a provider key is missing, the scripted Demo falls back to the equivalent built-in script. Demo works offline.

### Real Windows capture/input

Privacy > "Use the Rust Windows client for real screen capture" starts one long-lived eddy-windows.exe
client against the same Go brain (dry-run, Guide, or Private Background). The client runs with --idle:
it keeps sending frames and answering commands between tasks, so MCP observe/act and the app's Submit use
the same live session. Relevant setting changes rebuild the backend and restart the client. It is the
existing Rust Windows implementation: Windows.Graphics.Capture, UI Automation, SendInput, Esc-twice hooks,
Private mode pid binding, password-safe UIA and background app-targeted input. The client is given the
owner token only in its env (never arguments); it proves the token before sending any frame. Background
mode needs Privacy > Share: Private mode: one app plus that app's name. The default is off, so
onboarding/Demo do not capture the screen.

## Phase log

| Phase | Result | Checks |
|---|---|---|
| 1. Reference map | Swift settings fields, protocol schema, mode rules, decider wording and Python control shapes read from the reference docs/source. | no code change to reference |
| 2. Go settings and config | JSON settings store, first-launch creation, atomic saves, unknown-field tolerance, normalization; DPAPI secrets. | internal/settings, internal/secrets |
| 3. Go modes and decider | dry-run/background/drive/guide policy, scripted-provider rule, Guide allow-list, pointer tolerance; local decider port with the reference risk/imperative/choice wording. | internal/modes, internal/decider |
| 4. Go protocol + networking | v1 envelope/payload structs verified against schema examples, 13-byte media framing, HMAC owner proof, loopback WebSocket server, handshake, tasks, frames, command acks, confirmations. | internal/protocol, internal/server |
| 5. Rust brain sidecar | JSONL RPC for parse_line, streaming LineParser, gate rules/held keys; reuses eddy-lines and eddy-gate. | cargo test -p eddy-brain-rs; go internal/brainrpc |
| 6. MCP in Go | Nine tools on github.com/mark3labs/mcp-go/mcp and /server: observe, run_task, task_status, tasks, act, point, decide, stop, set_mode. Stdio + auth-guarded Streamable HTTP. | internal/mcp |
| 7. Wails + React UI | Home/tasks/frame; seven settings panes: General, Voice, Models, Safety, Shortcuts, Privacy, About; onboarding; hide-on-close, single-instance re-show, Quit. | npm run build, wails build, CUA-driven real window run |
| 8. One binary | Rust daemon + Rust Windows client + Python 3.13 + httpx embedded; first-run extraction; integrated Demo through Python -> Rust -> Go -> WebSocket client. | app Go tests, isolated-folder exe run |
| 9. Existing Rust client compatibility | The original Rust Windows client with --fake backends completes a demo task against the Go brain; owner proof verified. | internal/server TestRustWindowsClient... |
| 51. Vector blue cursor | The supplied blue cursor is drawn from three traced contours with gradient fills and a soft blurred shadow, through the existing tilt/swell pose. The embedded PNG sprite and its decoder are gone. | cursor art tests, preview vs reference, live screenshot |
| 50. Every draw verb | stroke, pen and marker ink (Catmull-Rom path, length pacing), step badges, note and answer cards with a markdown subset, erase by @id or rectangle, and el_* element placements now paint in the Win32 overlay. Frame mapping covers ink paths and element rects; painting shifts to window space when the virtual-screen origin is negative. | overlay draw tests, server framemap tests, live MCP screenshot crops |
| 49. SwiftUI Drop + ink renderer | Ports the macOS Flight.swift/Trail/Drop and DrawRenderer behaviour: a 28 px canopy Drop follows the pointer at rest, arcs above the screen to click/scroll/drag/inspect/point targets with trail, tilt, ripple and 6 s hold, then springs back. A move-only overlay never moves the real pointer. Ink is now antialiased vector art with round caps, upward-curving arrows, glow + dark halo, eased stroke-in, highlight fill and fading; labels are Freefall pills with the F mark; label/text/line joined the draw verbs. Display mapping still applies. | cursor/flight tests, framing+FlyTo wire test, live MCP burst frames |
| 48. Simple pointer lane | A point "click the Apply button" instruction picks the best matching accessibility element by word overlap, then runs click/double/point_at through the same gate and element ack path. No Dexter server; point_at now flies the Drop and shows its label pill. | pointerlane tests |
| 47. Visible Win32 overlay | A click-through topmost layered window originally drew basic GDI shapes. It is superseded by phase 49's per-pixel-alpha SwiftUI-style renderer; draw verbs are handled server-side instead of going to the Rust client; Guide allowed verbs reach the gate. | overlay window test, full go test |
| 46. Draw-event feedback | draw.event is validated (kind, by, IDs ≤32 matching the reference id regex); reference feedback lines are deduped, kept up to 4, and drained into next planner turn feedback. The visible overlay and the simple pointer lane are covered by phases 47-48; the external Dexter server lane remains unported. | internal/server drawnotes tests |
| 45. ONNX runtime trimmed + compressed | Removed unused sympy/mpmath and optional onnxruntime tools/transformers, numpy tests and pycache; site-packages is now a zip embedded in Go and expanded on first launch. Whisper Small still transcribes the SAPI WAV exactly. exe 225.5 MB -> 68.2 MB. | go test ./...; Wails build; fresh LocalAppData extraction smoke |
| 44. answer.insert | Normalizes a one-line answer (whitespace collapse, removes Cc/Cf characters, 2000-char cap), then types it through Act→Rust parse→gate→runParsed as a quoted type line. Invalid answers emit bad_event. | internal/server answer.insert test |
| 43. Live-start state response | live.start now answers with a compliant live.state envelope (on=false, provider echoed, explicit error) instead of a generic error event. Live itself remains unported. | internal/server TestLiveStartReportsLiveStateOff |
| 42. Serialized spoken replies | Spoken replies and the Voice tab test now share a speechMu queue, so back-to-back say events play in order instead of overlapping SAPI synthesizers. | go test -race -count=1 ./... |
| 41. Cross-language verify script | scripts/verify.ps1 runs vet, Go tests, Go race tests, strict frontend build, cgo-free Wails build and both locked Rust test suites; one end-to-end invocation passed all steps. | powershell -File scripts/verify.ps1 |
| 40. Hotkey race fix | The Go race detector found bindHotkey/bindHoldHotkey calling Keydown()/Keyup() across Unregister. Listener channels are now captured once, the listener exits (stopped channel) before Unregister, and the whole suite passes under -race. | go test -race -count=1 ./... |
| 39. Hold-to-talk language | The voice_language setting is passed to the System.Speech recognizer; a matching installed recognizer culture is selected when available, with default fallback. Microphone UID still uses the default device. | speech recognizer setup smoke test |
| 38. Element-addressed routine replay | Replays press/focus/type routine steps via press #N after matching role+label uniquely in the current non-truncated element table, through Rust parsing/gate/runParsed; waits for the next frame between live steps; any plan step/missing or ambiguous element/stale table/refusal hands off to the planner. Also fixed ax.elements truncated flag: only a real 150-element cap marks it, not offscreen filtering. | internal/server TestRoutineElementReplayRunsWithoutPlanner |
| 37. Focused AX query | ax.query is sent during inspect for clients with ax.query; the matching ax.result is captured through a pending query channel (2s timeout). Elements under the crop centre become innermost-first 'AX at inspect ... center: ...' feedback (up to 3; approximate chain). | internal/server TestInspectQueriesAXAndAddsFocusedFeedback |
| 36. Hold-to-talk | Talk hotkey now registers both press and release. Key-down starts one Windows System.Speech dictation pass (8s cap); the recognized text is submitted as a task via App.beginTalk, guarded by talkBusy. A 1s real recognizer smoke test exited cleanly. | desktop hotkey tests, System.Speech smoke |
| 35. Routine catalog and run-name handoff | routines.set (only with the routines capability) validates up to 32 named plans, step actions, labels/words and duplicate names; matching run NAME (case-insensitive, dictation period) is routed to routine replay or falls back to the planner request. | internal/server routine tests |
| 34. Changed-frame counter | Each accepted frame is compared with the previous one using the thumbnail gate; visually changed frames increment session frameChanges (first frame is not a change). moved uses fresh-capture freshness AND (counter advanced or latest thumbnail differs), covering multiple changes since the action. | internal/server TestFrameChangeCount + existing change tests |
| 33. Windows system spoken replies | OnSay → SAPI System.Speech when voice_on/system engine, text passed base64 in env (no shell quoting), voice/rate from current settings; Voice tab Play a test reply uses App.SpeakTest. OpenAI cloud voices remain unported. | speech rate test, OnSay callback test |
| 32. Task-list Activate UI | App.ActivateTask calls Server.ActivateTask → session activation, and every task row has an Activate button using the new Wails binding. | desktop frontend build, server activation test |
| 31. Planner task activate line | task activate ID marks the target active and clears its outcome, emits the update, and adds the reference `task #N activated`/`not found` feedback; it does not cancel the current run (client task.activate does). | internal/server planner task activate test |
| 30. App-state text in step_done | Element table state_text (first 40 role/name/value items) is appended to done-verification and early_done questions when the table's frame_seq covers the frame. | internal/server TestStepDoneQuestionIncludesAccessibilityState |
| 29. Accessibility element context | ax.elements tables accepted only for a bound target app; centre-on-frame filtering/cap, element lines into planner context, system_prompt elements section, and brainrpc Elements so element commands resolve. Tested press #1 dispatch. | internal/server element tests |
| 28. Client memory.set | memory.set is validated (2000-char cap), trimmed and held per session; PlanRequest.Memory carries it and the app prefers it over the local memory store when non-empty. Planner gets the fenced memory hint. | internal/server memory.set test, pybridge memory hint test |
| 27. Client task activation | task.activate stops any current plan, waits for the busy slot to clear, then startTaskWithID reuses the task's id/title/origin/notes, sets active and runs a fresh plan. Tested same ID/title and a new planner call. | internal/server activation test |
| 26. Fast-ack race fix | The pending command-result channel is registered before the Commands websocket emit. A client answering between emit and wait used to have its ack dropped and hit the 30s timeout; this removes that rare Rust-client test flake. | regression exercised by all server/client round-trip tests |
| 25. Client task finish/dismiss | task.finish stops the task if current and marks it done (outcome completed); task.dismiss marks it stopped (outcome stopped); unknown IDs report bad_event. | internal/server client task event test |
| 24. Planner task add/done | task add queues a planner-created task and emits it; task done marks any known task done with reference feedback; task activate marks a known task active, clears its outcome, emits it and feeds back the same activated/not found line (it does not cancel the current run). | internal/server task add/done test |
| 23. Tasks summary context | Non-done tasks are rendered as the reference `#id [state] title` lines (or none), sent on every PlanRequest, and included in build_context tasks_summary; done tasks disappear. | internal/server TasksSummary assertions, pybridge plan test |
| 22. Local inspect zoom | inspect X Y W H crops the current frame locally (clamp/upscale/encode), stores the zoom for the next planner turn, adds the reference image-description feedback, and never dispatches to the client. The optional focused AX feedback is phase 37. | internal/server inspect tests |
| 21. Local task/preference memory | memory.json store with ISO timestamps, preference extraction, secret/token cleaning, 12-entry and 200/1500-character caps, Settings list + Clear Memory, planner memory_hint context; Submit records when onboarded+enabled. | internal/memory tests, app memory test, pybridge memory hint test |
| 20. App-specific notes | Settings app notes now reach build_context for the bound target app or reported frontmost app when the client's app_notes capability is on; server PlanRequest carries AppName and the bridge validates the pair. | internal/server AppName test, pybridge plan test |
| 19. Notification-area tray | energye/systray runs on a dedicated OS-thread-locked goroutine, so the hidden tray window and GetMessage stay on one thread (the external-loop Windows pitfall). Icon plus Show eddy / Quit menu; optional chrome, gated off in tests. One-off real readiness check passed. | desktop tray_windows.go |
| 18. Captured-time freshness | FrameMeta.Captured stored with the frame; wait_for_change ignores frames captured before the command result's client timestamp (legacy no-timestamp fake frames still count). Tested by sending a different image with an old captured time. | internal/server TestStaleCapturedFrame |
| 17. Gemini Decisions | Gemini request blocks (text/state/image), per-question noul/choice/score criteria, option-ID repair and mapping back, blocked-input detection, status classification and usage token count; spec validation for both Gemini decision models. | internal/decider Gemini tests |
| 16. Jev and Nemotron deciders | TypeSafe System One request/answer shape, noul predicate mapping, image assets + danger-zone header, OpenRouter Decisions variant, and Nemotron text-only localhost endpoint; spec env keys/base URLs wired. | internal/decider System One tests |
| 15. Global Open/Stop hotkeys | cgo-free golang.design/x/hotkey: Open re-shows the hidden window, Stop cancels the task, chord parser covers Ctrl/Alt/Shift/Win, letters, digits, F1-F24 and common keys; invalid registrations are reported as a note. | desktop hotkey parser/start tests |
| 14. Structured provider decider | structured:<provider spec>: Go prompt/payload/code-fence handling/validation; Python chat bridge carries arbitrary messages and screenshots; step_done now passes the current frame to image-aware deciders. | internal/decider structured tests, internal/pybridge chat test |
| 13. Thumbnail change gate | 96x60 grayscale thumbnails and a 1.5 mean-difference threshold decide whether a new frame shows a screen change; identical heartbeats do not cause moved/repeat credit. | internal/server framediff tests |
| 12. Visible-change feedback | In non-dry-run acting modes, click/double/el_press or press return without a new frame produces reference feedback and refuses done; tested with no-frame acknowledgements. | internal/server verification tests |
| 11. Hosted decider and startup | OpenAI Decisions API adapter with structured-answer validation and fail-closed errors; decider setting in config/UI wired into the Go server; launch-at-login registry entry with rollback. | internal/decider hosted tests, desktop registry test |
| 10. Planner loop and MCP attach | Up to 6 turns with confirmed/feedback/notes context, say-only -> needs_input, step_done verification and early_done, repeat guard (third identical action turn blocked as stuck), max_turns; authenticated loopback control channel lets the mcp CLI drive the running Wails app. | internal/control, internal/server planner tests, app-level exe attach smoke test |

## What is wired now

- First run writes the complete config.json and opens a simple onboarding flow.
- The Demo request runs end to end through Python's original provider adapters, Rust's streaming parser/gate, Go's decider/mode/network code, WebSocket protocol and UI tasks.
- Rust client capture path is available behind the Privacy checkbox.
- MCP is available from the same exe: eddy.exe mcp (stdio) or eddy.exe mcp --http 127.0.0.1:8766 (EDDY_MCP_TOKEN must be 32+ printable ASCII). If the desktop app is running, the CLI attaches to its already-running brain via the authenticated loopback control channel (%APPDATA%\Eddy\control.json); otherwise it starts a private local brain.
- eddy.exe version/help are also handled without opening a window.
- The Go server, owner proof and protocol are compatible with the original Rust Windows client (verified with --fake).

## Not yet ported / current limits

These are honest gaps, not hidden defaults:

- The Go planner loop runs up to 6 turns, passing turn, confirmed, feedback, notes and the reference tasks_summary (#id [state] title for non-done tasks, or none) to Python. Say-only turns become needs_input. step_done verification (0.5) and early_done (0.8) use the Go decider with the frame and matching accessibility app-state text. The repeat guard warns after two identical action turns and blocks a third as stuck. A live-mode click/double/el_press or Return with no visible change feeds back and refuses a following done. Change detection uses reference 96x60 grayscale thumbnails (threshold 1.5), changed-frame counting and captured-timestamp freshness (stale captures do not count).
- Planner task bookkeeping handles task add (queued), task done and task activate. Client task.finish/task.dismiss, task.activate and memory.set are handled. App-specific notes and the local memory.json (12 tasks/preferences, cleaned, capped, Settings list + Clear Memory) reach the planner as context.
- Inspect X Y W H is local: it clamps/crops/upscales the frame and sends the zoom to the next planner turn with reference wording. For clients advertising ax.query, inspect also queries focused AX elements and adds the innermost elements under the crop centre as AX at inspect ... center: ... feedback (approximate chain; not the macOS parent chain). Accessibility tables from ax.elements are accepted only for a bound target app, filtered/capped, rendered as element lines for the planner, and passed to the Rust parser so element commands resolve. Matching tables contribute app-state text to step_done.
- Still not ported: Live mode, cloud speech-to-text, microphone selection, the external Dexter pointer server lane, self-update, and the macOS-style parent AX chain. A simple pointer lane and the visible drawing overlay are now implemented. Routine catalogs are validated; run NAME replays element-addressed press/focus/type steps against the current ax.elements table (waiting for a new frame after each live step) and hands off to the planner for plan steps, absent/ambiguous elements, stale tables or refused actions. Spoken replies use Windows SAPI (voice_on/system engine); the OpenAI cloud voice engine is not wired. Closing the window hides it to the tray; Open shortcut or tray Show brings it back. Hold-to-talk uses one Windows System.Speech dictation pass; microphone UID is not applied yet; the voice_language setting selects a matching installed recognizer culture when available (default fallback). The ONNX local speech runtime is bundled (about 180 MB), and Settings > Voice downloads model weights on demand from pinned Hugging Face revisions with SHA-256 verification into the user profile; no model weights are embedded. Whisper Small passed the WAV -> speech_transcribe bridge test. Local-model hold-to-talk still needs microphone capture wiring.
- Drive via the Rust client is refused by its headless CLI (it has no consent UI); the Go modes and safety policy support Drive, and direct Go API tests cover them.
- Background real window capture and input use the existing Rust client under Private mode; the in-process Demo frame is generated, not captured.
- Open, optional Stop and Talk shortcuts are registered globally while the app runs and re-registered on settings save. Talk is a hold hotkey with both edges. Launch at login writes/removes the per-user Windows Run entry.
- Phase 1 uses the original Rust gate/line crates only. Planning, provider streaming and context remain a Python bridge until ported to Rust.

See [PARITY.md](PARITY.md) for the architecture checklist, evidence pointers and the honest gap list.

## Tests

Run the full cross-language verification from desktop/:

    powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts\verify.ps1

It runs go vet, go test, go test -race, the frontend strict TypeScript/Vite build, the cgo-free wails build, and the locked Rust suites (eddy-brain-rs, eddy-client-core, eddy-gate, eddy-lines).

Individual commands:

- go test ./... — actual Python bridge, real Rust sidecar process, WebSocket handshake, Demo task, confirmation denial, MCP tools, DPAPI store, config creation, and the original Rust Windows client against the Go brain.
- $env:CGO_ENABLED='1'; go test -race -count=1 ./... — the whole Go suite under the race detector.
- from frontend/: npm run build — strict TypeScript + production Vite build.
- $env:CGO_ENABLED='0'; wails build -clean -nocolour — single Windows exe.
- from ../clients: cargo test -p eddy-brain-rs -p eddy-client-core --locked; cargo test -p eddy-gate -p eddy-lines --locked.

Reference parity for Rust crates reused by the sidecar is covered by clients/brain/gate/tests and clients/brain/lines/tests.

## Windows Run entry

The Settings > General "Open Eddy at login" checkbox writes or removes only
HKCU\Software\Microsoft\Windows\CurrentVersion\Run\Eddy. It is rolled back
in config.json if the registry write fails. A test uses an isolated HKCU key.
