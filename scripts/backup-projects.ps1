<#
.SYNOPSIS
Keeps dated copies of other projects on this computer: their folders and their SQLite databases.

.DESCRIPTION
Called by scripts/backup.ps1 with BACKUP_PROJECTS and BACKUP_SQLITE of .env. Some projects are in no
repository on the internet, so a lost disk or a wrong delete would take the only copy of their code.

* Every project is a zip of its own in <BackupDir>\projects: <name>_<date>_<time>_<fingerprint>.zip.
  The fingerprint is of the names and the contents of the files. When it is the one of the newest
  copy, nothing has changed and no new copy is made.
* What a build makes again is left out: bin, obj, virtual environments and caches anywhere, and
  -SkipPaths under the root of the project (finished programs and installers, downloaded data).
* -ToolDirs are big things from other makers that no script downloads again (engines, Inno Setup).
  They go in a series of their own, <name>-tools, so a change in the code does not copy them again.
* A database is copied by SQLite itself, inside the container that uses it: the file alone, without
  its -wal, is not the whole database. The container needs python and a writable folder of the database.
  The copy is checked (PRAGMA quick_check) and is the series <container>-db.
* A zip is written as *.zip.part, read back and compared file by file; only then it gets its name.
* A project that cannot be copied is a warning. The others go on and its earlier copies stay.

The copies hold everything in the folder, a .env with keys too: keep <BackupDir> private.

To give a project back: unpack the newest <name> zip, and the newest <name>-tools zip over it.

.PARAMETER BackupDir
The folder of the dumps; the copies go to <BackupDir>\projects.

.PARAMETER Projects
The folders of the projects, more of them with a semicolon: C:/One;C:/Two

.PARAMETER Sqlite
The databases, container:/path/in/the/container.db, more of them with a semicolon.

.PARAMETER Keep
How many copies of each series to keep, oldest removed first. Defaults to 14. 0 disables pruning.
#>
[CmdletBinding()]
param(
    [Parameter(Mandatory = $true)][string]$BackupDir,
    [string]$Projects = "",
    [string]$Sqlite = "",
    [int]$Keep = 14,
    [string[]]$SkipNames = @("bin", "obj", ".vs", ".idea", "TestResults", "node_modules", "venv", ".venv",
        "__pycache__", ".mypy_cache", ".pytest_cache", ".ruff_cache"),
    [string[]]$SkipPaths = @("app", "var", "installer\out", "installer\local"),
    [string[]]$ToolDirs = @("engines", "installer\inno")
)

$ErrorActionPreference = "Stop"
Add-Type -AssemblyName System.IO.Compression, System.IO.Compression.FileSystem

$target = Join-Path $BackupDir "projects"
$sha = [Security.Cryptography.SHA256]::Create()

function Split-List([string]$Text) {
    $Text -split ";" | ForEach-Object { $_.Trim() } | Where-Object { $_ }
}

function ConvertTo-Hex([byte[]]$Bytes) {
    [BitConverter]::ToString($Bytes).Replace("-", "").ToLowerInvariant()
}

# The files under $From of $Root, as paths relative to $Root. Links are not followed. Inside .git
# nothing is left out by its name: a branch may be called "bin".
function Get-RelativeFiles([string]$Root, [string]$From, [string[]]$Names, [string[]]$Paths) {
    $pending = New-Object 'System.Collections.Generic.Stack[string]'
    $pending.Push($From)
    while ($pending.Count) {
        $folder = $pending.Pop()
        foreach ($item in [IO.DirectoryInfo]::new([IO.Path]::Combine($Root, $folder)).GetFileSystemInfos()) {
            if ($item.Attributes -band [IO.FileAttributes]::ReparsePoint) { continue }
            $path = [IO.Path]::Combine($folder, $item.Name)
            if ($item -isnot [IO.DirectoryInfo]) {
                $path
            } elseif ($Paths -notcontains $path -and ($Names -notcontains $item.Name -or $path -like ".git\*")) {
                $pending.Push($path)
            }
        }
    }
}

# One short name for a set of files: "path<tab>sha256" of each, in one fixed order, hashed again.
function Get-Fingerprint([string[]]$Lines) {
    [Array]::Sort($Lines, [StringComparer]::Ordinal)
    $all = [Text.Encoding]::UTF8.GetBytes($Lines -join "`n")
    (ConvertTo-Hex $sha.ComputeHash($all)).Substring(0, 12)
}

function Get-StreamLine([string]$Name, [IO.Stream]$Stream) {
    try { "{0}`t{1}" -f $Name, (ConvertTo-Hex $sha.ComputeHash($Stream)) } finally { $Stream.Dispose() }
}

# The copies of one series, the newest first: the name has the time.
function Get-Copies([string]$Name) {
    $pattern = '^' + [regex]::Escape($Name) + '_\d{8}_\d{6}_[0-9a-f]{12}\.zip$'
    Get-ChildItem -LiteralPath $target -File | Where-Object { $_.Name -match $pattern } | Sort-Object Name -Descending
}

function Save-Series([string]$Name, [string]$Root, [string[]]$Files) {
    if (-not $Files) {
        Write-Warning "$Name has no files to copy; no copy was made, the earlier ones stay."
        return
    }
    $lines = foreach ($file in $Files) {
        $stream = [IO.File]::Open([IO.Path]::Combine($Root, $file), "Open", "Read", "ReadWrite, Delete")
        Get-StreamLine $file.Replace("\", "/") $stream
    }
    $fingerprint = Get-Fingerprint $lines
    $newest = Get-Copies $Name | Select-Object -First 1
    if ($newest -and $newest.BaseName.EndsWith("_$fingerprint")) {
        Write-Host "$Name has not changed since $($newest.Name)."
        return
    }

    $copy = Join-Path $target ("{0}_{1}_{2}.zip" -f $Name, (Get-Date -Format "yyyyMMdd_HHmmss"), $fingerprint)
    $part = "$copy.part"
    try {
        $zip = [IO.Compression.ZipFile]::Open($part, "Create", [Text.Encoding]::UTF8)
        try {
            foreach ($file in $Files) {
                [void][IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip, [IO.Path]::Combine($Root, $file), $file.Replace("\", "/"))
            }
        } finally { $zip.Dispose() }

        # What was written is what is checked: a file changed meanwhile, or a disk that lies, shows here.
        $zip = [IO.Compression.ZipFile]::Open($part, "Read", [Text.Encoding]::UTF8)
        try {
            $written = foreach ($entry in $zip.Entries) { Get-StreamLine $entry.FullName $entry.Open() }
        } finally { $zip.Dispose() }
        if ((Get-Fingerprint $written) -ne $fingerprint) {
            throw "the zip does not hold what was read before it (a file was changed meanwhile?)"
        }
        Move-Item -LiteralPath $part -Destination $copy
    } finally {
        Remove-Item -LiteralPath $part -Force -ErrorAction SilentlyContinue
    }
    Write-Host ("{0}: {1} files, {2} bytes in {3}" -f $Name, $Files.Count, (Get-Item -LiteralPath $copy).Length, $copy)

    if ($Keep -gt 0) {
        Get-Copies $Name | Select-Object -Skip $Keep | ForEach-Object {
            Write-Host "Pruning an old copy: $($_.Name)"
            Remove-Item -LiteralPath $_.FullName -Force
        }
    }
}

function Save-Project([string]$Folder) {
    if (-not (Test-Path -LiteralPath $Folder -PathType Container)) {
        throw "there is no such folder"
    }
    $root = (Get-Item -LiteralPath $Folder -Force).FullName.TrimEnd("\")
    $name = Split-Path -Leaf $root
    $left = $SkipPaths | Where-Object { Test-Path -LiteralPath (Join-Path $root $_) }
    if ($left) { Write-Host "$name without: $($left -join ', ')" }
    Save-Series $name $root @(Get-RelativeFiles $root "" $SkipNames ($SkipPaths + $ToolDirs))

    $tools = foreach ($dir in $ToolDirs) {
        if (Test-Path -LiteralPath (Join-Path $root $dir) -PathType Container) {
            Get-RelativeFiles $root $dir @("__pycache__") @()
        }
    }
    if ($tools) { Save-Series "$name-tools" $root @($tools) }
}

# No double quotes in it: Windows PowerShell drops them on the way to a program.
$sqliteCopy = "import hashlib,sqlite3,sys; " +
    "s=sqlite3.connect('file:'+sys.argv[1]+'?mode=ro',uri=True); d=sqlite3.connect(sys.argv[2]); s.backup(d); " +
    "d.execute('pragma journal_mode=delete'); r=d.execute('pragma quick_check').fetchone()[0]; d.close(); s.close(); " +
    "sys.exit('quick_check: '+r) if r!='ok' else print(hashlib.sha256(open(sys.argv[2],'rb').read()).hexdigest())"

function Save-Sqlite([string]$Entry) {
    if ($Entry -notmatch '^([^:/\\]+):(/.+)$') {
        throw "it is not container:/path/in/the/container.db"
    }
    $container, $database = $matches[1], $matches[2]
    $running = & docker inspect -f '{{.State.Running}}' $container
    if ($LASTEXITCODE -ne 0 -or "$running".Trim() -ne "true") {
        throw "the container $container does not run"
    }

    $inside = "$database.backup-copy"
    $folder = Join-Path $target (".tmp-" + [guid]::NewGuid().ToString("N"))
    $file = Split-Path -Leaf $database
    New-Item -ItemType Directory -Path $folder | Out-Null
    try {
        & docker exec $container rm -f $inside "$inside-journal"
        $hash = & docker exec $container python -c $sqliteCopy $database $inside
        if ($LASTEXITCODE -ne 0) { throw "SQLite could not copy the database" }
        & docker cp -q "${container}:$inside" (Join-Path $folder $file)
        if ($LASTEXITCODE -ne 0) { throw "docker cp failed with exit code $LASTEXITCODE" }
        if ((Get-FileHash -LiteralPath (Join-Path $folder $file) -Algorithm SHA256).Hash -ne "$hash".Trim()) {
            throw "the file that came out of the container is not the one SQLite wrote"
        }
        Save-Series "$container-db" $folder @($file)
    } finally {
        & docker exec $container rm -f $inside "$inside-journal"
        Remove-Item -LiteralPath $folder -Recurse -Force -ErrorAction SilentlyContinue
    }
}

$folders = @(Split-List $Projects)
$databases = @(Split-List $Sqlite)
if (-not $folders -and -not $databases) {
    return
}

New-Item -ItemType Directory -Force -Path $target | Out-Null
# What a run that was cut short left behind.
Get-ChildItem -LiteralPath $target -Force |
    Where-Object { ($_.Name -like "*.zip.part" -or $_.Name -like ".tmp-*") -and $_.LastWriteTime -lt (Get-Date).AddDays(-1) } |
    Remove-Item -Recurse -Force -ErrorAction SilentlyContinue

foreach ($folder in $folders) {
    try { Save-Project $folder } catch { Write-Warning "$folder was not copied: $($_.Exception.Message)" }
}
foreach ($entry in $databases) {
    try { Save-Sqlite $entry } catch { Write-Warning "$entry was not copied: $($_.Exception.Message)" }
}
