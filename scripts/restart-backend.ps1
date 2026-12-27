<#
.SYNOPSIS
Restarts the backend with the newest code (P150): a graceful stop of the one that runs, then
scripts\run-backend.ps1 in a new window (which builds main.exe again; when the build fails it runs the
last one, and this script says so and ends with 2).

.DESCRIPTION
The stop is Ctrl+C sent to the console of the process that listens on port 8080
(scripts\send-ctrl-c.ps1): the server finishes what it is doing ("server stopped gracefully" in
backend.log). It works the same for a backend started by run-backend.ps1, by `go run main.go` in
a terminal or by main.exe. If it has not stopped after 60 s, -Force stops it hard; without -Force
the script ends and says so.

-StopOnly stops and does not start again.

.EXAMPLE
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\restart-backend.ps1
#>
[CmdletBinding()]
param(
    [string]$ListenPort = "8080",
    [switch]$Force,
    [switch]$StopOnly
)

$ErrorActionPreference = "Stop"
$here = $PSScriptRoot

function Get-Holder {
    Get-NetTCPConnection -LocalPort ([int]$ListenPort) -State Listen -ErrorAction SilentlyContinue | Select-Object -First 1
}

$holder = Get-Holder
if ($holder) {
    $processId = [int]$holder.OwningProcess
    Write-Host "Stopping the backend (pid $processId) with Ctrl+C ..."
    $helper = Start-Process powershell -WindowStyle Hidden -PassThru -Wait -ArgumentList @(
        "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", (Join-Path $here "send-ctrl-c.ps1"), "-ProcessId", "$processId")
    if ($helper.ExitCode -ne 0) {
        Write-Host "Ctrl+C could not be sent (helper exit $($helper.ExitCode))."
    }
    $deadline = (Get-Date).AddSeconds(60)
    while ((Get-Process -Id $processId -ErrorAction SilentlyContinue) -and (Get-Date) -lt $deadline) {
        Start-Sleep -Milliseconds 500
    }
    if (Get-Process -Id $processId -ErrorAction SilentlyContinue) {
        if (-not $Force) {
            Write-Host "The backend (pid $processId) has not stopped after 60 s. Run again with -Force to stop it hard."
            exit 1
        }
        Write-Host "Stopping it hard (-Force)."
        Stop-Process -Id $processId -Force
    }
    Write-Host "Stopped."
} else {
    Write-Host "No backend listens on port $ListenPort."
}

if ($StopOnly) {
    exit 0
}

Start-Process powershell -WorkingDirectory (Split-Path -Parent $here) -ArgumentList @(
    "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", (Join-Path $here "run-backend.ps1"))
Write-Host "Started run-backend.ps1 in a new window; waiting for port $ListenPort (the build takes a while) ..."
$deadline = (Get-Date).AddMinutes(5)
do {
    Start-Sleep -Seconds 2
    $holder = Get-Holder
} while (-not $holder -and (Get-Date) -lt $deadline)
if ($holder) {
    Write-Host "The backend listens on port $ListenPort (pid $($holder.OwningProcess))."
    $oldBuildNote = Join-Path $env:TEMP "lili-backend-old-build-$ListenPort.txt"
    if (Test-Path -LiteralPath $oldBuildNote) {
        Write-Host "WARNING: $(Get-Content -LiteralPath $oldBuildNote -Raw)"
        exit 2
    }
} else {
    Write-Host "Nothing listens on port $ListenPort after 5 minutes: look at the window ""Lili backend"" and backend.log."
    exit 1
}
