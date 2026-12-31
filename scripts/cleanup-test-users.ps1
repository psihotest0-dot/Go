<#
.SYNOPSIS
Lists, and with -Apply deletes, the throwaway users that live checks leave in the database.

.DESCRIPTION
The API creates a user the first time it sees an X-User-ID, so every check against
the running backend that uses a random UUID leaves a row in "users" behind (18 of
them on 2026-11-13, 4 more on 2026-11-19). To make them easy to find, a live check
uses ids from one reserved range:

    7e570000-0000-4000-8000-<12 hex digits>      ("7e57" reads "test")

for example 7e570000-0000-4000-8000-0000000000a1. This script touches exactly that
range and nothing else: the real user (123e4567-...) and the users of Telegram chats
are never matched.

Without -Apply it only lists the users and what they own. With -Apply it deletes
them, and with them everything that cascades from "users" (messages, memories,
traces, files, chunks...), in one transaction.

Migration 00018 makes a plain DELETE FROM users fail (the incident of 2026-10-30).
The transaction switches app.allow_user_delete on for itself only, after the range
and the guards below have been checked.

Guards (the transaction rolls back and nothing is deleted):
* a user of the range with a Telegram link is left alone and reported;
* a user of the range that still owns a file that is not deleted stops the run:
  its stored original on disk would be left behind. Delete the file first
  (DELETE /v1/files/{id}), then run the script again.

The folders of the assistant's own files of the range (FILES_DIR\<user-id>, or
Lili-files in the home folder when FILES_DIR is not set, as the backend decides)
are listed too, also those of users no longer in the database, and with -Apply
deleted after the users (2026-12-05: five empty ones were left by earlier checks).
Only a folder whose name is exactly an id of the range is touched, and only when
it holds files and at most the folders of files the backend makes in it;
a folder with anything else in it, or a link anywhere, is left alone and reported.
The folder of a user left alone for its Telegram link stays too.

No backup is taken: the users of this range are disposable by definition. Take one
(scripts\backup.ps1) before using -Apply on anything else.

.PARAMETER Service
docker compose service name of the database. Defaults to db.

.PARAMETER Apply
Delete the users. Without it the script only lists them.

.EXAMPLE
powershell -ExecutionPolicy Bypass -File scripts\cleanup-test-users.ps1

.EXAMPLE
powershell -ExecutionPolicy Bypass -File scripts\cleanup-test-users.ps1 -Apply
#>
[CmdletBinding()]
param(
    [string]$Service = "db",
    [switch]$Apply
)

$ErrorActionPreference = "Stop"

$repoRoot = Split-Path -Parent $PSScriptRoot
. (Join-Path $PSScriptRoot "lib\db-container.ps1")

# The reserved range. A literal, not a parameter: a mistyped value must not be able
# to widen the delete to real users.
$likePattern = "7e570000-0000-4000-8000-%"
# The same range as the name of a folder of the assistant's files: the whole name.
$folderPattern = '^7e570000-0000-4000-8000-[0-9a-f]{12}$'

# The folder of the assistant's own files: FILES_DIR (the environment, then .env), or
# Lili-files in the home folder, as internal/config.filesDir decides.
function Get-FilesDir {
    param([string]$RepoRoot)

    if ($env:FILES_DIR -and $env:FILES_DIR.Trim()) { return $env:FILES_DIR.Trim() }
    $envFile = Join-Path $RepoRoot ".env"
    if (Test-Path $envFile) {
        foreach ($line in Get-Content $envFile) {
            if ($line -match '^\s*FILES_DIR\s*=\s*(.*)$') {
                $dir = $matches[1].Trim().Trim('"').Trim("'")
                if ($dir) { return $dir }
            }
        }
    }
    return (Join-Path $HOME "Lili-files")
}

function Test-Link {
    param($Item)
    return ($Item.Attributes -band [IO.FileAttributes]::ReparsePoint) -ne 0
}

# The folder of the programs (userfiles.ProgramsDir), by its letters: this file has no Cyrillic in it.
$programsDir = -join [char[]](0x41F, 0x440, 0x43E, 0x433, 0x440, 0x430, 0x43C, 0x438)

# The folders with files alone: the previous versions, the attached documents and the documents that were made
# (userfiles.DocumentsDir, by its letters too).
$plainFolders = @('.previous', '.attached', (-join [char[]](0x414, 0x43E, 0x43A, 0x443, 0x43C, 0x435, 0x43D, 0x442, 0x438)))

# The folder of the old versions of a program (userfiles.OldVersionsDir), by its letters too.
$versionsDir = -join [char[]](0x441, 0x442, 0x430, 0x440, 0x438, 0x20, 0x432, 0x435, 0x440, 0x441, 0x438, 0x438)

# Test-PlainFiles: the folder holds only files, and none of them is a link.
function Test-PlainFiles {
    param([string]$Path)

    foreach ($inner in @(Get-ChildItem -LiteralPath $Path -Force)) {
        if ($inner.PSIsContainer -or (Test-Link $inner)) { return $false }
    }
    return $true
}

# Test-ProgramFolder: the folder of a program holds only files, and at most a folder of old versions with a
# folder of files for each.
function Test-ProgramFolder {
    param([string]$Path)

    foreach ($inner in @(Get-ChildItem -LiteralPath $Path -Force)) {
        if (Test-Link $inner) { return $false }
        if (-not $inner.PSIsContainer) { continue }
        if ($inner.Name -cne $versionsDir) { return $false }
        foreach ($version in @(Get-ChildItem -LiteralPath $inner.FullName -Force)) {
            if (-not $version.PSIsContainer -or (Test-Link $version) -or -not (Test-PlainFiles $version.FullName)) { return $false }
        }
    }
    return $true
}

# Test-FilesFolder: the folder holds only files, at most the $plainFolders with files and a folder
# of programs with a folder of files for each (internal/userfiles), and nothing in it is a link.
# Anything else: it is not deleted.
function Test-FilesFolder {
    param([IO.DirectoryInfo]$Dir)

    if (Test-Link $Dir) { return $false }
    foreach ($item in @(Get-ChildItem -LiteralPath $Dir.FullName -Force)) {
        if (Test-Link $item) { return $false }
        if ($item.PSIsContainer) {
            if ($item.Name -ceq $programsDir) {
                foreach ($program in @(Get-ChildItem -LiteralPath $item.FullName -Force)) {
                    if (-not $program.PSIsContainer -or (Test-Link $program) -or -not (Test-ProgramFolder $program.FullName)) { return $false }
                }
            } elseif (($plainFolders -cnotcontains $item.Name) -or -not (Test-PlainFiles $item.FullName)) {
                return $false
            }
        }
    }
    return $true
}

# Remove-FilesFolder deletes the files of a folder that passed Test-FilesFolder, then the
# folders themselves, one by one: nothing is removed recursively.
function Remove-FilesFolder {
    param([IO.DirectoryInfo]$Dir)

    $programs = Join-Path $Dir.FullName $programsDir
    $folders = @()
    if (Test-Path -LiteralPath $programs -PathType Container) {
        foreach ($program in @(Get-ChildItem -LiteralPath $programs -Force -Directory)) {
            $versions = Join-Path $program.FullName $versionsDir
            if (Test-Path -LiteralPath $versions -PathType Container) {
                $folders += @(Get-ChildItem -LiteralPath $versions -Force -Directory | ForEach-Object { $_.FullName })
                $folders += $versions
            }
            $folders += $program.FullName
        }
        $folders += $programs
    }
    foreach ($name in $plainFolders) {
        $plain = Join-Path $Dir.FullName $name
        if (Test-Path -LiteralPath $plain -PathType Container) { $folders += $plain }
    }
    foreach ($folder in $folders + $Dir.FullName) {
        Get-ChildItem -LiteralPath $folder -Force -File | ForEach-Object { Remove-Item -LiteralPath $_.FullName -Force -Confirm:$false }
        Remove-Item -LiteralPath $folder -Force -Confirm:$false
    }
}

$url = Get-DatabaseUrl -RepoRoot $repoRoot
$target = Get-DatabaseTarget -Url $url
Assert-SafeDatabaseName -Name $target.Name

Push-Location $repoRoot
try {
    # Every table that points at users(id) is counted, found from the catalog, so a
    # table added by a later migration is included without a change here.
    $listSql = @'
SELECT u.id::text,
       to_char(u.created_at AT TIME ZONE 'UTC', 'YYYY-MM-DD HH24:MI'),
       (SELECT COALESCE(sum((xpath('/row/c/text()', query_to_xml(
                 format('SELECT count(*) AS c FROM %s WHERE %I = %L', c.conrelid::regclass, a.attname, u.id),
                 false, true, '')))[1]::text::bigint), 0)
          FROM pg_constraint c
          JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
         WHERE c.confrelid = 'users'::regclass AND c.contype = 'f'),
       (SELECT count(*) FROM ingested_files f WHERE f.user_id = u.id AND f.deleted_at IS NULL),
       (SELECT count(*) FROM telegram_users t WHERE t.user_id = u.id)
  FROM users u
 WHERE u.id::text LIKE '7e570000-0000-4000-8000-%'
 ORDER BY u.created_at, u.id;
'@
    $rows = @(Invoke-DbSql -Service $Service -User $target.User -Database $target.Name -Sql $listSql)

    $liveFiles = 0
    $linkedIds = @{}
    if ($rows.Count -eq 0) {
        Write-Host "No test users (ids 7e570000-0000-4000-8000-...) in '$($target.Name)'."
    } else {
        Write-Host ("{0,-36}  {1,-16}  {2,6}  {3,10}  {4,8}" -f "id", "created (UTC)", "rows", "live files", "telegram")
        foreach ($row in $rows) {
            $id, $created, $owned, $files, $tg = $row -split '\|'
            Write-Host ("{0,-36}  {1,-16}  {2,6}  {3,10}  {4,8}" -f $id, $created, $owned, $files, $tg)
            $liveFiles += [int]$files
            if ([int]$tg -gt 0) { $linkedIds[$id] = $true }
        }
    }
    $linked = $linkedIds.Count
    Write-Host ""

    # The folders of the assistant's files of the range, also of users already gone.
    $filesDir = Get-FilesDir -RepoRoot $repoRoot
    $folders = @()
    if (Test-Path -LiteralPath $filesDir -PathType Container) {
        $folders = @(Get-ChildItem -LiteralPath $filesDir -Directory -Force | Where-Object { $_.Name -cmatch $folderPattern })
    }
    $deletable = @()
    foreach ($folder in $folders) {
        $items = @(Get-ChildItem -LiteralPath $folder.FullName -Force -Recurse -File -ErrorAction SilentlyContinue).Count
        if ($linkedIds.ContainsKey($folder.Name)) {
            Write-Host "folder $($folder.Name): $items file(s), its user has a Telegram link: left alone"
        } elseif (-not (Test-FilesFolder $folder)) {
            Write-Warning "folder $($folder.FullName) holds more than the files of the assistant (another folder or a link): left alone"
        } else {
            Write-Host "folder $($folder.Name): $items file(s)"
            $deletable += $folder
        }
    }
    if ($folders.Count -eq 0) {
        Write-Host "No folders of test users in the folder of the assistant's files."
    }
    Write-Host ""

    if (-not $Apply) {
        Write-Host "$($rows.Count) test user(s), $($deletable.Count) folder(s). Nothing was changed; run again with -Apply to delete them."
        return
    }

    if ($rows.Count -eq 0) {
        foreach ($folder in $deletable) { Remove-FilesFolder $folder }
        Write-Host "Deleted $($deletable.Count) folder(s) of test users."
        return
    }

    if ($liveFiles -gt 0) {
        throw "$liveFiles file(s) of the test users are not deleted yet; their stored originals would be left on disk. Delete them with DELETE /v1/files/{id} first. Nothing was changed."
    }
    if ($linked -gt 0) {
        Write-Warning "$linked user(s) are linked to a Telegram chat and are left alone."
    }

    $deleteSql = @'
BEGIN;
SET LOCAL app.allow_user_delete = 'on';
CREATE TEMP TABLE victims AS
  SELECT u.id FROM users u
   WHERE u.id::text LIKE '7e570000-0000-4000-8000-%'
     AND NOT EXISTS (SELECT 1 FROM telegram_users t WHERE t.user_id = u.id);
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM ingested_files f WHERE f.user_id IN (SELECT id FROM victims) AND f.deleted_at IS NULL) THEN
    RAISE EXCEPTION 'a test user still owns a file that is not deleted';
  END IF;
  IF EXISTS (SELECT 1 FROM victims WHERE id::text NOT LIKE '7e570000-0000-4000-8000-%') THEN
    RAISE EXCEPTION 'a user outside the test range is among the victims';
  END IF;
END $$;
WITH d AS (DELETE FROM users WHERE id IN (SELECT id FROM victims) RETURNING 1)
SELECT 'deleted|' || count(*) FROM d;
COMMIT;
SELECT 'left|' || count(*) FROM users;
'@
    $out = @(Invoke-DbSql -Service $Service -User $target.User -Database $target.Name -Sql $deleteSql)
    $deleted = ($out | Where-Object { $_ -like 'deleted|*' } | Select-Object -First 1) -replace '^deleted\|', ''
    $left = ($out | Where-Object { $_ -like 'left|*' } | Select-Object -First 1) -replace '^left\|', ''
    Write-Host "Deleted $deleted test user(s) and what cascaded from them; $left user(s) are left in '$($target.Name)'."
    # The folders only after the users: a failed delete above leaves both as they were.
    foreach ($folder in $deletable) { Remove-FilesFolder $folder }
    Write-Host "Deleted $($deletable.Count) folder(s) of test users."
} finally {
    Pop-Location
}
