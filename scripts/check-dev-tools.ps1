#Requires -Version 7
<#
.SYNOPSIS
  Verifies the local development toolchain. Installs nothing.

.DESCRIPTION
  Checks Go 1.27.x, Node 26.x and Typst 0.15.1 (exact). When the files exist it
  also checks the pnpm version pinned by "packageManager" in frontend/package.json
  and the SHA-256 of every file listed in build/fonts.lock (each line starts with
  "<hash>  <path relative to build/.cache/fonts>"; download columns follow). Checks whose input files do
  not exist yet are reported as skipped. Exits 1 if any check fails.
#>
$ErrorActionPreference = 'Stop'

$repoRoot = Split-Path -Parent $PSScriptRoot
$packageJson = Join-Path $repoRoot 'frontend/package.json'
$fontLock = Join-Path $repoRoot 'build/fonts.lock'
$fontDir = Join-Path $repoRoot 'build/.cache/fonts'
$fontFetchCommand = 'build/fetch.sh fonts build/.cache/fonts'

$script:failed = 0

function Write-Result([string]$Status, [string]$Name, [string]$Detail) {
    Write-Host ('{0,-5} {1}: {2}' -f $Status, $Name, $Detail)
    if ($Status -eq 'FAIL') { $script:failed++ }
}

function Get-ToolVersion([string]$Command, [string[]]$VersionArgs, [string]$Pattern) {
    if (-not (Get-Command $Command -ErrorAction SilentlyContinue)) { return $null }
    try {
        $output = (& $Command @VersionArgs 2>&1 | Out-String)
        if ($LASTEXITCODE -ne 0) { return '' }
    } catch {
        return ''
    }
    if ($output -match $Pattern) { return $Matches[1] }
    return ''
}

function Test-Tool([string]$Name, [string]$Command, [string[]]$VersionArgs, [string]$Pattern, [string]$Expected, [scriptblock]$Matches_) {
    $found = Get-ToolVersion $Command $VersionArgs $Pattern
    if ($null -eq $found) {
        Write-Result 'FAIL' $Name "'$Command' not found on PATH (need $Expected)"
    } elseif ($found -eq '') {
        Write-Result 'FAIL' $Name "could not read a version from '$Command' (need $Expected)"
    } elseif (& $Matches_ $found) {
        Write-Result 'OK' $Name $found
    } else {
        Write-Result 'FAIL' $Name "found $found, need $Expected"
    }
}

Test-Tool 'go' 'go' @('version') 'go(\d+\.\d+(?:\.\d+)?)(?=\s)' '1.27.x' { param($v) $v -match '^1\.27(\.|$)' }
Test-Tool 'node' 'node' @('--version') 'v(\d+\.\d+\.\d+)(?=\s|$)' '26.x' { param($v) $v -match '^26\.' }
Test-Tool 'typst' 'typst' @('--version') 'typst (\d+\.\d+\.\d+)(?=\s|$)' '0.15.1' { param($v) $v -eq '0.15.1' }

# pnpm: compare against the version pinned by packageManager.
if (-not (Test-Path -LiteralPath $packageJson -PathType Leaf)) {
    Write-Result 'SKIP' 'pnpm' 'frontend/package.json does not exist yet'
} else {
    $pinned = $null
    $jsonOk = $true
    try {
        $pinned = (Get-Content -LiteralPath $packageJson -Raw | ConvertFrom-Json).packageManager
    } catch {
        $jsonOk = $false
        Write-Result 'FAIL' 'pnpm' 'frontend/package.json is not valid JSON'
    }
    if ($jsonOk) {
        if ($pinned -notmatch '^pnpm@(\d+\.\d+\.\d+)(?:\+|$)') {
            Write-Result 'FAIL' 'pnpm' "frontend/package.json packageManager is '$pinned', expected 'pnpm@<version>'"
        } else {
            $want = $Matches[1]
            Test-Tool 'pnpm' 'pnpm' @('--version') '(?m)^\s*(\d+\.\d+\.\d+)\s*$' $want { param($v) $v -eq $want }
        }
    }
}

# Fonts: compare each locked file against its SHA-256.
if (-not (Test-Path -LiteralPath $fontLock -PathType Leaf)) {
    Write-Result 'SKIP' 'fonts' 'build/fonts.lock does not exist yet'
} else {
    $entries = @(Get-Content -LiteralPath $fontLock | ForEach-Object { $_.Trim() } | Where-Object { $_ -ne '' -and -not $_.StartsWith('#') })
    $bad = 0
    if ($entries.Count -eq 0) {
        Write-Result 'FAIL' 'fonts' 'build/fonts.lock lists no fonts'
        $bad++
    }
    foreach ($line in $entries) {
        if ($line -notmatch '^([0-9a-fA-F]{64})\s+(\S+)') {
            Write-Result 'FAIL' 'fonts' "unreadable line in build/fonts.lock: $line"
            $bad++
            continue
        }
        $hash = $Matches[1].ToLowerInvariant()
        $relative = $Matches[2]
        $path = Join-Path $fontDir $relative
        if (-not (Test-Path -LiteralPath $path -PathType Leaf)) {
            Write-Result 'FAIL' "font $relative" 'missing'
            $bad++
        } elseif ((Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash.ToLowerInvariant() -ne $hash) {
            Write-Result 'FAIL' "font $relative" 'SHA-256 does not match build/fonts.lock'
            $bad++
        }
    }
    if ($bad -gt 0) {
        Write-Host "      Fetch the fonts with: $fontFetchCommand"
    } else {
        Write-Result 'OK' 'fonts' "$($entries.Count) files match build/fonts.lock"
    }
}

if ($script:failed -gt 0) {
    Write-Host "$script:failed check(s) failed."
    exit 1
}
Write-Host 'All required checks passed.'
exit 0
