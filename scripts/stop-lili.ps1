<#
.SYNOPSIS
Closes everything start-lili.ps1 started, in one go: the backend, Lemonade with the chat model, the
Flet client, VS Code and Docker Desktop.

.DESCRIPTION
Behind the power button of the Flet client, which asks first and then starts this script
in its own window; it can be run by hand too, and then it does not ask. Each part is closed only if
it runs, the gentle way first:
- the backend: scripts\restart-backend.ps1 -StopOnly (Ctrl+C, the answer in progress ends cleanly;
  run-backend.ps1 does not start it again after a clean stop); then any "Lili backend" window still
  open is ended, also one that was still waiting for PostgreSQL (the one from the Startup folder);
- Lemonade: every model is unloaded (POST /api/v1/unload), so the video memory is free, then
  LemonadeServer.exe is asked to close, and ended if it is still there after 10 s;
- the Flet client: it closes itself after pressing the button; one still running after 20 s is ended;
- VS Code: asked to close like the X of its window, so it asks about unsaved files and is never forced
  (the Claude sessions in it end with it);
- Docker Desktop: "docker desktop stop". The containers (PostgreSQL, the embedder, the Alpaca bot,
  the backup service) stop with it and come back by themselves (restart: unless-stopped) when the
  desktop shortcut "Lili" starts Docker Desktop again.
While the backend is stopped Lili does not answer in Telegram and the reminders wait.
-DryRun only says what would be closed. -Skip names parts to leave running (Backend, Lemonade, Flet,
Code, Docker). The window stays open on a problem.

.EXAMPLE
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\stop-lili.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\stop-lili.ps1 -DryRun
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\stop-lili.ps1 -Skip Docker,Code
#>
[CmdletBinding()]
param(
    [string]$ListenPort = "8080",
    [string]$FletDir = "",
    [string[]]$Skip = @(),
    [switch]$DryRun
)

$ErrorActionPreference = "Stop"
# "powershell -File stop-lili.ps1 -Skip Docker,Code" hands the list over as ONE string
# "Docker,Code" (only -Command parses it as an array), and a skip list that matched nothing
# closed VS Code and the session in it on 2026-12-14. Split it here.
$Skip = @($Skip | ForEach-Object { $_ -split "," } | ForEach-Object { $_.Trim() } | Where-Object { $_ })
$known = @("Backend", "Lemonade", "Flet", "Code", "Docker")
foreach ($part in $Skip) {
    if (-not ($known | Where-Object { $_ -ieq $part })) {
        Write-Host "Unknown part to skip: '$part' (known: $($known -join ', ')). Nothing was closed." -ForegroundColor Yellow
        exit 2
    }
}
$repoRoot = Split-Path -Parent $PSScriptRoot
if (-not $FletDir) {
    $FletDir = Join-Path (Split-Path -Parent $repoRoot) "Flet"
}
$Host.UI.RawUI.WindowTitle = "Lili stop"
$problems = New-Object System.Collections.Generic.List[string]

function Write-Line([string]$text) {
    Write-Host ("{0:HH:mm:ss}  {1}" -f (Get-Date), $text)
}

function Get-EnvSetting([string]$name) {
    # Reads one setting from the repository's .env (the backend reads the same file); "" if unset.
    $file = Join-Path $repoRoot ".env"
    if (-not (Test-Path $file)) {
        return ""
    }
    foreach ($line in Get-Content $file) {
        if ($line -match "^\s*$name\s*=\s*(.*?)\s*$") {
            return $Matches[1].Trim('"', "'")
        }
    }
    return ""
}

function Wait-Gone([string]$name, [int]$seconds) {
    # $true when no process of that name is left within the time.
    $deadline = (Get-Date).AddSeconds($seconds)
    while ((Get-Process -Name $name -ErrorAction SilentlyContinue) -and (Get-Date) -lt $deadline) {
        Start-Sleep -Milliseconds 500
    }
    return -not (Get-Process -Name $name -ErrorAction SilentlyContinue)
}

function Get-FletProcess {
    Get-CimInstance Win32_Process -Filter "Name = 'python.exe' OR Name = 'pythonw.exe'" -ErrorAction SilentlyContinue |
        Where-Object { $_.CommandLine -and $_.CommandLine -like "*main.py*" -and (
            $_.ExecutablePath -like "$FletDir\*" -or $_.CommandLine -like "*$FletDir\main.py*") }
}

function Wants([string]$part) {
    return -not ($Skip | Where-Object { $_ -ieq $part })
}

function Invoke-Taskkill {
    # taskkill without /F writes an error for every process of that name without a window (VS Code's
    # helpers, Lemonade with --silent). Under "Stop" Windows PowerShell 5.1 turns that line into an
    # error that ended this script there (2026-12-15: VS Code and Docker were never reached), so it
    # runs with "Continue" and its output is dropped; the Wait-Gone after it says what happened.
    $ErrorActionPreference = "Continue"
    & taskkill.exe @args 2>&1 | Out-Null
}

function Get-RunBackendWindow {
    # The "Lili backend" windows (scripts\run-backend.ps1), also one that is still waiting for
    # PostgreSQL or building, so nothing listens on the port yet.
    Get-CimInstance Win32_Process -Filter "Name = 'powershell.exe' OR Name = 'pwsh.exe'" -ErrorAction SilentlyContinue |
        Where-Object { $_.ProcessId -ne $PID -and $_.CommandLine -match '-File\s+"?[^"]*\\scripts\\run-backend\.ps1' }
}

trap {
    # An unexpected error: keep the window open, so it can be read.
    Write-Host ""
    Write-Host "ERROR: $_" -ForegroundColor Yellow
    Read-Host "Press Enter to close this window"
    exit 1
}

if ($DryRun) {
    Write-Line "Dry run: nothing is closed."
}

# 1. The backend first: it uses the model, the database and the embedder.
if (Wants "Backend") {
    if (Get-NetTCPConnection -LocalPort ([int]$ListenPort) -State Listen -ErrorAction SilentlyContinue) {
        Write-Line "Stopping the backend (port $ListenPort) ..."
        if (-not $DryRun) {
            & powershell -NoProfile -ExecutionPolicy Bypass -File (Join-Path $PSScriptRoot "restart-backend.ps1") -ListenPort $ListenPort -StopOnly
            if ($LASTEXITCODE -ne 0) {
                $problems.Add("The backend did not stop (restart-backend.ps1 -StopOnly exit $LASTEXITCODE): look at the window ""Lili backend"".")
            }
        }
    } else {
        Write-Line "The backend does not listen on port $ListenPort."
    }
    # A "Lili backend" window left over: one waiting for PostgreSQL, a second one started next to the
    # first, or the one whose backend was just stopped and that has not closed yet. The backend
    # itself is stopped by now, so the window is only a loop and is ended.
    $windows = @(Get-RunBackendWindow)
    if ($windows.Count -gt 0 -and -not $DryRun) {
        $deadline = (Get-Date).AddSeconds(5)
        while (@(Get-RunBackendWindow).Count -gt 0 -and (Get-Date) -lt $deadline) {
            Start-Sleep -Milliseconds 500
        }
        $windows = @(Get-RunBackendWindow)
    }
    foreach ($w in $windows) {
        Write-Line "Closing the window ""Lili backend"" (pid $($w.ProcessId)) ..."
        if (-not $DryRun) {
            Stop-Process -Id $w.ProcessId -Force -ErrorAction SilentlyContinue
        }
    }
}

# 2. Lemonade: the models out of the video memory, then the server.
if (Wants "Lemonade") {
    if (Get-Process -Name "LemonadeServer" -ErrorAction SilentlyContinue) {
        $llmBase = Get-EnvSetting "LLM_BASE_URL"
        if (-not $llmBase) {
            $llmBase = "http://localhost:13305/v1" # the backend's default (internal/llm/client.go)
        }
        Write-Line "Unloading the models and closing Lemonade ..."
        if (-not $DryRun) {
            if ($llmBase -match "^(https?://(localhost|127\.0\.0\.1):\d+)") {
                $root = $Matches[1] -replace "localhost", "127.0.0.1"
                try {
                    Invoke-RestMethod -Method Post -Uri "$root/api/v1/unload" -ContentType "application/json" -Body "{}" -TimeoutSec 60 | Out-Null
                } catch {
                    Write-Line "Unloading failed ($($_.Exception.Message)); closing Lemonade anyway."
                }
            }
            Invoke-Taskkill /IM LemonadeServer.exe
            if (-not (Wait-Gone "LemonadeServer" 10)) {
                Invoke-Taskkill /F /T /IM LemonadeServer.exe
            }
            # A llama-server left behind would keep the model in the video memory.
            if (-not (Wait-Gone "llama-server" 5)) {
                Invoke-Taskkill /F /IM llama-server.exe
            }
            if (-not (Wait-Gone "LemonadeServer" 5)) {
                $problems.Add("Lemonade is still running: close it from its icon in the tray.")
            }
        }
    } else {
        Write-Line "Lemonade does not run."
    }
}

# 3. The Flet client: after its button it closes itself; one that does not is ended.
if (Wants "Flet") {
    $flet = @(Get-FletProcess)
    if ($flet.Count -gt 0) {
        Write-Line "Waiting for the Flet client to close (pid $($flet[0].ProcessId)) ..."
        if (-not $DryRun) {
            $deadline = (Get-Date).AddSeconds(20)
            while (@(Get-FletProcess).Count -gt 0 -and (Get-Date) -lt $deadline) {
                Start-Sleep -Milliseconds 500
            }
            foreach ($p in @(Get-FletProcess)) {
                Write-Line "Ending the Flet client (pid $($p.ProcessId)) ..."
                Stop-Process -Id $p.ProcessId -Force -ErrorAction SilentlyContinue
            }
        }
    } else {
        Write-Line "The Flet client does not run."
    }
}

# 4. VS Code: like the X of its windows, never forced (it may ask about unsaved files).
if (Wants "Code") {
    if (Get-Process -Name "Code" -ErrorAction SilentlyContinue) {
        Write-Line "Closing VS Code ..."
        if (-not $DryRun) {
            Invoke-Taskkill /IM Code.exe
            if (-not (Wait-Gone "Code" 30)) {
                $problems.Add("VS Code is still open: it may be asking about unsaved files.")
            }
        }
    } else {
        Write-Line "VS Code does not run."
    }
}

# 5. Docker Desktop last: the containers come back by themselves when it starts again.
if (Wants "Docker") {
    if (Get-Process -Name "Docker Desktop" -ErrorAction SilentlyContinue) {
        Write-Line "Stopping Docker Desktop (the containers stop with it; up to 2 minutes) ..."
        if (-not $DryRun) {
            & docker desktop stop
            if ($LASTEXITCODE -ne 0) {
                $problems.Add("docker desktop stop failed (exit $LASTEXITCODE): quit Docker Desktop from its icon in the tray.")
            }
        }
    } else {
        Write-Line "Docker Desktop does not run."
    }
}

if ($problems.Count -gt 0) {
    Write-Host ""
    foreach ($problem in $problems) {
        Write-Host "PROBLEM: $problem" -ForegroundColor Yellow
    }
    Read-Host "Press Enter to close this window"
    exit 1
}
Write-Line $(if ($DryRun) { "Dry run done." } else { "All closed. The desktop shortcut ""Lili"" starts everything again." })
Start-Sleep -Seconds 3
