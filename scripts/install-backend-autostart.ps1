<#
.SYNOPSIS
Makes the backend start by itself when you log on to Windows (P150), or stops that with -Remove.

.DESCRIPTION
Puts the shortcut "Lili backend.lnk" into your Startup folder
(shell:startup, %APPDATA%\Microsoft\Windows\Start Menu\Programs\Startup). It runs
scripts\run-backend.ps1 in a minimized window: wait for PostgreSQL, build, start, start again
after a crash. No administrator rights are needed and nothing else is changed; -Remove deletes
the shortcut.

.EXAMPLE
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\install-backend-autostart.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\install-backend-autostart.ps1 -Remove
#>
[CmdletBinding()]
param([switch]$Remove)

$ErrorActionPreference = "Stop"
$link = Join-Path ([Environment]::GetFolderPath("Startup")) "Lili backend.lnk"

if ($Remove) {
    if (Test-Path $link) {
        Remove-Item $link
        Write-Host "Removed $link"
    } else {
        Write-Host "There is no $link"
    }
    exit 0
}

$repoRoot = Split-Path -Parent $PSScriptRoot
$shell = New-Object -ComObject WScript.Shell
$shortcut = $shell.CreateShortcut($link)
$shortcut.TargetPath = Join-Path $env:SystemRoot "System32\WindowsPowerShell\v1.0\powershell.exe"
$shortcut.Arguments = "-NoProfile -ExecutionPolicy Bypass -File `"$(Join-Path $PSScriptRoot 'run-backend.ps1')`""
$shortcut.WorkingDirectory = $repoRoot
$shortcut.WindowStyle = 7 # minimized
$shortcut.Description = "Lili backend: build and run main.exe, start it again after a crash"
$shortcut.Save()
Write-Host "Created $link"
