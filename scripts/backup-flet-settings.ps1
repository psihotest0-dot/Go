<#
.SYNOPSIS
Keeps dated copies of the settings of the Flet client (settings.json).

.DESCRIPTION
Called by scripts/backup.ps1. The file is small, but it holds the user_id, the only key to the
conversations, the memories and the files of the person in the database: with a dump alone a new
client makes a new user_id and shows an empty application.

* A copy is made only of a file that reads as JSON and has a user_id. When settings.json does not,
  the client's own last good copy next to it (settings.json.bak) is taken.
* Nothing is overwritten: each different state is a file of its own, settings_<date>_<time>.json.
  A file that has not changed since the last copy is not copied again.
* Copies are pruned for each user_id separately, so a client that starts anew, with a new
  user_id, never pushes out the copies of the old one.
* No client, or no settings yet, is not an error. The user_id is never printed.

To give them back: copy the newest file to <Flet>\settings.json BEFORE the client is started.

.PARAMETER BackupDir
The folder of the dumps; the copies go to <BackupDir>\flet-settings.

.PARAMETER FletDir
The folder with settings.json. Defaults to the sibling folder of the repository, ..\Flet.

.PARAMETER Keep
How many copies to keep for each user_id, oldest removed first. Defaults to 14. 0 disables pruning.
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$BackupDir,
    [string]$FletDir = "",
    [int]$Keep = 14
)

$ErrorActionPreference = "Stop"

if (-not $FletDir) {
    $FletDir = Join-Path (Split-Path -Parent (Split-Path -Parent $PSScriptRoot)) "Flet"
}

# The user_id of a settings file, "" when it is no settings file.
function Get-SettingsUser([string]$Path) {
    try {
        $settings = Get-Content -LiteralPath $Path -Raw -Encoding UTF8 -ErrorAction Stop | ConvertFrom-Json -ErrorAction Stop
        return ([string]$settings.user_id).Trim()
    } catch {
        return ""
    }
}

$candidates = @("settings.json", "settings.json.bak") | ForEach-Object { Join-Path $FletDir $_ } |
    Where-Object { Test-Path -LiteralPath $_ -PathType Leaf }
if (-not $candidates) {
    Write-Host "No settings of the Flet client in $FletDir; nothing to copy."
    return
}

$source = $candidates | Where-Object { Get-SettingsUser $_ } | Select-Object -First 1
if (-not $source) {
    Write-Warning "The settings of the Flet client in $FletDir cannot be read or have no user_id; no copy was made, the earlier ones stay."
    return
}
if ((Split-Path -Leaf $source) -ne "settings.json") {
    Write-Warning "settings.json of the Flet client is missing, cannot be read or has no user_id; its last good copy ($(Split-Path -Leaf $source)) is taken."
}

$target = Join-Path $BackupDir "flet-settings"
New-Item -ItemType Directory -Force -Path $target | Out-Null

# The name has the time, so the order of the names is the order of the copies.
function Get-Copies {
    Get-ChildItem -LiteralPath $target -File | Where-Object { $_.Name -match '^settings_\d{8}_\d{6}\.json$' } | Sort-Object Name -Descending
}

$sourceHash = (Get-FileHash -LiteralPath $source -Algorithm SHA256).Hash
$newest = Get-Copies | Select-Object -First 1
if ($newest -and (Get-FileHash -LiteralPath $newest.FullName -Algorithm SHA256).Hash -eq $sourceHash) {
    Write-Host "The settings of the Flet client have not changed since $($newest.Name)."
    return
}

$copy = Join-Path $target ("settings_{0}.json" -f (Get-Date -Format "yyyyMMdd_HHmmss"))
$part = "$copy.part"
Copy-Item -LiteralPath $source -Destination $part -Force
# The client may write the file at the same moment: what was copied is what is checked.
if (-not (Get-SettingsUser $part)) {
    Remove-Item -LiteralPath $part -Force
    Write-Warning "The copy of the settings of the Flet client cannot be read; it was not kept, the earlier ones stay."
    return
}
Move-Item -LiteralPath $part -Destination $copy -Force
Write-Host "The settings of the Flet client were copied to $copy"

if ($Keep -gt 0) {
    Get-Copies | Group-Object { Get-SettingsUser $_.FullName } | Where-Object { $_.Name } | ForEach-Object {
        $_.Group | Select-Object -Skip $Keep | ForEach-Object {
            Write-Host "Pruning an old copy of the settings: $($_.Name)"
            Remove-Item -LiteralPath $_.FullName -Force
        }
    }
}
