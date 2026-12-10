# Operator-approved DPAPI cross-account check for MeshBridge (sqlite-encrypted-storage).
# Run from an ELEVATED PowerShell at the repository root with Go on PATH:
#   powershell -NoProfile -ExecutionPolicy Bypass -File scripts\dpapi_cross_account.ps1
# It builds the vault test binary, creates a DPAPI key as the invoking account and
# proves that account can reload it (positive control) and that the foreign-account
# assertion trips for the owner (negative control). It then creates a temporary
# standard local user, runs the assertion as that user against the same key, and
# always removes the user, its profile and the shared folder. The password exists
# only in memory. Results go to <WorkDir>\elevated-run.txt.
param([string]$WorkDir = (Join-Path ([IO.Path]::GetTempPath()) ("meshbridge-dpapi-" + [guid]::NewGuid().ToString('N'))))
$ErrorActionPreference = 'Stop'
$id = [Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()
if (-not $id.IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) { throw 'run from an elevated PowerShell' }
New-Item -ItemType Directory -Force -Path $WorkDir | Out-Null
$src = (Resolve-Path $WorkDir).Path
$repo = Split-Path -Parent $PSScriptRoot
Push-Location $repo
try {
    & go test -c -o (Join-Path $src 'vault.test.exe') ./internal/vault
    if ($LASTEXITCODE -ne 0) { throw 'go test -c failed' }
} finally { Pop-Location }
$exe = Join-Path $src 'vault.test.exe'
$key = Join-Path $src 'store.key'
$env:MESHBRIDGE_DPAPI_CREATE_KEY = $key
& cmd.exe /c "`"$exe`" -test.run TestDPAPICreateKeyForAccountCheck -test.v -test.count=1 > `"$src\owner-positive-control.txt`" 2>&1"
if ($LASTEXITCODE -ne 0) { throw 'owner positive control failed' }
Remove-Item Env:MESHBRIDGE_DPAPI_CREATE_KEY
$env:MESHBRIDGE_DPAPI_FOREIGN_KEY = $key
& cmd.exe /c "`"$exe`" -test.run TestDPAPIForeignAccountKeyRejected -test.v -test.count=1 > `"$src\owner-negative-control.txt`" 2>&1"
if ($LASTEXITCODE -eq 0) { throw 'negative control did not trip: the assertion cannot detect an unwrap' }
Remove-Item Env:MESHBRIDGE_DPAPI_FOREIGN_KEY
$log = Join-Path $src 'elevated-run.txt'
$name = 'mbdpapitest'
$shared = 'C:\ProgramData\MeshBridgeDPAPITest'
$out = New-Object System.Collections.Generic.List[string]
$created = $false
$sid = $null
try {
    if (Get-LocalUser -Name $name -ErrorAction SilentlyContinue) { throw "account $name already exists; refusing to reuse it" }
    if (Test-Path $shared) { throw "$shared already exists; refusing to reuse it" }
    $bytes = New-Object byte[] 24
    [Security.Cryptography.RandomNumberGenerator]::Create().GetBytes($bytes)
    $sec = ConvertTo-SecureString ([Convert]::ToBase64String($bytes) + 'aA1!') -AsPlainText -Force
    [Array]::Clear($bytes, 0, $bytes.Length)
    New-LocalUser -Name $name -Password $sec -Description 'Temporary MeshBridge DPAPI test - delete' -AccountNeverExpires -PasswordNeverExpires -UserMayNotChangePassword | Out-Null
    $created = $true
    $sid = (Get-LocalUser -Name $name).SID.Value
    try { Add-LocalGroupMember -Group 'Users' -Member $name } catch { $out.Add("note: Users membership: $($_.Exception.Message)") }
    $admins = Get-LocalGroupMember -Group 'Administrators' | Where-Object { $_.SID.Value -eq $sid }
    if ($admins) { throw 'test account unexpectedly has Administrators membership' }
    $out.Add("temporary standard account created (not an administrator)")

    New-Item -ItemType Directory -Path $shared | Out-Null
    Copy-Item (Join-Path $src 'vault.test.exe'), (Join-Path $src 'store.key') $shared
    & icacls.exe $shared /grant "${name}:(OI)(CI)M" | Out-Null
    @(
        '@echo off'
        "set MESHBRIDGE_DPAPI_FOREIGN_KEY=$shared\store.key"
        "whoami > `"$shared\out.txt`""
        "`"$shared\vault.test.exe`" -test.run TestDPAPIForeignAccountKeyRejected -test.v -test.count=1 >> `"$shared\out.txt`" 2>&1"
        "echo test exit %ERRORLEVEL% >> `"$shared\out.txt`""
    ) | Set-Content (Join-Path $shared 'run.cmd') -Encoding ascii

    Start-Service seclogon
    $cred = New-Object System.Management.Automation.PSCredential(".\$name", $sec)
    $p = Start-Process cmd.exe -ArgumentList '/c', "`"$shared\run.cmd`"" -Credential $cred -LoadUserProfile -WorkingDirectory $shared -WindowStyle Hidden -PassThru -Wait
    $out.Add("foreign-account process exit: $($p.ExitCode)")
    if (Test-Path "$shared\out.txt") { Get-Content "$shared\out.txt" | ForEach-Object { $out.Add($_) } }
    else { $out.Add('ERROR: no output from foreign-account run') }
} catch {
    $out.Add("ERROR: $($_.Exception.Message)")
} finally {
    $sec = $null; $cred = $null
    if ($created) {
        try { Remove-LocalUser -Name $name } catch { $out.Add("cleanup error (user): $($_.Exception.Message)") }
        if ($sid) {
            try { Get-CimInstance Win32_UserProfile | Where-Object { $_.SID -eq $sid } | Remove-CimInstance } catch { $out.Add("cleanup error (profile): $($_.Exception.Message)") }
        }
    }
    if (Test-Path $shared) { try { Remove-Item $shared -Recurse -Force } catch { $out.Add("cleanup error (folder): $($_.Exception.Message)") } }
    $profileLeft = if ($sid) { [bool](Get-CimInstance Win32_UserProfile | Where-Object { $_.SID -eq $sid }) } else { $false }
    $out.Add("cleanup: user exists=$([bool](Get-LocalUser -Name $name -ErrorAction SilentlyContinue)); profile exists=$profileLeft; shared folder exists=$(Test-Path $shared)")
    $out | Set-Content $log -Encoding utf8
}
