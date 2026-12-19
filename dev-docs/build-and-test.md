# Build and test

## Go and Wails

Run Go checks from `desktop/`:

```powershell
cd desktop
go vet ./...
go test ./... -count=1
go test -race ./internal/overlay ./internal/server -count=1
$env:CGO_ENABLED = '0'
wails build -clean -nocolour
```

`desktop\scripts\verify.ps1` runs the full local sequence: vet, Go tests, race tests, the strict frontend build, a clean cgo-free Wails build, and the locked Rust test suites. The Rust workspace is in `clients/`; keep its tests locked. If the frontend type checks fail, run `npm run build` from `desktop/frontend/` directly to see the error in full.

The app writes its executable to `desktop\build\bin\eddy.exe`. On Windows a running `eddy.exe` can lock that path. Stop the app before a clean build, or rename the old file before rebuilding without `-clean`.

## Embedded runtimes

If a Rust binary under `desktop/bundled/` changes, rebuild the bundle with `desktop/scripts/build-bundle.ps1 -HostPython <python-with-pip>`. A Go-only Wails build does not refresh the embedded Rust executables. The bundle's contents and extraction path are described in [Runtime architecture](architecture.md#one-executable-several-processes).

The Rust tests can be run directly from `clients/`:

```powershell
cd clients
cargo test -p eddy-brain-rs -p eddy-client-core --locked
cargo test -p eddy-gate -p eddy-lines --locked
```

## Running the app

After a build, start `desktop\build\bin\eddy.exe` with no arguments for the Wails app. The app is single-instance; the second launch focuses the existing window. Use `eddy.exe mcp` for the stdio MCP bridge instead.

Settings and runtime data are described in [Data and settings](data-and-settings.md). Live overlay checks need a real screen frame and some delay for the 450 ms stroke-in and the Drop flight, so still screenshots show the final state while a short frame burst shows the motion.
