<#
.SYNOPSIS
Starts everything for working with Lili in one click: Docker Desktop (if it is closed), Lemonade
with the chat model loaded, the backend, VS Code on this repository and the Flet client.

.DESCRIPTION
Behind the desktop shortcut "Lili" (scripts\install-lili-shortcut.ps1). Each part is started only
if it does not run already, so a second click does not start a second backend or client:
- Docker Desktop, when PostgreSQL does not answer on its port and Docker Desktop is not running;
- Lemonade (LemonadeServer.exe --silent), when LLM_BASE_URL in .env (default: the backend's
  localhost:13305) is a local Lemonade that does not answer; then the model named by LLM_MODEL in
  .env is loaded through POST /api/v1/load unless it is loaded already;
- the backend through scripts\run-backend.ps1, in its own minimized window "Lili backend", when
  nothing listens on the backend's port (run-backend.ps1 waits for PostgreSQL itself);
- VS Code on the repository folder (an open VS Code window is reused by VS Code itself);
- the Flet client (its venv\Scripts\pythonw.exe main.py) after /healthz answers, when no Python
  runs its main.py yet.
The Flet folder is a sibling of this repository by default (..\Flet); -FletDir changes it.
The window closes by itself when all is well and stays open on a problem.

.EXAMPLE
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\start-lili.ps1
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\start-lili.ps1 -NoCode -NoFlet
#>
[CmdletBinding()]
param(
    [string]$ListenPort = "8080",
    [string]$DatabasePort = "5432",
    [string]$FletDir = "",
    [switch]$NoCode,
    [switch]$NoFlet
)

$ErrorActionPreference = "Stop"
$repoRoot = Split-Path -Parent $PSScriptRoot
if (-not $FletDir) {
    $FletDir = Join-Path (Split-Path -Parent $repoRoot) "Flet"
}
$Host.UI.RawUI.WindowTitle = "Lili start"
$problems = New-Object System.Collections.Generic.List[string]

function Write-Line([string]$text) {
    Write-Host ("{0:HH:mm:ss}  {1}" -f (Get-Date), $text)
}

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

function Test-Healthy {
    try {
        $reply = Invoke-WebRequest -Uri "http://127.0.0.1:$ListenPort/healthz" -UseBasicParsing -TimeoutSec 3
        return $reply.StatusCode -eq 200
    } catch {
        return $false
    }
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

function Get-LemonadeHealth([string]$root) {
    try {
        return Invoke-RestMethod -Uri "$root/api/v1/health" -TimeoutSec 3
    } catch {
        return $null
    }
}

function Find-Program([string[]]$candidates) {
    foreach ($candidate in $candidates) {
        if ($candidate -and (Test-Path $candidate)) {
            return $candidate
        }
    }
    return $null
}

# 1. Docker Desktop: needed for PostgreSQL, the embedder and the rest of the containers.
if (-not (Test-Port $DatabasePort)) {
    if (Get-Process -Name "Docker Desktop" -ErrorAction SilentlyContinue) {
        Write-Line "Docker Desktop runs, PostgreSQL is not up yet: the backend will wait for it."
    } else {
        $docker = Find-Program @(
            (Join-Path $env:LOCALAPPDATA "Programs\DockerDesktop\Docker Desktop.exe"),
            (Join-Path $env:ProgramFiles "Docker\Docker\Docker Desktop.exe"))
        if ($docker) {
            Write-Line "Starting Docker Desktop ..."
            Start-Process -FilePath $docker
        } else {
            $problems.Add("PostgreSQL does not answer on port $DatabasePort and Docker Desktop was not found: start it by hand.")
        }
    }
}

# 2. Lemonade (the local model server): started here if it does not answer; the model is loaded
#    in step 5, while the backend builds.
$lemonadeRoot = ""
$llmBase = Get-EnvSetting "LLM_BASE_URL"
if (-not $llmBase) {
    $llmBase = "http://localhost:13305/v1" # the backend's default (internal/llm/client.go)
}
if ($llmBase -match "^(https?://(localhost|127\.0\.0\.1):\d+)") {
    $lemonadeRoot = $Matches[1] -replace "localhost", "127.0.0.1"
    if (Get-LemonadeHealth $lemonadeRoot) {
        Write-Line "Lemonade runs already."
    } else {
        $lemonade = Find-Program @(
            (Join-Path $env:LOCALAPPDATA "lemonade_server\bin\LemonadeServer.exe"),
            (Join-Path $env:ProgramFiles "Lemonade Server\bin\LemonadeServer.exe"))
        if ($lemonade) {
            Write-Line "Starting Lemonade ..."
            Start-Process -FilePath $lemonade -ArgumentList @("--silent") -WorkingDirectory (Split-Path -Parent $lemonade)
        } else {
            $problems.Add("Lemonade does not answer at $lemonadeRoot and LemonadeServer.exe was not found: start it by hand.")
            $lemonadeRoot = ""
        }
    }
} else {
    Write-Line "LLM_BASE_URL is not a local Lemonade: no model to load here."
}

# 3. The backend. The window "Lili backend" from the Startup folder may run already without the
#    port: it waits for PostgreSQL or builds. A second one next to it could not take the port and
#    started again and again (2026-12-14), so a window that runs is enough.
$backendWindow = Get-CimInstance Win32_Process -Filter "Name = 'powershell.exe' OR Name = 'pwsh.exe'" -ErrorAction SilentlyContinue |
    Where-Object { $_.ProcessId -ne $PID -and $_.CommandLine -match '-File\s+"?[^"]*\\scripts\\run-backend\.ps1' } |
    Select-Object -First 1
if (Get-NetTCPConnection -LocalPort ([int]$ListenPort) -State Listen -ErrorAction SilentlyContinue) {
    Write-Line "The backend runs already (port $ListenPort)."
} elseif ($backendWindow) {
    Write-Line "The window ""Lili backend"" runs already (pid $($backendWindow.ProcessId)): it is waiting for PostgreSQL or building."
} else {
    Write-Line "Starting the backend (window ""Lili backend"", minimized) ..."
    Start-Process powershell -WindowStyle Minimized -WorkingDirectory $repoRoot -ArgumentList @(
        "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", (Join-Path $PSScriptRoot "run-backend.ps1"),
        "-ListenPort", $ListenPort, "-DatabasePort", $DatabasePort)
}

# 4. VS Code: it does not need the backend, so it goes now.
if (-not $NoCode) {
    $codeCmd = Get-Command code -ErrorAction SilentlyContinue
    $codeExe = Find-Program @(
        $(if ($codeCmd) { Join-Path (Split-Path -Parent (Split-Path -Parent $codeCmd.Source)) "Code.exe" }),
        (Join-Path $env:LOCALAPPDATA "Programs\Microsoft VS Code\Code.exe"),
        (Join-Path $env:ProgramFiles "Microsoft VS Code\Code.exe"))
    if ($codeExe) {
        Write-Line "Opening VS Code on $repoRoot ..."
        Start-Process -FilePath $codeExe -ArgumentList @("`"$repoRoot`"")
    } else {
        $problems.Add("VS Code was not found.")
    }
}

# 5. The chat model: loaded now, so the first message does not wait for it. Only its name is sent,
#    so Lemonade uses the options saved for it (context size, llama-server arguments).
if ($lemonadeRoot) {
    $model = Get-EnvSetting "LLM_MODEL"
    $health = $null
    $deadline = (Get-Date).AddSeconds(90)
    while (-not $health -and (Get-Date) -lt $deadline) {
        $health = Get-LemonadeHealth $lemonadeRoot
        if (-not $health) {
            Start-Sleep -Seconds 2
        }
    }
    if (-not $health) {
        $problems.Add("Lemonade does not answer at $lemonadeRoot after 90 s: the model was not loaded.")
    } elseif (-not $model) {
        $problems.Add("LLM_MODEL is not set in .env, so there is no model to load (the backend would take the first one Lemonade lists).")
    } elseif (@($health.all_models_loaded | Where-Object { $_.model_name -eq $model -and $_.loaded }).Count -gt 0) {
        Write-Line "The chat model $model is loaded already."
    } else {
        Write-Line "Loading the chat model $model into Lemonade (up to 5 minutes) ..."
        try {
            $body = @{ model_name = $model } | ConvertTo-Json -Compress
            Invoke-RestMethod -Method Post -Uri "$lemonadeRoot/api/v1/load" -ContentType "application/json" -Body $body -TimeoutSec 300 | Out-Null
            Write-Line "The chat model is loaded."
        } catch {
            $problems.Add("Loading $model into Lemonade failed: $($_.Exception.Message)")
        }
    }
}

# 6. Wait for the backend (the build and Docker after a cold start take a while).
Write-Line "Waiting for the backend to answer /healthz (up to 5 minutes) ..."
$deadline = (Get-Date).AddMinutes(5)
$healthy = Test-Healthy
while (-not $healthy -and (Get-Date) -lt $deadline) {
    Start-Sleep -Seconds 3
    $healthy = Test-Healthy
}
if ($healthy) {
    Write-Line "The backend answers."
} else {
    $problems.Add("The backend does not answer /healthz after 5 minutes: look at the window ""Lili backend"" and backend.log.")
}

# 7. The Flet client (it shows its own banner while the backend is away, so it starts anyway).
if (-not $NoFlet) {
    $fletMain = Join-Path $FletDir "main.py"
    $fletPython = Join-Path $FletDir "venv\Scripts\pythonw.exe"
    $running = Get-CimInstance Win32_Process -Filter "Name = 'python.exe' OR Name = 'pythonw.exe'" -ErrorAction SilentlyContinue |
        Where-Object { $_.CommandLine -and $_.CommandLine -like "*main.py*" -and (
            $_.ExecutablePath -like "$FletDir\*" -or $_.CommandLine -like "*$FletDir\main.py*") }
    if ($running) {
        Write-Line "The Flet client runs already (pid $(@($running)[0].ProcessId))."
    } elseif (-not (Test-Path $fletMain)) {
        $problems.Add("There is no Flet client at $FletDir (main.py is missing); -FletDir names another folder.")
    } elseif (-not (Test-Path $fletPython)) {
        $problems.Add("The Flet client has no venv at $FletDir\venv: make it as its README says (python -m venv venv, then pip install -r requirements-lock.txt).")
    } else {
        Write-Line "Starting the Flet client ..."
        Start-Process -FilePath $fletPython -ArgumentList @("main.py") -WorkingDirectory $FletDir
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
Write-Line "All started."
Start-Sleep -Seconds 3
