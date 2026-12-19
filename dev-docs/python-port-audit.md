# Python to Go port audit

The Windows brain is Go. Python is still launched from `desktop/bridge/eddy_pybridge.py` for exactly six operations: `ping`, `plan`, `chat`, `speech_status`, `speech_install` and `speech_transcribe`. Everything else that used to be a Python module has a Go (or Rust) owner already. This page records what is left in Python and which parts are worth moving with only the standard library.

## What the Go brain owns today

| Python area | Go / Rust owner |
|---|---|
| `commands.py` line parser | Rust `eddy-lines`, called through `internal/brainrpc` |
| `draw.py` draw parsing and geometry | Rust `eddy-lines` draw parser, Go `internal/overlay` |
| `elements.py` element table | `internal/server/elements.go` |
| `tasks/routines.py` routines | `internal/server/routines.go` |
| `decide/` deciders | `internal/decider` |
| `safety/` gate rules | Rust `eddy-gate` plus `internal/modes` |
| `memory.py`, `app_notes.py` | `internal/memory`, app-notes code in `internal/server` |
| `server/` session, modes, protocol | `internal/server`, `internal/protocol`, `internal/modes` |
| `mcp/` tools | `internal/mcp`, `internal/control` |
| `act/windows.py` input | Rust Windows client (`clients/windows`) |
| `capture/` | Rust Windows client |
| `config.py` settings | `internal/settings` |

## What still runs in Python

Only three things are actually reachable from Go through the bridge.

1. **`brain/prompt.py`** — **migrated and removed**: `desktop/internal/plannerprompt` owns `SystemPrompt` and `BuildContext`; `pybridge.Plan` sends the ready messages and the bridge no longer builds a prompt. Compared byte-for-byte against Python golden outputs.
2. **`providers/`** — one adapter per hosted planner dialect (OpenAI/Codex, Gemini, ChatGPT plans, base and shared HTTP helpers). They use `httpx` in Python; Go's `net/http` and `encoding/json` replace that with no new dependency. This is the largest remaining chunk and is what the `plan` and `chat` bridge ops exist for.
3. **`audio/` speech model helpers** — `speech_status`, `speech_install`, `speech_transcribe`. Explicitly out of scope (voice model code).

## Candidates, ranked

| Candidate | Stdlib fit | Notes |
|---|---|---|
| `brain/prompt.py` | high | `strings.Builder`, `fmt`, `unicode/utf8`; golden-string tests from the Python tests. |
| `providers/*` | high | `net/http`, `context`, `encoding/json`; its retry/redirect/stream handling is the work. |
| `live/*` | medium | Needs live mode first (`live/agent.py`, `live/resolve.py`, and a websocket client). `gorilla/websocket` is already a Go dependency. |
| `point/dexter.py` | medium | URL validation and probe are small and stdlib. The frame loop is a websocket client; `gorilla/websocket` is already present. |
| `redact.py` / `accounts.py` / `catalog.py` | high | Small pure helpers; port only if a Go caller needs them. |
| `update.py` | — | Self-update is out of scope for now. |
| `audio/` | — | Voice model code; keep in Python. |

## Status

The prompt builder (`brain/prompt.py`) is ported to `desktop/internal/plannerprompt`, checked byte-for-byte against Python golden outputs. `eddy_pybridge.py` still serves the six ops; its `plan` op now takes the Go-built messages only.

After the 2026-12-19 audit cleanup the bundled Python `eddy` tree holds only the bridge's import closure: 35 of the former 107 `.py` files. Providers, audio, config, redact, commands, draw, keys, tlds and safety/egress are kept. The dead Python prompt fallback and the other ~72 modules are gone.

## Standard-library notes

- Reuse `net/http` with `context` for provider calls; do not add an HTTP client dependency.
- The bridge's JSON-line protocol is `encoding/json` work if it ever moves.
- The tests to mirror are `tests/test_prompt.py`, `tests/test_providers.py`, `tests/test_live*.py` and `tests/test_dexter*.py` in `reference/eddy/tests`.
