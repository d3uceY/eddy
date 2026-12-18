# verify.ps1 - run all local checks for the Eddy Windows port.
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
function Step([string]$name, [scriptblock]$body) {
  Write-Host "== $name =="
  & $body
  if ($LASTEXITCODE -ne 0) { throw "$name failed ($LASTEXITCODE)" }
}
Push-Location $root
try {
  Step "go vet" { go vet ./... }
  Step "go tests" { go test -count=1 ./... }
  $env:CGO_ENABLED = "1"
  Step "go race tests" { go test -race -count=1 ./... }
  Push-Location frontend
  try { Step "frontend strict TypeScript + Vite" { npm run build } } finally { Pop-Location }
  $env:CGO_ENABLED = "0"
  Step "cgo-free Wails build" { wails build -clean -nocolour }
  Push-Location (Join-Path $root "../clients")
  try {
    Step "Rust brain sidecar + client core" { cargo test -p eddy-brain-rs -p eddy-client-core --locked }
    Step "Rust gate + lines parity" { cargo test -p eddy-gate -p eddy-lines --locked }
  } finally { Pop-Location }
} finally { Pop-Location }
Write-Host "All verification steps passed."