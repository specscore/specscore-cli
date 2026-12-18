# SpecsCore CLI installer (Windows / PowerShell)
#
# Usage:
#   powershell -c "irm https://specscore.org/install/get-cli.ps1 | iex"
#
# Environment variables:
#   SPECSCORE_VERSION      Version tag to install (default: latest)
#   SPECSCORE_INSTALL_DIR  Install location (default: %LOCALAPPDATA%\Programs\specscore\bin)
#   SPECSCORE_SKIP_USER_PATH  Set to 1 to avoid changing the persistent user PATH

$ErrorActionPreference = 'Stop'

# Ensure modern TLS on older PowerShell hosts (Win10 / WMF 5.1 default to TLS 1.0).
try {
    [Net.ServicePointManager]::SecurityProtocol =
        [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
} catch {}

$Repo    = 'specscore/specscore-cli'
$Project = 'specscore'
$BinName = "$Project.exe"
# Multi-component releases: when releases are published to a different repo
# (e.g. specscore/specscore-releases) and/or tags are prefixed
# (e.g. "cli-v0.x.y" alongside "servers-v0.x.y"), set these.
$ReleasesRepo     = ''
$ReleaseTagPrefix = ''

# Derive defaults
if (-not $ReleasesRepo) { $ReleasesRepo = $Repo }

function Write-Info($msg) { Write-Host $msg }
function Die($msg) { Write-Error $msg; exit 1 }

# --- Detect architecture ---------------------------------------------------
$arch = switch ($env:PROCESSOR_ARCHITECTURE) {
    'AMD64' { 'amd64' }
    'ARM64' { 'arm64' }
    default { Die "unsupported architecture: $env:PROCESSOR_ARCHITECTURE" }
}
if ($arch -eq 'arm64') {
    Die 'windows/arm64 is not released; please build from source with `go install`.'
}

# --- Resolve version -------------------------------------------------------
$version = if ($env:SPECSCORE_VERSION) { $env:SPECSCORE_VERSION } else { 'latest' }
if ($version -eq 'latest') {
    try {
        if ($ReleaseTagPrefix) {
            # Multi-component releases repo: filter releases by our prefix.
            $releases = Invoke-RestMethod -UseBasicParsing `
                -Uri "https://api.github.com/repos/$ReleasesRepo/releases?per_page=50"
            $match = $releases | Where-Object { $_.tag_name -like "$ReleaseTagPrefix*" } | Select-Object -First 1
            if ($match) { $version = $match.tag_name }
        } else {
            $rel = Invoke-RestMethod -UseBasicParsing `
                -Uri "https://api.github.com/repos/$ReleasesRepo/releases/latest"
            $version = $rel.tag_name
        }
    } catch {
        Die "failed to resolve latest release tag from GitHub: $_"
    }
    if (-not $version) { Die 'failed to resolve latest release tag from GitHub' }
}
$verNoV = $version
if ($ReleaseTagPrefix -and $verNoV.StartsWith($ReleaseTagPrefix)) {
    $verNoV = $verNoV.Substring($ReleaseTagPrefix.Length)
}
$verNoV = $verNoV.TrimStart('v')

$archive       = "${Project}_${verNoV}_windows_${arch}.zip"
$baseUrl       = "https://github.com/$ReleasesRepo/releases/download/$version"
$archiveUrl    = "$baseUrl/$archive"
$checksumsUrl  = "$baseUrl/${Project}_${verNoV}_checksums.txt"

# --- Resolve install directory --------------------------------------------
$installDir = if ($env:SPECSCORE_INSTALL_DIR) {
    $env:SPECSCORE_INSTALL_DIR
} else {
    Join-Path $env:LOCALAPPDATA "Programs\$Project\bin"
}
New-Item -ItemType Directory -Path $installDir -Force | Out-Null

# --- Download, verify, install --------------------------------------------
$tmp = Join-Path ([System.IO.Path]::GetTempPath()) ("$Project-" + [guid]::NewGuid())
New-Item -ItemType Directory -Path $tmp -Force | Out-Null

try {
    Write-Info "$Project $version (windows/$arch)"
    Write-Info "  archive: $archiveUrl"

    $archivePath = Join-Path $tmp $archive
    try {
        Invoke-WebRequest -UseBasicParsing -Uri $archiveUrl -OutFile $archivePath
    } catch {
        Die "download failed: $archiveUrl ($_)"
    }

    # Fail closed if the manifest or its exact archive entry is unavailable.
    $checksumsPath = Join-Path $tmp 'checksums.txt'
    try {
        Invoke-WebRequest -UseBasicParsing -Uri $checksumsUrl -OutFile $checksumsPath
    } catch {
        Die "checksum manifest download failed: $checksumsUrl ($_)"
    }
    $entries = @(Get-Content $checksumsPath | Where-Object { $_ -match "\s$([regex]::Escape($archive))\s*$" })
    if ($entries.Count -ne 1) { Die "missing or duplicate checksum for $archive" }
    $expected = ($entries[0] -split '\s+')[0].ToLowerInvariant()
    if ($expected -notmatch '^[0-9a-f]{64}$') { Die "invalid checksum for $archive" }
    $actual = (Get-FileHash -Algorithm SHA256 -Path $archivePath).Hash.ToLowerInvariant()
    if ($expected -ne $actual) {
        Die "checksum mismatch for $archive (expected $expected, got $actual)"
    }
    Write-Info '  checksum: OK'

    Write-Info '  extracting...'
    $extractDir = Join-Path $tmp 'extract'
    Expand-Archive -Path $archivePath -DestinationPath $extractDir -Force

    $src = Join-Path $extractDir $BinName
    if (-not (Test-Path $src)) {
        Die "binary not found in archive: $BinName"
    }

    $dst = Join-Path $installDir $BinName
    Copy-Item -Path $src -Destination $dst -Force

    Write-Info "installed $Project $version to $dst"
}
finally {
    Remove-Item -Recurse -Force -ErrorAction SilentlyContinue $tmp
}

# --- PATH advisory --------------------------------------------------------
if ($env:SPECSCORE_SKIP_USER_PATH -ne '1') {
$userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
$pathEntries = if ($userPath) { $userPath -split ';' } else { @() }
$alreadyOnPath = $pathEntries | Where-Object {
    $_ -and ($_.TrimEnd('\') -ieq $installDir.TrimEnd('\'))
}

if (-not $alreadyOnPath) {
    $newUserPath = if ($userPath) { "$userPath;$installDir" } else { $installDir }
    [Environment]::SetEnvironmentVariable('Path', $newUserPath, 'User')
    Write-Info ''
    Write-Info "added $installDir to your user PATH."
    Write-Info 'open a new terminal (or sign out and back in) for the change to take effect.'
} else {
    Write-Info ''
    Write-Info "$installDir is already on your user PATH."
}
}
