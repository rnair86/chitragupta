param(
    [Parameter(Mandatory=$true)][string]$RepoRoot,
    [Parameter(Mandatory=$true)][string]$RunDir,
    [Parameter(Mandatory=$true)][string]$Binary,
    [Parameter(Mandatory=$true)][string]$BundledFonts,
    [Parameter(Mandatory=$true)][string]$CustomFonts,
    [Parameter(Mandatory=$true)][int]$Port,
    [Parameter(Mandatory=$true)][ValidateSet('bundled','custom')][string]$Mode
)
$ErrorActionPreference = 'Stop'
New-Item -ItemType Directory -Force -Path $RunDir | Out-Null
$rawDir = Join-Path $env:TEMP ('chit117-raw-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Force -Path $rawDir | Out-Null
$script:RawDir = $rawDir
$script:BaseUrl = "http://127.0.0.1:$Port"
$script:Summary = New-Object System.Collections.Generic.List[string]

function Log([string]$text) {
    $script:Summary.Add($text)
    Write-Output $text
}

function Assert-True([bool]$condition, [string]$message) {
    if (-not $condition) { throw "ASSERTION FAILED: $message" }
    Log "ASSERT OK: $message"
}

function Invoke-Api {
    param(
        [string]$Name,
        [string]$Method = 'GET',
        [string]$Path,
        [string]$Body = $null,
        [string]$CookieJar = $null,
        [string]$WriteCookieJar = $null,
        [hashtable]$Headers = @{}
    )
    $bodyFile = Join-Path $script:RawDir "$Name.body"
    $headerFile = Join-Path $script:RawDir "$Name.headers"
    $curlArgs = @('-sS', '-X', $Method, '-D', $headerFile, '-o', $bodyFile, '-w', '%{http_code}')
    if ($CookieJar) { $curlArgs += @('-b', $CookieJar) }
    if ($WriteCookieJar) { $curlArgs += @('-c', $WriteCookieJar) }
    if ($Body -ne $null) { $curlArgs += @('-H', 'Content-Type: application/json', '--data-binary', $Body) }
    if ($Method -ne 'GET') { $curlArgs += @('-H', "Origin: $script:BaseUrl") }
    foreach ($key in $Headers.Keys) { $curlArgs += @('-H', "${key}: $($Headers[$key])") }
    $curlArgs += "$script:BaseUrl$Path"
    $status = (& curl.exe @curlArgs | Out-String).Trim()
    $content = ''
    if (Test-Path -LiteralPath $bodyFile) {
        $content = (Get-Content -Raw -LiteralPath $bodyFile)
        if ($null -eq $content) { $content = '' }
    }
    $cacheControl = ''
    if (Test-Path -LiteralPath $headerFile) {
        $match = Select-String -Path $headerFile -Pattern '^Cache-Control:\s*(.+)$' | Select-Object -First 1
        if ($match) { $cacheControl = $match.Matches[0].Groups[1].Value.Trim() }
    }
    return [pscustomobject]@{ Status = [int]$status; Body = $content.Trim(); CacheControl = $cacheControl }
}

function Assert-ApiError($resp, [int]$status, [string]$code, [string]$field = '') {
    Assert-True ($resp.Status -eq $status) "expected status $status, got $($resp.Status)"
    $parsed = $resp.Body | ConvertFrom-Json
    Assert-True ($parsed.code -eq $code) "expected error code ${code}, got $($parsed.code)"
    if ($field) {
        $got = if ($parsed.details -and $parsed.details.Count -gt 0) { $parsed.details[0].field } else { '' }
        Assert-True ($got -eq $field) "expected error field ${field}, got $got"
    }
}

function Get-LegacyFingerprint([string]$dir) {
    $root = (Resolve-Path -LiteralPath $dir).Path
    $list = New-Object System.Collections.Generic.List[string]
    foreach ($file in Get-ChildItem -LiteralPath $root -Recurse -File) {
        $ext = $file.Extension.ToLowerInvariant()
        if (@('.otc', '.otf', '.ttc', '.ttf') -contains $ext) {
            $rel = $file.FullName.Substring($root.Length + 1).Replace('\', '/')
            $list.Add($rel)
        }
    }
    $list.Sort([System.StringComparer]::Ordinal)
    $stream = New-Object System.IO.MemoryStream
    foreach ($name in $list) {
        $hash = (Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $root ($name.Replace('/', '\')))).Hash.ToLowerInvariant()
        $line = "$name`0$hash`n"
        $bytes = [System.Text.Encoding]::UTF8.GetBytes($line)
        $stream.Write($bytes, 0, $bytes.Length)
    }
    $sha = [System.Security.Cryptography.SHA256]::Create()
    $sum = $sha.ComputeHash($stream.ToArray())
    return (-join ($sum | ForEach-Object { $_.ToString('x2') }))
}

$RepoRoot = (Resolve-Path -LiteralPath $RepoRoot).Path
$BundledFonts = (Resolve-Path -LiteralPath $BundledFonts).Path
$suffix = [guid]::NewGuid().ToString('N').Substring(0, 12)
$adminPass = "AdminPass-$suffix"
$memberNewPass = "MemberPass-$suffix"
$stdoutLog = Join-Path $RunDir 'server.stdout.log'
$stderrLog = Join-Path $RunDir 'server.stderr.log'
$dataDir = Join-Path $rawDir 'data'
$adminJar = Join-Path $rawDir 'admin.cookies'
$memberJar = Join-Path $rawDir 'member.cookies'

$env:APP_BASE_URL = $script:BaseUrl
$env:LISTEN_ADDR = "127.0.0.1:$Port"
$env:DATA_DIR = $dataDir
$env:BUNDLED_FONTS_DIR = $BundledFonts
$env:CUSTOM_FONTS_DIR = $CustomFonts
$env:ADMIN_USERNAME = 'admin'
$env:ADMIN_PASSWORD = $adminPass
$env:GOMEMLIMIT = 'off'
$env:COOKIE_SECURE = 'false'

Log "mode=$Mode port=$Port bundled=$BundledFonts custom=$CustomFonts"
$proc = $null
try {
    $proc = Start-Process -FilePath $Binary -PassThru -RedirectStandardOutput $stdoutLog -RedirectStandardError $stderrLog -WindowStyle Hidden
    $healthy = $false
    for ($i = 0; $i -lt 150; $i++) {
        if ($proc.HasExited) { break }
        & curl.exe -s -o NUL --max-time 2 "$($script:BaseUrl)/health" *> $null
        if ($LASTEXITCODE -eq 0) { $healthy = $true; break }
        Start-Sleep -Milliseconds 100
    }
    if (-not $healthy) {
        if (Test-Path -LiteralPath $stdoutLog) { Log (Get-Content -Raw -LiteralPath $stdoutLog) }
        if (Test-Path -LiteralPath $stderrLog) { Log (Get-Content -Raw -LiteralPath $stderrLog) }
        throw 'server did not become healthy'
    }
    Log 'server-health=200'

    $anonymous = Invoke-Api -Name 'anonymous' -Path '/api/v1/fonts'
    Log "anonymous GET /api/v1/fonts -> $($anonymous.Status) cc=$($anonymous.CacheControl) body=$($anonymous.Body)"
    Assert-ApiError $anonymous 401 'unauthorized'

    $loginBody = @{ username = 'admin'; password = $adminPass } | ConvertTo-Json -Compress
    $adminLogin = Invoke-Api -Name 'admin-login' -Method 'POST' -Path '/api/v1/auth/login' -Body $loginBody -WriteCookieJar $adminJar
    Assert-True ($adminLogin.Status -eq 200) "admin login 200: got $($adminLogin.Status)"
    $adminID = ($adminLogin.Body | ConvertFrom-Json).id

    $adminFonts = Invoke-Api -Name 'admin-fonts' -Path '/api/v1/fonts' -CookieJar $adminJar -Headers @{ 'X-Chitragupta-Member' = $adminID }
    Log "admin GET /api/v1/fonts -> $($adminFonts.Status) cc=$($adminFonts.CacheControl) body=$($adminFonts.Body)"
    Assert-ApiError $adminFonts 403 'forbidden'

    $create = Invoke-Api -Name 'admin-create-user' -Method 'POST' -Path '/api/v1/admin/users' -CookieJar $adminJar -Headers @{ 'X-Chitragupta-Member' = $adminID } -Body '{"username":"proofmember"}'
    Assert-True ($create.Status -eq 201) "admin create user 201: got $($create.Status)"
    $created = $create.Body | ConvertFrom-Json
    $memberID = $created.user.id
    $tempPassword = $created.temporary_password
    Log "member created username=proofmember must_change_password=$($created.user.must_change_password)"

    $memberLoginBody = @{ username = 'proofmember'; password = $tempPassword } | ConvertTo-Json -Compress
    $memberLogin = Invoke-Api -Name 'member-login' -Method 'POST' -Path '/api/v1/auth/login' -Body $memberLoginBody -WriteCookieJar $memberJar
    Assert-True ($memberLogin.Status -eq 200) "member login 200: got $($memberLogin.Status)"
    $loggedInID = ($memberLogin.Body | ConvertFrom-Json).id
    Assert-True ($loggedInID -eq $memberID) 'member login returned the same member id'

    $gated = Invoke-Api -Name 'gated-fonts' -Path '/api/v1/fonts' -CookieJar $memberJar -Headers @{ 'X-Chitragupta-Member' = $memberID }
    Log "password-gated GET /api/v1/fonts -> $($gated.Status) cc=$($gated.CacheControl) body=$($gated.Body)"
    Assert-ApiError $gated 403 'forbidden' 'must_change_password'

    $changeBody = @{ current_password = $tempPassword; new_password = $memberNewPass } | ConvertTo-Json -Compress
    $change = Invoke-Api -Name 'change-password' -Method 'POST' -Path '/api/v1/auth/change-password' -CookieJar $memberJar -Headers @{ 'X-Chitragupta-Member' = $memberID } -Body $changeBody
    Assert-True ($change.Status -eq 204) "change password 204: got $($change.Status)"

    $missingHeader = Invoke-Api -Name 'missing-member' -Path '/api/v1/fonts' -CookieJar $memberJar
    Log "missing-member GET /api/v1/fonts -> $($missingHeader.Status) cc=$($missingHeader.CacheControl) body=$($missingHeader.Body)"
    Assert-ApiError $missingHeader 409 'conflict' 'member'

    $wrongHeader = Invoke-Api -Name 'wrong-member' -Path '/api/v1/fonts' -CookieJar $memberJar -Headers @{ 'X-Chitragupta-Member' = $adminID }
    Log "mismatched-member GET /api/v1/fonts -> $($wrongHeader.Status) cc=$($wrongHeader.CacheControl) body=$($wrongHeader.Body)"
    Assert-ApiError $wrongHeader 409 'conflict' 'member'

    $fonts = Invoke-Api -Name 'member-fonts' -Path '/api/v1/fonts' -CookieJar $memberJar -Headers @{ 'X-Chitragupta-Member' = $memberID }
    Log "member GET /api/v1/fonts -> $($fonts.Status) cc=$($fonts.CacheControl) body=$($fonts.Body)"
    Assert-True ($fonts.Status -eq 200) "member GET /api/v1/fonts 200: got $($fonts.Status)"
    Assert-True ($fonts.CacheControl -eq 'no-store') "Cache-Control no-store: got $($fonts.CacheControl)"
    $bundledExpected = '[{"family":"IBM Plex Serif","source":"bundled"},{"family":"Inter","source":"bundled"},{"family":"Lato","source":"bundled"},{"family":"Source Sans 3","source":"bundled"},{"family":"Source Serif 4","source":"bundled"}]'
    if ($Mode -eq 'bundled') {
        $expected = '{"fonts":' + $bundledExpected + '}'
    } else {
        $expected = '{"fonts":[{"family":"IBM Plex Serif","source":"bundled"},{"family":"Inter","source":"bundled"},{"family":"Lato","source":"bundled"},{"family":"Source Sans 3","source":"bundled"},{"family":"Source Serif 4","source":"bundled"},{"family":"Zephyr Sans 3","source":"custom"}]}'
    }
    Assert-True ($fonts.Body -eq $expected) 'fonts response body matches expected sorted families and sources'

    $legacy = Get-LegacyFingerprint $BundledFonts
    $logText = Get-Content -Raw -LiteralPath $stdoutLog
    $ready = $null
    $discovered = $null
    foreach ($line in ($logText -split "`n")) {
        $trimmed = $line.Trim()
        if (-not $trimmed.StartsWith('{')) { continue }
        try { $entry = $trimmed | ConvertFrom-Json } catch { continue }
        if ($entry.msg -eq 'renderer ready') { $ready = $entry }
        if ($entry.msg -eq 'discovered fonts') { $discovered = $entry }
    }
    Assert-True ($null -ne $ready) 'startup log has renderer ready'
    Assert-True ($null -ne $discovered) 'startup log has discovered fonts'
    $fingerprint = $ready.font_fingerprint
    Log "startup typst_version=$($ready.typst_version) font_fingerprint=$fingerprint"
    Log "legacy bundled-only fingerprint=$legacy"
    Log "startup discovered-fonts count=$($discovered.count)"
    if ($Mode -eq 'bundled') {
        Assert-True ($fingerprint -eq $legacy) 'bundled-only font_fingerprint equals legacy pre-Phase 11 hash'
        Assert-True ($discovered.count -eq 5) "discovered fonts count is 5: got $($discovered.count)"
    } else {
        Assert-True ($fingerprint -ne $legacy) 'custom font fingerprint differs from bundled-only hash'
        Assert-True ($discovered.count -eq 6) "discovered fonts count is 6: got $($discovered.count)"
        $link = Get-Item -LiteralPath $CustomFonts -Force
        Log "custom path link_type=$($link.LinkType) target=$($link.Target)"
    }
    Log 'RESULT=PASS'
} finally {
    if ($proc -and -not $proc.HasExited) {
        $proc.Kill()
        $proc.WaitForExit(5000) | Out-Null
    }
    Set-Content -LiteralPath (Join-Path $RunDir 'summary.log') -Value $script:Summary
}
