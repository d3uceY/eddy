# Eddy Windows port — parity evidence

This file records what is done and how to verify it. The detailed chronological log is in README.md.

## Required architecture — complete

| Pillar | Evidence |
|---|---|
| Native Windows Wails v2 GUI + React/TypeScript | `desktop/frontend` strict build; `wails build -clean -nocolour` with `CGO_ENABLED=0`; real window smoke tests (title Eddy, Responding) |
| Go control plane: WebSocket v1, modes, deciders, sessions, tasks, MCP | `desktop/internal/{protocol,server,modes,decider,mcp,control}` all pass `go test` and `go test -race` |
| Rust brain sidecar | `eddy-brain-rs` JSONL RPC + reused `eddy-lines`/`eddy-gate` crates; Rust brain/client/gate/lines suites pass with `--locked` |
| One distributable executable | `desktop/build/bin/eddy.exe` embeds Rust brain, Rust Windows client, CPython 3.13 + original eddy package + httpx + Python bridge; `bundle.go` extracts to `%LOCALAPPDATA%\Eddy\runtime\<digest>` |
| Phase-by-phase tests | README phase log (phases 1–44) and `scripts/verify.ps1` (vet, Go, race, frontend, Wails, Rust) |

## Implemented parity highlights

- All reference decider families: local, OpenAI Decisions (`openai:gpt-6-luna`), structured provider, TypeSafe Jev (direct and OpenRouter), Nemotron System One, Gemini Decisions.
- Planner loop: up to 6 turns, confirmed/feedback/notes/app notes/memory/tasks summary; say-only → needs_input; step_done and early_done; repeat guard; no-visible-change refusal; changed-frame counter; captured-timestamp freshness; task add/done/activate; inspect zoom; accessibility element lines and app-state text; element-addressed routine replay with planner handoff.
- Protocol: owner HMAC, sessions, tasks, commands/acks, confirmations, media, memories, routines, ax.elements/ax.query, answer.insert, task.activate/finish/dismiss; compliant live.state off response.
- UI/config: all settings panes, onboarding, API keys via DPAPI, memory list/clear, app notes, task Activate button, tray icon Show/Quit, global Open/Stop/Talk hotkeys, launch at login (HKCU Run entry), SAPI spoken replies, System.Speech hold-to-talk with voice_language selection.
- Reliability: command result channels registered before websocket emit; hotkey listener stops before unregister; full Go race detector clean.

## Known gaps (not claimed as complete parity)

- Live mode is not implemented; `live.start` returns `live.state on:false` with an explicit error.
- Local ONNX speech runtime is bundled (onnx-asr 0.13.0, onnxruntime 1.23.2, numpy 2.5.5) after trimming optional sympy/mpmath and packaging site-packages as a compressed zip expanded on first launch: exe 68.2 MB. draw.event now validates and feeds reference drawing feedback lines into the next planner turn (rendering/overlay itself is still absent). Settings > Voice shows per-model downloaded status and a Download action via `speech_status`/`speech_install` using original local_speech.install (pinned Hugging Face revision, SHA-256). Model weights are never embedded; the dev Whisper Small model was downloaded to scratch and transcribed a Windows-SAPI WAV exactly: "Open the calendar and find my dentist appointment." Hold-to-talk still uses Windows System.Speech until microphone capture wiring is finished.
- Cloud speech-to-text is not wired.
- `microphone_uid` selection is not applied (System.Speech uses the default audio device).
- The macOS-style parent accessibility chain is not reproduced; inspect returns innermost matching elements underneath the crop centre (up to 3).
- OpenAI cloud voice engine and self-update remain future work. The visible Win32 overlay (circle, arrow, highlight, box, ellipse, clear, point_at marker) and a simple accessibility-table pointer lane for point "..." are implemented; the external Dexter pointer server is not ported.

## Repeatable verification

From `desktop/`:

```powershell
powershell.exe -NoProfile -ExecutionPolicy Bypass -File scripts\verify.ps1
```

Latest run: all steps passed (go vet, go test, go test -race, npm run build, cgo-free wails build, cargo tests for brain sidecar/client core/gate/lines).