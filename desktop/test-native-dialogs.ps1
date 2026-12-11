# Drives the PRODUCTION desktop executable through Windows UI Automation to exercise the real
# Win32 dialogs (save, open, Yes/No MessageBox) end to end. Uses an isolated temporary APPDATA and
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
function Set-Edit($parent, [string]$name, [string]$value) {
  $e = Wait-For "edit '$name'" { Find-Named $parent $name $CT::Edit }
  $e.GetCurrentPattern([System.Windows.Automation.ValuePattern]::Pattern).SetValue($value)
}
# Native dialogs are #32770 windows of the desktop process. UI Automation lists an owned dialog
# under its owner window, so search the desktop's children and the main window's children.
function Get-Dialogs([int]$procId) {
  $c = New-Object System.Windows.Automation.AndCondition((New-Condition $AE::ProcessIdProperty $procId), (New-Condition $AE::ClassNameProperty '#32770'))
  @($AE::RootElement.FindAll($Scope::Children, $c)) + @($script:window.FindAll($Scope::Children, $c))
}
# Invokes a web button that opens a native dialog and waits for it (the first shell dialog of a session can
# take several seconds). The UI disables the button while the request is in flight; if it is still enabled
# after 3 s with no dialog, Chromium dropped the UIA Invoke (seen while its accessibility tree initializes)
# and it is invoked again, at most three times.
function Open-Dialog($parent, $button, [string]$title) {
  $label = [string]$button
  Invoke-Button $parent $label
  $invokes = 1; $last = Get-Date; $deadline = (Get-Date).AddSeconds(45)
  do {
    foreach ($w in Get-Dialogs $p.Id) { if ($w.Current.Name -eq $title) { return $w } }
    $b = Find-Named $parent $label $CT::Button
    if ($b -and $b.Current.IsEnabled -and ((Get-Date) - $last).TotalSeconds -gt 3 -and $invokes -lt 3) {
      Write-Host "Invoke of '$label' was not processed; invoking again"
      $b.GetCurrentPattern([System.Windows.Automation.InvokePattern]::Pattern).Invoke(); $invokes++; $last = Get-Date
    }
    Start-Sleep -Milliseconds 200
  } while ((Get-Date) -lt $deadline)
  throw "Native dialog '$title' did not open"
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
# Chromium's <select> exposes no selection pattern to the managed UIA client: focus the select and post the
# key presses to the WebView2 render widget window (WM_KEYDOWN/WM_KEYUP), which works without a foreground
# window or an unlocked input desktop (SendKeys/SendInput are refused on a locked workstation), then verify.
function Send-Key([IntPtr]$hwnd, [int]$vk) {
  $null = [MeshBridgeTest.User32]::PostMessage($hwnd, 0x0100, [IntPtr]$vk, [IntPtr]1)
  $null = [MeshBridgeTest.User32]::PostMessage($hwnd, 0x0101, [IntPtr]$vk, [IntPtr]0xC0000001)
  Start-Sleep -Milliseconds 80
}
Add-Type -TypeDefinition @'
using System; using System.Text; using System.Runtime.InteropServices;
public static class MeshBridgeTestWindows {
  delegate bool EnumProc(IntPtr hwnd, IntPtr lParam);
  [DllImport("user32.dll")] static extern bool EnumChildWindows(IntPtr parent, EnumProc proc, IntPtr lParam);
  [DllImport("user32.dll", CharSet = CharSet.Unicode)] static extern int GetClassName(IntPtr hwnd, StringBuilder name, int max);
  // The WebView2 render widget is a child HWND that UI Automation does not expose by class name.
  public static IntPtr FindChild(IntPtr parent, string className) {
    IntPtr found = IntPtr.Zero;
    EnumChildWindows(parent, (h, l) => { var s = new StringBuilder(256); GetClassName(h, s, 256); if (s.ToString() == className) { found = h; return false; } return true; }, IntPtr.Zero);
    return found;
  }
}
'@
function Select-Option($parent, [string]$combo, [int]$index, [string]$expected) {
  $hwnd = Wait-For 'WebView2 render widget' { $h = [MeshBridgeTestWindows]::FindChild([IntPtr]$parent.Current.NativeWindowHandle, 'Chrome_RenderWidgetHostHWND'); if ($h -ne [IntPtr]::Zero) { $h } }
  for ($attempt = 1; $attempt -le 3; $attempt++) {
    $c = Wait-For "focusable combo '$combo'" { $x = Find-Named $parent $combo $CT::ComboBox; if ($x -and $x.Current.IsEnabled -and $x.Current.IsKeyboardFocusable) { $x } }
    $c.SetFocus()
    Send-Key $hwnd 0x24 # VK_HOME
    for ($i = 0; $i -lt $index; $i++) { Send-Key $hwnd 0x28 } # VK_DOWN
    Start-Sleep -Milliseconds 300
    $value = $c.GetCurrentPropertyValue([System.Windows.Automation.ValuePattern]::ValueProperty)
    if ($value -eq $expected) { return }
    Write-Host "Select '$combo' shows '$value' after keyboard selection attempt $attempt"
  }
  throw "Could not select '$expected' in '$combo'"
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
  $null = Wait-For 'React UI' { Find-Named $window 'Export log' $CT::Button } 45

  # 1. Real save dialog writes a new file.
  $first = Join-Path $files 'console-export.txt'
  Complete-FileDialog (Open-Dialog $window 'Export log' 'Export MeshBridge data') $first
  $null = Wait-For 'export success status' { Find-Text $window 'Console log exported' }
  if (-not (Test-Path $first -PathType Leaf)) { throw 'Save dialog export did not create the file' }
  $hash = (Get-FileHash $first).Hash
  Write-Host 'PASS save dialog: new file written'

  # 2. Choosing an existing file is refused even after the OS overwrite prompt is accepted.
  Complete-FileDialog (Open-Dialog $window 'Export log' 'Export MeshBridge data') $first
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
  Press-DialogButton (Open-Dialog $window 'Export log' 'Export MeshBridge data') '2'
  $null = Wait-For 'cancel status' { Find-Text $window 'Export cancelled' }
  if ((Get-ChildItem $files).Count -ne 1) { throw 'Cancelled export created a file' }
  Write-Host 'PASS save dialog: cancel writes nothing'

  # 4. Native Yes/No confirmation: No keeps the radio, Yes removes it.
  Set-Edit $window 'New radio ID' 'uia-radio'
  Invoke-Button $window 'Add radio'
  $null = Wait-For 'radio added' { $b = Find-Named $window 'Remove radio' $CT::Button; $b -and $b.Current.IsEnabled }
  Press-DialogButton (Open-Dialog $window 'Remove radio' 'MeshBridge: confirm') '7'
  Start-Sleep -Seconds 2
  if (-not (Find-Named $window 'Remove radio' $CT::Button).Current.IsEnabled) { throw 'Declined confirmation removed the radio' }
  Press-DialogButton (Open-Dialog $window 'Remove radio' 'MeshBridge: confirm') '6'
  $null = Wait-For 'radio removed' { -not (Find-Named $window 'Remove radio' $CT::Button).Current.IsEnabled }
  Write-Host 'PASS confirmation dialog: No keeps, Yes removes'

  # 5. Real open dialog imports a backup bundle; malformed files are rejected in Go.
  Select-Option $window 'Protocol' 1 'Meshtastic'
  # Meshtastic radios use the full settings backup panel; the open dialog is the same native OpenBackup binding.
  $openBackup = 'Open full backup' + [char]0x2026 # keep this script ASCII for Windows PowerShell 5.1
  Invoke-Button $window 'Connect'
  Invoke-Button $window 'Settings'
  $good = Join-Path $files 'backup-good.json'; '{"bundle":"uia-native-dialog-test"}' | Set-Content -Encoding ascii -NoNewline $good
  $bad = Join-Path $files 'backup-bad.json'; '{"bundle":"x","extra":1}' | Set-Content -Encoding ascii -NoNewline $bad
  Complete-FileDialog (Open-Dialog $window $openBackup 'Open encrypted MeshBridge settings backup') $good
  $null = Wait-For 'backup loaded' { Find-Text $window 'Backup loaded' }
  Write-Host 'PASS open dialog: backup bundle loaded'
  Complete-FileDialog (Open-Dialog $window $openBackup 'Open encrypted MeshBridge settings backup') $bad
  $null = Wait-For 'invalid backup error' { Find-Text $window 'invalid backup file' }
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
