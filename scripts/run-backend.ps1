<#
.SYNOPSIS
Runs the backend and keeps it running (P150): builds main.exe from the current code, starts it,
and after a crash builds and starts it again.

.DESCRIPTION
Started at logon by the shortcut "Lili backend" in the Startup folder
(scripts\install-backend-autostart.ps1) and by scripts\restart-backend.ps1, in a window of its own
titled "Lili backend". Before the first start it waits for PostgreSQL (Docker Desktop starts with
Windows too, but later). It does not start a second backend: if port 8080 is taken it says by
which process and ends.

A crash (main.exe ends with a code other than 0) is followed by a new build and start after 15 s;
after 5 crashes in 10 minutes it stops trying and waits for Enter, so a broken build or a bad .env
does not loop forever. When the build fails, the last main.exe that was built is started instead (the
window and restart-backend.ps1 say so): half-written code must not leave the person without Lili. Only
with no main.exe at all it waits 60 s and tries the build again.

Stop: Ctrl+C in its window. The server stops gracefully and the window closes; that is a stop,
not a crash, so nothing starts again. To restart with the newest code: scripts\restart-backend.ps1.

.EXAMPLE
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\run-backend.ps1
#>
[CmdletBinding()]
param(
    [string]$ListenPort = "8080",
    [string]$DatabasePort = "5432"
)

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
Set-Location $repoRoot
$Host.UI.RawUI.WindowTitle = "Lili backend"

function Test-Port([string]$port) {
    $client = New-Object System.Net.Sockets.TcpClient
    try {
        $client.Connect("127.0.0.1", [int]$port)
        return $true
    } catch {
        return $false
    } finally {
        $client.Close()
    }
}

function Write-Line([string]$text) {
    Write-Host ("{0:HH:mm:ss}  {1}" -f (Get-Date), $text)
}

# A terminal of VS Code gets the values of .env when it is opened (python.terminal.useEnvFile), and the
# backend prefers its environment to .env: a key changed later would keep its old value after a restart
# from that terminal (2026-12-26). What .env sets is taken from .env.
function Clear-SettingsOfTerminal([string]$envFile) {
    if (-not (Test-Path -LiteralPath $envFile)) {
        return
    }
    foreach ($line in [IO.File]::ReadAllLines($envFile)) {
        if ($line -match '^\s*(?:export\s+)?([A-Za-z_][A-Za-z0-9_]*)\s*=') {
            [Environment]::SetEnvironmentVariable($Matches[1], $null, "Process")
        }
    }
}

# One "Lili backend" window at a time. The port alone does not show one that is still waiting for
# PostgreSQL: the Startup folder and the desktop shortcut "Lili" both started one, and the second
# could not take the port and started again and again (2026-12-14). Windows frees the lock when the
# window ends; up to 30 s are waited for it, so restart-backend.ps1 can start the new window while
# the old one is still closing.
$single = New-Object System.Threading.Mutex($false, "Local\LiliRunBackend")
$owned = $false
try {
    $owned = $single.WaitOne([TimeSpan]::FromSeconds(30))
} catch {
    # The window that held it ended without letting go (closed with its X): it is free now.
    $inner = $_.Exception
    while ($inner -and -not ($inner -is [System.Threading.AbandonedMutexException])) {
        $inner = $inner.InnerException
    }
    if (-not $inner) {
        throw
    }
    $owned = $true
}
if (-not $owned) {
    Write-Line "Another window ""Lili backend"" runs already (waiting for PostgreSQL, building or running). Not starting a second one."
    Start-Sleep -Seconds 20
    exit 0
}

$holder = Get-NetTCPConnection -LocalPort ([int]$ListenPort) -State Listen -ErrorAction SilentlyContinue | Select-Object -First 1
if ($holder) {
    $process = Get-Process -Id $holder.OwningProcess -ErrorAction SilentlyContinue
    Write-Line "Port $ListenPort is already taken by $($process.ProcessName) (pid $($holder.OwningProcess)): a backend runs already. Not starting a second one."
    Start-Sleep -Seconds 20
    exit 0
}

$waited = 0
while (-not (Test-Port $DatabasePort)) {
    if ($waited % 60 -eq 0) {
        Write-Line "Waiting for PostgreSQL on port $DatabasePort (is Docker Desktop running?) ..."
    }
    Start-Sleep -Seconds 5
    $waited += 5
}

# While the backend runs from an older main.exe this file says so; restart-backend.ps1 reads it.
$oldBuildNote = Join-Path $env:TEMP "lili-backend-old-build-$ListenPort.txt"

$crashes = New-Object System.Collections.Generic.List[datetime]
while ($true) {
    Write-Line "Building main.exe from the current code ..."
    & go build -o main.exe .
    if ($LASTEXITCODE -ne 0) {
        $buildExit = $LASTEXITCODE
        if (-not (Test-Path -LiteralPath ".\main.exe")) {
            Write-Line "go build failed (exit $buildExit) and there is no main.exe. Trying again in 60 s."
            Start-Sleep -Seconds 60
            continue
        }
        $builtAt = (Get-Item -LiteralPath ".\main.exe").LastWriteTime.ToString("yyyy-MM-dd HH:mm")
        $note = "go build failed (exit $buildExit): running the main.exe built at $builtAt, WITHOUT the newest code."
        Write-Line $note
        Set-Content -LiteralPath $oldBuildNote -Value $note -Encoding utf8
    } else {
        Remove-Item -LiteralPath $oldBuildNote -Force -ErrorAction SilentlyContinue
    }

    Clear-SettingsOfTerminal (Join-Path $repoRoot ".env")
    Write-Line "Starting the backend (log: backend.log). Ctrl+C here stops it."
    & .\main.exe
    $code = $LASTEXITCODE
    if ($code -eq 0) {
        Write-Line "The backend stopped (exit 0)."
        break
    }

    $now = Get-Date
    $crashes.Add($now)
    $recent = @($crashes | Where-Object { $_ -gt $now.AddMinutes(-10) })
    Write-Line "The backend ended with exit code $code ($($recent.Count) in the last 10 minutes)."
    if ($recent.Count -ge 5) {
        Write-Line "5 crashes in 10 minutes: not starting it again. Look at backend.log, then run scripts\restart-backend.ps1."
        Read-Host "Press Enter to close this window"
        exit 1
    }
    Write-Line "Starting it again in 15 s."
    Start-Sleep -Seconds 15
}
