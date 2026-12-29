param(
    [Parameter(Mandatory=$true)][string]$RepoRoot,
    [Parameter(Mandatory=$true)][string]$DestDir,
    [Parameter(Mandatory=$true)][string]$LinkPath
)
$ErrorActionPreference = 'Stop'
New-Item -ItemType Directory -Force -Path $DestDir | Out-Null
$bundled = Join-Path $RepoRoot 'build/.cache/fonts'

# Copy a bundled font with the family name replaced in place, keeping every table the same size.
$src = Join-Path $bundled 'source-sans-3/SourceSans3-Regular.ttf'
$bytes = [System.IO.File]::ReadAllBytes($src)
$old = [System.Text.Encoding]::BigEndianUnicode.GetBytes('Source Sans 3')
$new = [System.Text.Encoding]::BigEndianUnicode.GetBytes('Zephyr Sans 3')
$out = New-Object System.Collections.Generic.List[byte]
$replaced = 0
$i = 0
while ($i -lt $bytes.Length) {
    if ($i + $old.Length -le $bytes.Length) {
        $match = $true
        for ($j = 0; $j -lt $old.Length; $j++) {
            if ($bytes[$i + $j] -ne $old[$j]) { $match = $false; break }
        }
        if ($match) {
            $out.AddRange($new)
            $i += $old.Length
            $replaced++
            continue
        }
    }
    $out.Add($bytes[$i])
    $i++
}
if ($replaced -eq 0) { throw 'no family name occurrences found' }
[System.IO.File]::WriteAllBytes((Join-Path $DestDir 'ZephyrSans3-Regular.ttf'), $out.ToArray())

# Duplicate the bundled Lato family to exercise collision precedence.
Copy-Item -LiteralPath (Join-Path $bundled 'lato/Lato-Regular.ttf') -Destination (Join-Path $DestDir 'Lato-Regular.ttf') -Force

New-Item -ItemType SymbolicLink -Path $LinkPath -Target $DestDir | Out-Null
Write-Output "custom fonts prepared: $DestDir (renamed occurrences: $replaced), symlink: $LinkPath"
