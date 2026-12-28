# Drives the PRODUCTION desktop executable through Windows UI Automation to exercise the real
# Win32 file dialogs (save, open) end to end. Uses an isolated temporary APPDATA and
# only the built-in simulator. Requires an interactive desktop session (not a service/headless runner).
[CmdletBinding()]
param([string]$Exe)
$ErrorActionPreference = 'Stop'
if (-not $Exe) { $Exe = Join-Path $PSScriptRoot 'build/bin/MeshBridge-desktop.exe' }
Add-Type -AssemblyName UIAutomationClient, UIAutomationTypes
$AE = [System.Windows.Automation.AutomationElement]
$CT = [System.Windows.Automation.ControlType]
$Scope = [System.Windows.Automation.TreeScope]
# Win32 dialog controls do not expose UIA patterns reliably through the managed client, so they are
# driven with standard window messages on their native handles (WM_SETTEXT, BM_CLICK).
Add-Type -Namespace MeshBridgeTest -Name User32 -MemberDefinition @'
[DllImport("user32.dll", CharSet = CharSet.Unicode)] public static extern IntPtr SendMessage(IntPtr hWnd, uint msg, IntPtr wParam, string lParam);
[DllImport("user32.dll")] public static extern bool PostMessage(IntPtr hWnd, uint msg, IntPtr wParam, IntPtr lParam);
[DllImport("user32.dll")] public static extern bool SetForegroundWindow(IntPtr hWnd);
'@

function New-Condition($property, $value) { New-Object System.Windows.Automation.PropertyCondition($property, $value) }
function Wait-For([string]$what, [scriptblock]$probe, [int]$seconds = 20) {
  $deadline = (Get-Date).AddSeconds($seconds)
  do {
    try { $v = & $probe; if ($v) { return $v } } catch { }
    Start-Sleep -Milliseconds 200
  } while ((Get-Date) -lt $deadline)
  throw "Timed out waiting for $what"
}
function Find-Named($parent, [string]$name, $type) {
  $c = New-Object System.Windows.Automation.AndCondition((New-Condition $AE::NameProperty $name), (New-Condition $AE::ControlTypeProperty $type))
  $parent.FindFirst($Scope::Descendants, $c)
}
function Find-Text($parent, [string]$prefix) {
  $all = $parent.FindAll($Scope::Descendants, (New-Condition $AE::ControlTypeProperty $CT::Text))
  foreach ($e in $all) { if ($e.Current.Name -like "$prefix*") { return $e } }
}
function Invoke-Button($parent, [string]$name) {
  $b = Wait-For "enabled button '$name'" { $x = Find-Named $parent $name $CT::Button; if ($x -and $x.Current.IsEnabled) { $x } }
  $b.GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke()
}
# Selects a tab of a page. WebView2 offers tabs the selection pattern only, and clicks the tab for it.
function Select-Tab($parent, [string]$name) {
  $t = Wait-For "tab '$name'" { Find-Named $parent $name $CT::TabItem }
  $t.GetCurrentPattern([System.Windows.Automation.SelectionItemPattern]::Pattern).Select()
}
# Native dialogs are #32770 windows of the desktop process. UI Automation lists an owned dialog
# under its owner window, so search the desktop's children and the main window's children.
function Get-Dialogs([int]$procId) {
  $c = New-Object System.Windows.Automation.AndCondition((New-Condition $AE::ProcessIdProperty $procId), (New-Condition $AE::ClassNameProperty '#32770'))
  @($AE::RootElement.FindAll($Scope::Children, $c)) + @($script:window.FindAll($Scope::Children, $c))
}
# Invokes a web button and waits until the probe finds its result. If the button is still enabled after 3 s
# without a result, Chromium dropped the UIA Invoke (seen while its accessibility tree initializes) and it is
# invoked again, at most three times in all. A click that reached the app is never repeated: the button is then
# busy, which ignores clicks, or gone.
function Invoke-Until($parent, [string]$label, [string]$failure, [scriptblock]$probe) {
  Invoke-Button $parent $label
  $invokes = 1; $last = Get-Date; $deadline = (Get-Date).AddSeconds(45)
  do {
    $found = & $probe
    if ($found) { return $found }
    $b = Find-Named $parent $label $CT::Button
    if ($b -and $b.Current.IsEnabled -and ((Get-Date) - $last).TotalSeconds -gt 3 -and $invokes -lt 3) {
      Write-Host "Invoke of '$label' was not processed; invoking again"
      $b.GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke(); $invokes++; $last = Get-Date
    }
    Start-Sleep -Milliseconds 200
  } while ((Get-Date) -lt $deadline)
  throw $failure
}
# The first shell dialog of a session can take several seconds.
function Open-Dialog($parent, $button, [string]$title) {
  Invoke-Until $parent $button "Native dialog '$title' did not open" {
    foreach ($w in Get-Dialogs $p.Id) { if ($w.Current.Name -eq $title) { return $w } }
  }
}
function Wait-Dialog([int]$procId, [string]$title) {
  Wait-For "native dialog '$title'" { foreach ($w in Get-Dialogs $procId) { if ($w.Current.Name -eq $title) { return $w } } }
}
# Win32 dialog controls are matched by AutomationId + window class (their reported ControlType varies).
function Find-Win32($parent, [string]$automationId, [string]$class) {
  $parent.FindFirst($Scope::Descendants, (New-Object System.Windows.Automation.AndCondition((New-Condition $AE::AutomationIdProperty $automationId), (New-Condition $AE::ClassNameProperty $class))))
}
function Press-DialogButton($dialog, [string]$automationId) {
  $b = Find-Win32 $dialog $automationId 'Button'
  if (-not $b) { throw "Dialog button $automationId not found" }
  $null = [MeshBridgeTest.User32]::PostMessage([IntPtr]$b.Current.NativeWindowHandle, 0x00F5, [IntPtr]::Zero, [IntPtr]::Zero) # BM_CLICK
}
function Complete-FileDialog($dialog, [string]$path) {
  # File name edit: 1001 in the save dialog, 1148 (inside the name combo box) in the open dialog; 1 is Save/Open.
  $edit = Wait-For 'file name field' { $x = Find-Win32 $dialog '1001' 'Edit'; if (-not $x) { $x = Find-Win32 $dialog '1148' 'Edit' }; $x }
  $null = [MeshBridgeTest.User32]::SendMessage([IntPtr]$edit.Current.NativeWindowHandle, 0x000C, [IntPtr]::Zero, $path) # WM_SETTEXT
  Press-DialogButton $dialog '1'
}
$exe = (Resolve-Path $Exe).Path
$work = Join-Path ([IO.Path]::GetTempPath()) ('meshbridge-native-dialogs-' + [guid]::NewGuid().ToString('N'))
$appData = Join-Path $work 'appdata'; $files = Join-Path $work 'files'
New-Item -ItemType Directory -Force $appData, $files | Out-Null
$oldAppData = $env:APPDATA; $env:APPDATA = $appData
$p = $null
try {
  $p = Start-Process $exe -PassThru
  $null = $p.Handle
  $window = Wait-For 'main window' {
    $c = New-Object System.Windows.Automation.AndCondition((New-Condition $AE::ProcessIdProperty $p.Id), (New-Condition $AE::ControlTypeProperty $CT::Window))
    $AE::RootElement.FindFirst($Scope::Children, $c)
  } 45
  Write-Host "Window: $($window.Current.Name)"
  # Labels end in an ellipsis; this script stays ASCII for Windows PowerShell 5.1.
  $more = [string][char]0x2026
  $exportLog = "Export log$more"; $openBackup = "Choose backup file$more"

  # The first start offers the guided setup; its simulator needs no radio.
  $null = Invoke-Until $window 'Try the simulator' 'The simulator did not connect' { Find-Text $window 'Your radio is connected' }
  Invoke-Button $window 'Diagnostics'
  Select-Tab $window 'Console'

  # 1. Real save dialog writes a new file.
  $first = Join-Path $files 'console-export.txt'
  Complete-FileDialog (Open-Dialog $window $exportLog 'Export MeshBridge data') $first
  $null = Wait-For 'export success status' { Find-Text $window 'The console log was exported.' }
  if (-not (Test-Path $first -PathType Leaf)) { throw 'Save dialog export did not create the file' }
  $hash = (Get-FileHash $first).Hash
  Write-Host 'PASS save dialog: new file written'

  # 2. Choosing an existing file is refused even after the OS overwrite prompt is accepted.
  Complete-FileDialog (Open-Dialog $window $exportLog 'Export MeshBridge data') $first
  # The shell's "already exists, replace?" prompt is owned by the save dialog.
  $confirm = Wait-For 'overwrite prompt' {
    $c = New-Object System.Windows.Automation.AndCondition((New-Condition $AE::ProcessIdProperty $p.Id), (New-Condition $AE::ClassNameProperty '#32770'))
    foreach ($w in $script:window.FindAll($Scope::Descendants, $c)) { if ($w.Current.Name -like 'Confirm Save As*') { return $w } }
  }
  # Task dialog (DirectUI buttons): TDM_CLICK_BUTTON(IDYES).
  $null = [MeshBridgeTest.User32]::PostMessage([IntPtr]$confirm.Current.NativeWindowHandle, 0x0466, [IntPtr]6, [IntPtr]::Zero)
  $null = Wait-For 'overwrite refusal' { Find-Text $window 'choose a new export file' }
  if ((Get-FileHash $first).Hash -ne $hash) { throw 'Existing export file was modified' }
  Write-Host 'PASS save dialog: existing file refused and unchanged'

  # 3. Cancelling the save dialog writes nothing.
  Press-DialogButton (Open-Dialog $window $exportLog 'Export MeshBridge data') '2'
  $null = Wait-For 'cancel status' { Find-Text $window 'Nothing was exported.' }
  if ((Get-ChildItem $files).Count -ne 1) { throw 'Cancelled export created a file' }
  Write-Host 'PASS save dialog: cancel writes nothing'

  # 4. Real open dialog reads a backup file; malformed files are rejected in Go.
  Invoke-Button $window 'Maintenance'
  $good = Join-Path $files 'backup-good.json'; '{"bundle":"uia-native-dialog-test"}' | Set-Content -Encoding ascii -NoNewline $good
  $bad = Join-Path $files 'backup-bad.json'; '{"bundle":"x","extra":1}' | Set-Content -Encoding ascii -NoNewline $bad
  Complete-FileDialog (Open-Dialog $window $openBackup 'Open encrypted MeshBridge settings backup') $good
  $null = Wait-For 'backup loaded' { Find-Text $window 'Backup file chosen.' }
  Write-Host 'PASS open dialog: backup bundle loaded'
  Complete-FileDialog (Open-Dialog $window $openBackup 'Open encrypted MeshBridge settings backup') $bad
  $null = Wait-For 'invalid backup error' { Find-Text $window 'This file is not a MeshBridge settings backup.' }
  Write-Host 'PASS open dialog: malformed backup rejected'

  if (-not $p.CloseMainWindow()) { throw 'Could not close desktop window' }
  if (-not $p.WaitForExit(20000)) { throw 'Desktop shutdown timed out' }
  $p.WaitForExit()
  if ($p.ExitCode -ne 0) { throw "Desktop exit code '$($p.ExitCode)'" }
  Write-Host 'Production native dialog E2E (UI Automation): PASS'
} finally {
  if ($p -and -not $p.HasExited) { $p.Kill(); $p.WaitForExit() }
  $env:APPDATA = $oldAppData
  Remove-Item -Recurse -Force $work -ErrorAction SilentlyContinue
}
