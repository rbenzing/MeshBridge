# Packs the production executable built by build-windows.ps1 into desktop/build/release:
# MeshBridge-<version>-windows-x64-preview.zip and SHA256SUMS.txt. It builds and publishes nothing.
[CmdletBinding()]
param()
$ErrorActionPreference = 'Stop'
$root = Split-Path $PSScriptRoot -Parent
$version = (Get-Content "$PSScriptRoot/wails.json" -Raw | ConvertFrom-Json).info.productVersion
$exe = "$PSScriptRoot/build/bin/MeshBridge-desktop.exe"
if (-not (Test-Path $exe -PathType Leaf)) { throw 'Build the executable first: desktop/build-windows.ps1 -Locked -NativeSmoke' }
# An executable left over from another version must not be packed under this one.
$built = (Get-Item $exe).VersionInfo.ProductVersion
if ($built -ne $version) { throw "The executable is version '$built', not $version. Build it again." }

$out = "$PSScriptRoot/build/release"
if (Test-Path $out) { Remove-Item $out -Recurse -Force }
$name = "MeshBridge-$version-windows-x64-preview"
$folder = New-Item -ItemType Directory "$out/$name"
Copy-Item $exe "$folder/MeshBridge.exe"
Copy-Item "$root/LICENSE" "$folder/LICENSE.txt"
node "$root/scripts/third-party-notices.mjs" "$folder/THIRD-PARTY-NOTICES.txt"
if ($LASTEXITCODE -ne 0) { throw 'Could not collect the third-party licences' }
@"
MeshBridge $version for Windows x64 (preview)

Start MeshBridge.exe; nothing is installed. It needs Windows 10 or 11 with the Microsoft Edge WebView2 runtime,
which Windows 11 includes.

- This is a preview. It is tested mainly against simulated radios.
- The program is not signed, so Windows SmartScreen may warn when you first start it. Compare the zip file with
  SHA256SUMS.txt from the release page before you run it.
- Profiles, message history and their keys are in %APPDATA%\MeshBridge. Back up that folder before you update.

Source code: https://github.com/rbenzing/MeshBridge/tree/v$version
Licence: GPL-3.0-only (LICENSE.txt). Components and their licences: THIRD-PARTY-NOTICES.txt.
"@ | Set-Content "$folder/README.txt" -Encoding utf8
Compress-Archive "$folder" "$out/$name.zip"
Remove-Item $folder -Recurse -Force
"$((Get-FileHash "$out/$name.zip" -Algorithm SHA256).Hash.ToLower())  $name.zip" | Set-Content "$out/SHA256SUMS.txt" -Encoding ascii
Get-ChildItem $out | ForEach-Object { Write-Host "$($_.Name)  $($_.Length) bytes" }
