<#
.SYNOPSIS
Sends Ctrl+C to the console of a process, as if it was pressed in its window.

.DESCRIPTION
A graceful stop of the backend from outside its window: main.go stops on os.Interrupt
("shutting down server gracefully..." in backend.log), which on Windows is Ctrl+C. The event goes
to every process of that console, so a `go run` or run-backend.ps1 around main.exe stops too.
Run it in its OWN powershell process (restart-backend.ps1 does): it leaves its console to attach
to the other one. Exit code 0 = sent, 2 = the console could not be attached, 3 = not sent.

.EXAMPLE
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\send-ctrl-c.ps1 -ProcessId 1234
#>
param([Parameter(Mandatory = $true)][int]$ProcessId)

Add-Type -Namespace LiliBackend -Name Console -MemberDefinition @'
[DllImport("kernel32.dll", SetLastError = true)] public static extern bool FreeConsole();
[DllImport("kernel32.dll", SetLastError = true)] public static extern bool AttachConsole(uint pid);
[DllImport("kernel32.dll", SetLastError = true)] public static extern bool SetConsoleCtrlHandler(System.IntPtr handler, bool add);
[DllImport("kernel32.dll", SetLastError = true)] public static extern bool GenerateConsoleCtrlEvent(uint ev, uint group);
'@

[LiliBackend.Console]::FreeConsole() | Out-Null
if (-not [LiliBackend.Console]::AttachConsole([uint32]$ProcessId)) { exit 2 }
[LiliBackend.Console]::SetConsoleCtrlHandler([IntPtr]::Zero, $true) | Out-Null # this process ignores it
$sent = [LiliBackend.Console]::GenerateConsoleCtrlEvent(0, 0)                   # CTRL_C_EVENT, the whole console
Start-Sleep -Milliseconds 500
[LiliBackend.Console]::FreeConsole() | Out-Null
if ($sent) { exit 0 } else { exit 3 }
