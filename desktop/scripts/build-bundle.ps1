# Build the single Windows Eddy executable.
#   - Rust brain sidecar: clients/brain/daemon (release)
#   - Python provider bridge: python.org embeddable 3.13.11 + httpx + local ONNX speech runtime
#   - Go + React Wails app: one file with all three embedded, CGO_ENABLED=0
param(
    [string]$HostPython = "python",
    [switch]$SkipWailsBuild
)
$ErrorActionPreference = "Stop"
$desktop = Split-Path -Parent $PSScriptRoot
$root = Resolve-Path (Join-Path $desktop "..")
$bundle = Join-Path $desktop "bundled"
$pythonDir = Join-Path $bundle "python"
$scratch = Join-Path $root ".scratch"
New-Item -ItemType Directory -Force $bundle, $scratch | Out-Null

# 1) Rust sidecar.
cargo build --release -p eddy-brain-rs --locked --manifest-path (Join-Path $root "clients\Cargo.toml")
if ($LASTEXITCODE -ne 0) { throw "cargo build failed" }
Copy-Item -Force (Join-Path $root "clients\target\release\eddy-brain-rs.exe") (Join-Path $bundle "eddy-brain-rs.exe")
cargo build --release -p eddy-windows --locked --manifest-path (Join-Path $root "clients\Cargo.toml")
if ($LASTEXITCODE -ne 0) { throw "cargo build of the Windows client failed" }
Copy-Item -Force (Join-Path $root "clients\target\release\eddy-windows.exe") (Join-Path $bundle "eddy-windows.exe")

# 2) Signed python.org embeddable runtime. The archive is hash-pinned.
$pyVersion = "3.13.11"
$zipName = "python-$pyVersion-embed-amd64.zip"
$url = "https://www.python.org/ftp/python/$pyVersion/$zipName"
$sha256 = "1EC066FB61BA5E8C73E29E048CD07C26850F74585E3A116005135B31B8004890"
$zip = Join-Path $scratch $zipName
if (-not (Test-Path $zip)) {
    Write-Host "Downloading $url"
    Invoke-WebRequest -Uri $url -OutFile $zip -UseBasicParsing -TimeoutSec 300
}
if ((Get-FileHash $zip -Algorithm SHA256).Hash -ne $sha256) { throw "Python embeddable archive hash mismatch" }
New-Item -ItemType Directory -Force $pythonDir | Out-Null
if (-not (Test-Path (Join-Path $pythonDir "python.exe"))) {
    Expand-Archive -Path $zip -DestinationPath $pythonDir -Force
}

# Embedded Python ignores environment PYTHONPATH; its ._pth is the import path.
# '.', site-packages and 'import site' make the bundled package importable.
$pth = Join-Path $pythonDir "python313._pth"
Set-Content -Path $pth -Encoding ascii -Value @("python313.zip", ".", "Lib\site-packages", "import site")

# 3) Only the provider bridge's HTTP client is needed; the Go side owns all
# networking, sessions, modes and deciders now. Install from a normal Python.
$site = Join-Path $pythonDir "Lib\site-packages"
New-Item -ItemType Directory -Force $site | Out-Null
& $HostPython -m pip install --disable-pip-version-check --no-compile --target $site "httpx==0.28.1"
if ($LASTEXITCODE -ne 0) { throw "pip install of httpx failed" }
# Local speech-to-text: pinned reference extra + CPython 3.13 Windows wheels.
& $HostPython -m pip install --disable-pip-version-check --no-compile --only-binary=:all: --platform win_amd64 --implementation cp --python-version 3.13 --abi cp313 --target $site "onnx-asr==0.13.0" "onnxruntime==1.23.2" "numpy==2.5.5"
if ($LASTEXITCODE -ne 0) { throw "pip install of the local speech runtime failed" }
# Trim modules the CPU Whisper path does not use. Verified by transcribing a SAPI WAV after removing them.
foreach ($trim in @("sympy", "mpmath", "onnxruntime\transformers", "onnxruntime\quantization", "onnxruntime\tools", "onnxruntime\datasets")) {
    $p = Join-Path $site $trim
    if (Test-Path -LiteralPath $p) { Remove-Item -LiteralPath $p -Recurse -Force }
}
Get-ChildItem -LiteralPath $site -Recurse -Directory -Filter tests -ErrorAction SilentlyContinue | Remove-Item -Recurse -Force
Get-ChildItem -LiteralPath $site -Recurse -Directory -Filter __pycache__ -ErrorAction SilentlyContinue | Remove-Item -Recurse -Force
# Compress the trimmed site-packages; Go embeds the zip and bundle.go expands
# it into the same content-addressed runtime folder on first launch.
$siteZip = Join-Path $pythonDir "Lib\site-packages.zip"
if (Test-Path -LiteralPath $siteZip) { Remove-Item -LiteralPath $siteZip -Force }
Add-Type -AssemblyName System.IO.Compression.FileSystem
[System.IO.Compression.ZipFile]::CreateFromDirectory($site, $siteZip, [System.IO.Compression.CompressionLevel]::Optimal, $false)
if (-not (Test-Path -LiteralPath $siteZip)) { throw "could not compress site-packages" }
Remove-Item -LiteralPath $site -Recurse -Force

# 4) The original Python provider adapters + the small stdin JSONL bridge.
$pkg = Join-Path $pythonDir "eddy"
if (Test-Path $pkg) { Remove-Item -Recurse -Force $pkg }
Copy-Item -Recurse -Force (Join-Path $root "src\eddy") $pkg
Get-ChildItem $pkg -Recurse -Directory -Filter "__pycache__" | Remove-Item -Recurse -Force -ErrorAction SilentlyContinue
Copy-Item -Force (Join-Path $desktop "bridge\eddy_pybridge.py") (Join-Path $pythonDir "eddy_pybridge.py")

# 5) One Wails executable: Go embeds desktop/bundled via //go:embed, and the
# first launch extracts that content-addressed runtime below LocalAppData.
if (-not $SkipWailsBuild) {
    Push-Location $desktop
    try {
        $old = $env:CGO_ENABLED
        $env:CGO_ENABLED = "0"
        wails build -clean -nocolour
        if ($LASTEXITCODE -ne 0) { throw "wails build failed" }
        $env:CGO_ENABLED = $old
    } finally { Pop-Location }
    Get-Item (Join-Path $desktop "build\bin\eddy.exe") | Select-Object FullName, Length | Format-List
}