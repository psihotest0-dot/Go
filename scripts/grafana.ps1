<#
.SYNOPSIS
Starts Grafana and opens the dashboard of Lili's answers day by day; -Stop stops Grafana again.

.DESCRIPTION
Grafana is not needed all day (profile "tools" in docker-compose.yml), so it runs only when somebody
looks. Before it starts, this script makes the database user of Grafana ready
(scripts\grafana-reader.sql): it can read the numbers of two views and nothing else. Its password is
made here the first time and kept in .env (GRAFANA_DB_PASSWORD); it is never printed. A restored
backup carries no privileges, so the file is run at every start.
The dashboard asks for the admin password of Grafana (GRAFANA_ADMIN_PASSWORD) once per browser.

.EXAMPLE
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\grafana.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\grafana.ps1 -Stop
#>
[CmdletBinding()]
param(
    [switch]$Stop,
    [switch]$NoBrowser
)

# Keep this file ASCII-only: Windows PowerShell 5.1 reads BOM-less files as ANSI.
$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
. (Join-Path $PSScriptRoot "lib\db-container.ps1")
$dashboard = "http://127.0.0.1:3000/d/lili-days"

# docker writes its progress to stderr, which ends a script under "Stop" (PowerShell 5.1).
function Invoke-Compose([string[]]$Arguments) {
    $ErrorActionPreference = "Continue"
    & docker compose @Arguments 2>&1 | ForEach-Object { Write-Host "$_" }
    if ($LASTEXITCODE -ne 0) {
        throw "docker compose $($Arguments[0]) failed with exit code $LASTEXITCODE."
    }
}

function Get-ReaderPassword {
    $envFile = Join-Path $repoRoot ".env"
    foreach ($line in [IO.File]::ReadAllLines($envFile)) {
        if ($line -match '^\s*GRAFANA_DB_PASSWORD\s*=\s*"?([^"]*)"?\s*$' -and $matches[1]) {
            # Kept before the next -notmatch: that one fills $matches again, without a [1].
            $found = $matches[1]
            # It goes into an SQL statement: only what this script makes is accepted.
            if ($found -notmatch '^[0-9a-f]{32,128}$') {
                throw "GRAFANA_DB_PASSWORD in .env must be 32 or more characters 0-9 and a-f; remove the line and a new one is made."
            }
            return $found
        }
    }
    $bytes = New-Object byte[] 24
    $random = [Security.Cryptography.RandomNumberGenerator]::Create()
    $random.GetBytes($bytes)
    $random.Dispose()
    $password = -join ($bytes | ForEach-Object { $_.ToString("x2") })
    # Added at the end, on a line of its own, without a byte order mark; the other lines stay as they are.
    $text = [IO.File]::ReadAllText($envFile)
    $start = ""
    if ($text.Length -gt 0 -and -not $text.EndsWith("`n")) { $start = "`n" }
    $utf8 = New-Object Text.UTF8Encoding($false)
    [IO.File]::AppendAllText($envFile, "$start# The password of the read-only database user of Grafana (scripts/grafana.ps1).`nGRAFANA_DB_PASSWORD=`"$password`"`n", $utf8)
    Write-Host "Added GRAFANA_DB_PASSWORD to .env."
    return $password
}

Push-Location $repoRoot
try {
    if ($Stop) {
        Invoke-Compose @("stop", "grafana")
        Write-Host "Grafana is stopped."
        return
    }

    $target = Get-DatabaseTarget (Get-DatabaseUrl $repoRoot)
    $password = Get-ReaderPassword
    $sql = [IO.File]::ReadAllText((Join-Path $PSScriptRoot "grafana-reader.sql"))
    $sql += "`nALTER ROLE grafana_reader PASSWORD '$password';`n"
    # Postgres takes an empty password for "none" and only gives a notice; the graphs would stay empty.
    $sql += 'DO $$ BEGIN IF (SELECT rolpassword IS NULL FROM pg_authid WHERE rolname = ''grafana_reader'') THEN RAISE EXCEPTION ''grafana_reader has no password''; END IF; END $$;'
    $sql += "`n"
    Invoke-DbSql -Service "db" -User $target.User -Database $target.Name -Sql $sql | Out-Null

    Invoke-Compose @("up", "-d", "grafana")
    Write-Host "Waiting for Grafana ..."
    $deadline = (Get-Date).AddMinutes(3)
    $ready = $false
    while (-not $ready -and (Get-Date) -lt $deadline) {
        try {
            $ready = (Invoke-WebRequest -Uri "http://127.0.0.1:3000/api/health" -UseBasicParsing -TimeoutSec 3).StatusCode -eq 200
        } catch {
            Start-Sleep -Seconds 2
        }
    }
    if (-not $ready) {
        throw "Grafana does not answer on port 3000 after 3 minutes: docker compose logs grafana"
    }
    Write-Host "Ready: $dashboard"
    if (-not $NoBrowser) {
        Start-Process $dashboard
    }
} finally {
    Pop-Location
}
