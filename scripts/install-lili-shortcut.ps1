<#
.SYNOPSIS
Puts the shortcut "Lili" with the heart icon on your desktop: one click starts Docker Desktop,
the backend, VS Code and the Flet client (scripts\start-lili.ps1). -Remove deletes it.

.DESCRIPTION
Run it once after the repository is in place, for example after Windows was installed again and
the folders were restored from a backup. The shortcut points into this repository folder, so it
must be made again if the folder moves. -StartMenu puts it into the Start menu too. -FletDir is
passed on to start-lili.ps1 when the Flet client is not in the sibling folder ..\Flet. To pin it
to the taskbar: right-click the shortcut on the desktop, then "Pin to taskbar". No administrator
rights are needed.

.EXAMPLE
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\install-lili-shortcut.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\install-lili-shortcut.ps1 -StartMenu
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\install-lili-shortcut.ps1 -Remove
#>
[CmdletBinding()]
param(
    [switch]$StartMenu,
    [string]$FletDir = "",
    [switch]$Remove
)

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
$links = @(Join-Path ([Environment]::GetFolderPath("Desktop")) "Lili.lnk")
if ($StartMenu -or $Remove) {
    $links += Join-Path ([Environment]::GetFolderPath("Programs")) "Lili.lnk"
}

if ($Remove) {
    foreach ($link in $links) {
        if (Test-Path $link) {
            Remove-Item $link
            Write-Host "Removed $link"
        }
    }
    exit 0
}

$icon = Join-Path $PSScriptRoot "lili.ico"
if (-not (Test-Path $icon)) {
    throw "The icon $icon is missing; it is part of the repository."
}
$arguments = "-NoProfile -ExecutionPolicy Bypass -File `"$(Join-Path $PSScriptRoot 'start-lili.ps1')`""
if ($FletDir) {
    $arguments += " -FletDir `"$FletDir`""
}

$shell = New-Object -ComObject WScript.Shell
foreach ($link in $links) {
    $shortcut = $shell.CreateShortcut($link)
    $shortcut.TargetPath = Join-Path $env:SystemRoot "System32\WindowsPowerShell\v1.0\powershell.exe"
    $shortcut.Arguments = $arguments
    $shortcut.WorkingDirectory = $repoRoot
    $shortcut.IconLocation = "$icon,0"
    $shortcut.Description = "Lili: Docker Desktop, the backend, VS Code and the Flet client"
    $shortcut.Save()
    Write-Host "Created $link"
}
