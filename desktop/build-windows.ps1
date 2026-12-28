# Windows x64 native desktop build. -Locked requires the reviewed lockfiles and fails if any changes.
# -NativeSmoke also builds and runs a separate simulator-only WebView2 test executable.
[CmdletBinding()]
param([switch]$Locked, [switch]$NativeSmoke)
$ErrorActionPreference = 'Stop'
function Invoke-Checked([scriptblock]$Command) {
  & $Command
  if ($LASTEXITCODE -ne 0) { throw "Build command failed: $Command" }
}
# Strings that exist only in the tag-gated smoke harness (native_smoke.js / smoke_enabled.go).
$SmokeMarkers = @('meshbridge:native-smoke-result', 'native-raw-smoke', 'meshbridge-native-smoke-', 'main.verifyLiveEvidence', 'SmokeControl')
function Get-SmokeMarkers([string]$Path) {
  $text = [Text.Encoding]::ASCII.GetString([IO.File]::ReadAllBytes($Path))
  @($SmokeMarkers | Where-Object { $text.Contains($_) })
}
Push-Location $PSScriptRoot
$oldFlags = $env:GOFLAGS
try {
  # The browser host's observation bundle is a pinned build output: a locked build must regenerate it byte for byte.
  $lockPaths = @('go.mod','go.sum','frontend/package.json','frontend/package-lock.json','../internal/webapp/ui/observe.js','../internal/webapp/ui/observe.css','../internal/webapp/ui/maplibre-gl-worker.js')
  if ($Locked) {
    foreach ($path in $lockPaths) { if (-not (Test-Path $path -PathType Leaf)) { throw "Missing reviewed lockfile: $path" } }
    $hashes = @{}; foreach ($path in $lockPaths) { $hashes[$path] = (Get-FileHash $path -Algorithm SHA256).Hash }
    $env:GOFLAGS = "$oldFlags -mod=readonly".Trim()
  }
  Push-Location frontend
  try {
    if (Test-Path package-lock.json) { Invoke-Checked { npm ci --no-audit --no-fund } }
    else { Invoke-Checked { npm install --no-audit --no-fund } }
    Invoke-Checked { npm run format:check }
    Invoke-Checked { npm run build }
    Invoke-Checked { npm test }
  } finally { Pop-Location }
  if (-not $Locked) { Invoke-Checked { go mod tidy } }
  Invoke-Checked { go mod download }
  Invoke-Checked { go mod verify }
  Invoke-Checked { go vet ./... }
  Invoke-Checked { go vet -tags meshbridge_native_smoke ./... }
  Invoke-Checked { go test -count=1 ./... }
  # The CLI version is taken from go.mod so the library and CLI cannot drift apart.
  $WailsVersion = (go list -m -f '{{.Version}}' github.com/wailsapp/wails/v2)
  if ($LASTEXITCODE -ne 0 -or -not $WailsVersion) { throw 'Cannot resolve the Wails version from go.mod' }
  Invoke-Checked { go install "github.com/wailsapp/wails/v2/cmd/wails@$($WailsVersion.Trim())" }
  $GoBin = (go env GOBIN).Trim()
  if (-not $GoBin) { $GoBin = Join-Path (go env GOPATH).Trim() 'bin' }
  $Wails = Join-Path $GoBin 'wails.exe'
  # Frontend is already typechecked and bundled; do not reinstall it in Wails.
  Invoke-Checked { & $Wails build -s -platform windows/amd64 }
  $production = Resolve-Path 'build/bin/MeshBridge-desktop.exe'
  $found = Get-SmokeMarkers $production
  if ($found.Count) { throw "Production executable contains smoke harness strings: $($found -join ', ')" }
  Write-Host "Production executable smoke-string check: PASS (none of $($SmokeMarkers.Count) markers present)"
  if ($NativeSmoke) {
    Invoke-Checked { & $Wails build -s -skipbindings -platform windows/amd64 -tags meshbridge_native_smoke -o MeshBridge-native-smoke.exe }
    $smoke = Resolve-Path 'build/bin/MeshBridge-native-smoke.exe'
    $out = [IO.Path]::GetTempFileName(); $err = [IO.Path]::GetTempFileName()
    try {
      # Positive control: the marker search must detect the harness when it is present.
      $found = Get-SmokeMarkers $smoke
      if ($found.Count -ne $SmokeMarkers.Count) { throw "Smoke executable is missing harness markers; the production check is not meaningful" }
      # License-clean PMTiles package (BSD-3 fixture, see its PROVENANCE) for the real map import.
      $env:MESHBRIDGE_SMOKE_PMTILES = (Resolve-Path '../internal/maps/testdata/test_fixture_1.pmtiles').Path
      $process = Start-Process $smoke -PassThru -RedirectStandardOutput $out -RedirectStandardError $err
      $null = $process.Handle # keep the handle open so ExitCode is available after exit
      $exited = $process.WaitForExit(600000)
      Get-Content $out, $err | Write-Host
      if ($env:GITHUB_ACTIONS -and -not ($exited -and $process.ExitCode -eq 0)) {
        # Annotations are public; the log needs a login. The smoke only knows simulated radios.
        Get-Content $err | Where-Object { $_ -match '^(Exception 0x|panic:|fatal error:)|WebView smoke' } | Select-Object -First 5 |
          ForEach-Object { Write-Host "::error::$($_.Substring(0, [Math]::Min(1500, $_.Length)))" }
      }
      if (-not $exited) { throw 'Native WebView smoke process timed out' }
      $process.WaitForExit()
      if ($null -eq $process.ExitCode -or $process.ExitCode -ne 0) { throw "Native WebView smoke failed: exit code '$($process.ExitCode)'" }
      Write-Host 'Native WebView2 React/Go binding, native dialog path and SQLite restart smoke: PASS'
    } finally {
      if ($process -and -not $process.HasExited) { $process.Kill(); $process.WaitForExit() }
      Remove-Item $smoke, $out, $err -ErrorAction SilentlyContinue
    }
  }
  if ($Locked) { foreach ($path in $lockPaths) { if ((Get-FileHash $path -Algorithm SHA256).Hash -ne $hashes[$path]) { throw "Locked build changed $path" } } }
} finally { $env:GOFLAGS = $oldFlags; Pop-Location }
