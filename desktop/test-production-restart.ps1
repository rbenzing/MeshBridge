# Launches the production desktop executable against an isolated temporary APPDATA, waits for its window and
# databases, closes it through the window (WM_CLOSE) and requires exit code 0. Repeats against the same
# databases to prove a stable reopen. A failed database open is not silent: the desktop shows a
# "MeshBridge could not start" error dialog and exits 1, so exit code 0 proves the databases reopened.
# A final negative check makes the database path unopenable and requires exactly that failure.
[CmdletBinding()]
param([string]$Exe, [int]$Cycles = 3, [switch]$KeepData)
$ErrorActionPreference = 'Stop'
if (-not $Exe) { $Exe = Join-Path $PSScriptRoot 'build/bin/MeshBridge-desktop.exe' }
$exe = (Resolve-Path $Exe).Path
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
Add-Type -Namespace MeshBridgeRestart -Name User32 -MemberDefinition '[DllImport("user32.dll")] public static extern bool PostMessage(IntPtr hWnd, uint msg, IntPtr wParam, IntPtr lParam);'
$AE = [System.Windows.Automation.AutomationElement]
$failedTitle = 'MeshBridge could not start'

# Returns the startup-failure dialog of a process, if shown (UIA lists owned dialogs under their owner).
function Get-FailureDialog([int]$procId) {
  $c = New-Object System.Windows.Automation.AndCondition((New-Object System.Windows.Automation.PropertyCondition($AE::ProcessIdProperty, $procId)), (New-Object System.Windows.Automation.PropertyCondition($AE::ClassNameProperty, '#32770')))
  $tops = @($AE::RootElement.FindAll([System.Windows.Automation.TreeScope]::Children, (New-Object System.Windows.Automation.PropertyCondition($AE::ProcessIdProperty, $procId))))
  foreach ($w in @($AE::RootElement.FindAll([System.Windows.Automation.TreeScope]::Children, $c)) + @($tops | ForEach-Object { $_.FindAll([System.Windows.Automation.TreeScope]::Children, $c) })) {
    if ($w -and $w.Current.Name -eq $failedTitle) { return $w }
  }
}
function Use-AppData([string]$path) { New-Item -ItemType Directory -Force $path | Out-Null; $env:APPDATA = $path }

$oldAppData = $env:APPDATA
$root = Join-Path ([IO.Path]::GetTempPath()) ('meshbridge-desktop-restart-' + [guid]::NewGuid().ToString('N'))
$data = Join-Path $root 'appdata'; $broken = Join-Path $root 'broken-appdata'
try {
  Use-AppData $data
  Write-Host "Executable SHA256: $((Get-FileHash $exe -Algorithm SHA256).Hash)"
  $db = Join-Path $data 'MeshBridge\profiles.json.sqlite3'
  for ($cycle = 1; $cycle -le $Cycles; $cycle++) {
    $launched = Get-Date
    $p = Start-Process $exe -PassThru
    $null = $p.Handle # keep the handle open so ExitCode is available after exit
    try {
      $deadline = (Get-Date).AddSeconds(45)
      do {
        Start-Sleep -Milliseconds 250
        $p.Refresh()
        if ($p.HasExited) { throw "Cycle ${cycle}: desktop exited during startup with $($p.ExitCode)" }
        if (Get-FailureDialog $p.Id) { throw "Cycle ${cycle}: desktop reported '$failedTitle' (databases did not open)" }
      } while ((($p.MainWindowTitle -notlike 'MeshBridge*') -or -not (Test-Path $db)) -and (Get-Date) -lt $deadline)
      if ($p.MainWindowTitle -notlike 'MeshBridge*') {
        $windows = Get-Process -Id $p.Id -ErrorAction SilentlyContinue | ForEach-Object { "handle=$($_.MainWindowHandle) title='$($_.MainWindowTitle)' responding=$($_.Responding) threads=$($_.Threads.Count)" }
        throw "Cycle ${cycle}: desktop window not found within 45 s ($windows; database opened: $(Test-Path $db))"
      }
      # Let the React UI finish its first poll cycle through the real binding.
      Start-Sleep -Seconds 3
      $p.Refresh()
      if ($p.HasExited) { throw "Cycle ${cycle}: desktop exited after startup with $($p.ExitCode)" }
      if (Get-FailureDialog $p.Id) { throw "Cycle ${cycle}: desktop reported '$failedTitle' (databases did not open)" }
      $ready = [int]((Get-Date) - $launched).TotalMilliseconds
      Write-Host "Cycle ${cycle}: window '$($p.MainWindowTitle)' ready after $ready ms, no startup failure; closing via CloseMainWindow"
      if (-not $p.CloseMainWindow()) { throw "Cycle ${cycle}: could not close desktop window" }
      $closing = Get-Date
      if (-not $p.WaitForExit(20000)) { throw "Cycle ${cycle}: desktop shutdown timed out" }
      $p.WaitForExit()
      if ($null -eq $p.ExitCode -or $p.ExitCode -ne 0) { throw "Cycle ${cycle}: desktop exit code '$($p.ExitCode)' (non-zero means startup or shutdown failed)" }
      Write-Host "Cycle ${cycle}: exit 0 (databases opened and closed cleanly) after $([int]((Get-Date) - $closing).TotalMilliseconds) ms"
    } finally {
      if (-not $p.HasExited) { $p.Kill(); $p.WaitForExit() }
    }
  }
  Write-Host 'Files in isolated APPDATA\MeshBridge after final exit:'
  Get-ChildItem (Join-Path $data 'MeshBridge') | ForEach-Object { Write-Host "  $($_.Name) ($($_.Length) bytes)" }

  # Negative control: an unopenable profile database must fail loudly with exit 1, never a silent window.
  Use-AppData $broken
  New-Item -ItemType Directory -Force (Join-Path $broken 'MeshBridge\profiles.json.sqlite3') | Out-Null
  $p = Start-Process $exe -PassThru
  $null = $p.Handle
  try {
    $dialog = $null; $deadline = (Get-Date).AddSeconds(45)
    while (-not $dialog -and -not $p.HasExited -and (Get-Date) -lt $deadline) { Start-Sleep -Milliseconds 250; $dialog = Get-FailureDialog $p.Id }
    if (-not $dialog) { throw "Negative control: no '$failedTitle' dialog for an unopenable database" }
    Write-Host "Negative control: '$failedTitle' dialog shown for an unopenable database; dismissing it"
    $null = [MeshBridgeRestart.User32]::PostMessage([IntPtr]$dialog.Current.NativeWindowHandle, 0x0010, [IntPtr]::Zero, [IntPtr]::Zero) # WM_CLOSE
    if (-not $p.WaitForExit(20000)) { throw 'Negative control: desktop did not exit after the startup failure' }
    $p.WaitForExit()
    if ($p.ExitCode -ne 1) { throw "Negative control: expected exit code 1, got '$($p.ExitCode)'" }
    Write-Host 'Negative control: exit code 1 after startup failure'
  } finally {
    if (-not $p.HasExited) { $p.Kill(); $p.WaitForExit() }
  }
  Write-Host "Production launch/close/reopen ($Cycles cycles, same databases) and startup-failure negative control: PASS"
} finally {
  $env:APPDATA = $oldAppData
  if (-not $KeepData) { Remove-Item -Recurse -Force $root -ErrorAction SilentlyContinue }
}
