# Data and settings

The app keeps user data under `%APPDATA%\Eddy` and extracted runtimes under `%LOCALAPPDATA%\Eddy`. The settings store, secret store, and memory store each own one file.

## Files

| What | Where |
|---|---|
| Settings | `%APPDATA%\Eddy\config\config.json` |
| API keys | `%APPDATA%\Eddy\secrets.json`, encrypted with Windows DPAPI |
| Memory | `%APPDATA%\Eddy\memory.json` |
| Control endpoint | `%APPDATA%\Eddy\control.json` |
| Extracted runtimes | `%LOCALAPPDATA%\Eddy\runtime\<bundle-hash>\bundled\` |
| Built app | `desktop\build\bin\eddy.exe` |

`EDDY_CONFIG_PATH` can point the settings file elsewhere. `EDDY_SECRETS_PATH` and `EDDY_MEMORY_PATH` override the other two stores; tests use them to keep state out of the real profile.

Settings writes are atomic. API keys never go into the settings JSON. The runtime folder is content-addressed by the bundle digest, so an old extraction does not hide a changed embedded binary.

## When settings take effect

`App.SaveSettings` saves the settings. If a backend-relevant field changed, it stops the server and child processes and runs `startBackendLocked` again. That brings up the new provider, decider, capture mode, mode, drive consent, or client choice. Hotkeys have a separate check; changing a shortcut reloads only the hotkey listeners. See [Runtime architecture](architecture.md#startup-and-the-backend-lifecycle).

The control endpoint is rewritten when the server restarts. Its port and token change with each run, so an MCP client should read the file again after an app restart.

## Related code

- `desktop/internal/settings/` owns the settings model and atomic file writes.
- `desktop/internal/secrets/` owns the DPAPI-backed secret store.
- `desktop/internal/memory/` owns memory entries and the context text they provide to a planner turn.
- `desktop/bundle.go` owns the embedded bundle hash and extraction path.
