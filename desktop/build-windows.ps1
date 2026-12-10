# Windows x64 desktop preview. -Locked requires reviewed transitive lockfiles.
# -NativeSmoke builds and runs a separate simulator-only WebView2 test executable.
[CmdletBinding()]
param([switch]$Locked, [switch]$NativeSmoke)
$ErrorActionPreference = 'Stop'
function Invoke-Checked([scriptblock]$Command) {
  & $Command
  if ($LASTEXITCODE -ne 0) { throw "Build command failed: $Command" }
}
Push-Location $PSScriptRoot
$oldFlags = $env:GOFLAGS
try {
  $lockPaths = @('go.mod','go.sum','frontend/package-lock.json')
  if ($Locked) {
    foreach ($path in $lockPaths) { if (-not (Test-Path $path -PathType Leaf)) { throw "Missing reviewed lockfile: $path" } }
    $hashes = @{}; foreach ($path in $lockPaths) { $hashes[$path] = (Get-FileHash $path -Algorithm SHA256).Hash }
    $env:GOFLAGS = "$oldFlags -mod=readonly".Trim()
  }
  Push-Location frontend
  try {
    if (Test-Path package-lock.json) { Invoke-Checked { npm ci --no-audit --no-fund } }
    else { Invoke-Checked { npm install --no-audit --no-fund } }
    Invoke-Checked { npm run build }
  } finally { Pop-Location }
  if (-not $Locked) { Invoke-Checked { go mod tidy } }
  Invoke-Checked { go mod download }
  Invoke-Checked { go mod verify }
  Invoke-Checked { go install github.com/wailsapp/wails/v2/cmd/wails@v2.11.0 }
  $GoBin = (go env GOBIN).Trim()
  if (-not $GoBin) { $GoBin = Join-Path (go env GOPATH).Trim() 'bin' }
  $Wails = Join-Path $GoBin 'wails.exe'
  # Frontend is already typechecked and bundled; do not reinstall it in Wails.
  Invoke-Checked { & $Wails build -s -platform windows/amd64 }
  if ($NativeSmoke) {
    Invoke-Checked { & $Wails build -s -skipbindings -platform windows/amd64 -tags meshbridge_native_smoke -o MeshBridge-native-smoke.exe }
    $smoke = Resolve-Path 'build/bin/MeshBridge-native-smoke.exe'
    $process = Start-Process $smoke -PassThru
    try {
      if (-not $process.WaitForExit(110000)) { throw 'Native WebView smoke process timed out' }
      if ($process.ExitCode -ne 0) { throw "Native WebView smoke failed: $($process.ExitCode)" }
      Write-Host 'Native WebView2 React/Go binding and SQLite restart smoke: PASS'
    } finally {
      if (-not $process.HasExited) { $process.Kill(); $process.WaitForExit() }
      Remove-Item $smoke -ErrorAction SilentlyContinue
    }
  }
  if ($Locked) { foreach ($path in $lockPaths) { if ((Get-FileHash $path -Algorithm SHA256).Hash -ne $hashes[$path]) { throw "Locked build changed $path" } } }
} finally { $env:GOFLAGS = $oldFlags; Pop-Location }
