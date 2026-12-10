# Launches the production desktop executable against an isolated temporary APPDATA,
# waits for its window and databases, closes it through the window (WM_CLOSE) and
# requires a clean exit 0. Repeats against the same databases to prove stable reopen.
[CmdletBinding()]
param([string]$Exe, [int]$Cycles = 3, [switch]$KeepData)
$ErrorActionPreference = 'Stop'
if (-not $Exe) { $Exe = Join-Path $PSScriptRoot 'build/bin/MeshBridge-desktop.exe' }
$exe = (Resolve-Path $Exe).Path
$oldAppData = $env:APPDATA
$data = Join-Path ([IO.Path]::GetTempPath()) ('meshbridge-desktop-restart-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Force $data | Out-Null
$env:APPDATA = $data
try {
  Write-Host "Executable SHA256: $((Get-FileHash $exe -Algorithm SHA256).Hash)"
  for ($cycle = 1; $cycle -le $Cycles; $cycle++) {
    $p = Start-Process $exe -PassThru
    $null = $p.Handle # keep the handle open so ExitCode is available after exit
    try {
      $deadline = (Get-Date).AddSeconds(45)
      $db = Join-Path $data 'MeshBridge\profiles.json.sqlite3'
      do {
        Start-Sleep -Milliseconds 250
        $p.Refresh()
        if ($p.HasExited) { throw "Cycle ${cycle}: desktop exited during startup with $($p.ExitCode)" }
      } while ((($p.MainWindowTitle -notlike 'MeshBridge*') -or -not (Test-Path $db)) -and (Get-Date) -lt $deadline)
      if ($p.MainWindowTitle -notlike 'MeshBridge*') { throw "Cycle ${cycle}: desktop window not found" }
      if (-not (Test-Path $db)) { throw "Cycle ${cycle}: profile database was not opened" }
      # Let the React UI finish its first poll cycle through the real binding.
      Start-Sleep -Seconds 3
      $p.Refresh()
      if ($p.HasExited) { throw "Cycle ${cycle}: desktop exited after startup with $($p.ExitCode)" }
      Write-Host "Cycle ${cycle}: window '$($p.MainWindowTitle)' visible; closing via CloseMainWindow"
      if (-not $p.CloseMainWindow()) { throw "Cycle ${cycle}: could not close desktop window" }
      if (-not $p.WaitForExit(20000)) { throw "Cycle ${cycle}: desktop shutdown timed out" }
      $p.WaitForExit()
      if ($null -eq $p.ExitCode -or $p.ExitCode -ne 0) { throw "Cycle ${cycle}: desktop exit code '$($p.ExitCode)'" }
      Write-Host "Cycle ${cycle}: clean exit 0"
    } finally {
      if (-not $p.HasExited) { $p.Kill(); $p.WaitForExit() }
    }
  }
  Write-Host 'Files in isolated APPDATA\MeshBridge after final exit:'
  Get-ChildItem (Join-Path $data 'MeshBridge') | ForEach-Object { Write-Host "  $($_.Name) ($($_.Length) bytes)" }
  Write-Host "Production launch/close/reopen ($Cycles cycles, same databases): PASS"
} finally {
  $env:APPDATA = $oldAppData
  if (-not $KeepData) { Remove-Item -Recurse -Force $data -ErrorAction SilentlyContinue }
}
