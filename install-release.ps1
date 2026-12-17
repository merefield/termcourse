[CmdletBinding()]
param(
    [string]$Version,
    [string]$BinDir,
    [string]$Repository,
    [string]$GitHubUrl,
    [string]$GitHubApiUrl
)

$ErrorActionPreference = "Stop"
$ProgressPreference = "SilentlyContinue"
Set-StrictMode -Version 2.0

function Get-Setting {
    param([string]$Value, [string]$EnvironmentName, [string]$DefaultValue)
    if (-not [string]::IsNullOrWhiteSpace($Value)) { return $Value }
    $environmentValue = [Environment]::GetEnvironmentVariable($EnvironmentName)
    if (-not [string]::IsNullOrWhiteSpace($environmentValue)) { return $environmentValue }
    return $DefaultValue
}

function Fail { param([string]$Message) throw "termcourse installer: $Message" }

function Resolve-ReleaseArchitecture {
    param(
        [string]$OSArchitecture,
        [string]$NativeArchitecture,
        [string]$ProcessArchitecture
    )

    # Prefer the OS, not the shell architecture. WOW64 exposes the native
    # architecture separately when a 32-bit shell runs on 64-bit Windows.
    $architecture = $OSArchitecture
    if ([string]::IsNullOrWhiteSpace($architecture)) {
        $architecture = $NativeArchitecture
    }
    if ([string]::IsNullOrWhiteSpace($architecture)) {
        $architecture = $ProcessArchitecture
    }
    switch ($architecture) {
        { $_ -in @("X64", "AMD64") } { return "amd64" }
        "ARM64" { return "arm64" }
        default { Fail "unsupported or undetermined architecture: $architecture" }
    }
}

$Version = Get-Setting $Version "TERMCOURSE_VERSION" "latest"
$Repository = Get-Setting $Repository "TERMCOURSE_REPOSITORY" "merefield/termcourse"
$GitHubUrl = (Get-Setting $GitHubUrl "TERMCOURSE_GITHUB_URL" "https://github.com").TrimEnd("/")
$GitHubApiUrl = (Get-Setting $GitHubApiUrl "TERMCOURSE_GITHUB_API_URL" "https://api.github.com").TrimEnd("/")
$semanticTagPattern = '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(?:-((?:0|[1-9][0-9]*|[0-9]*[A-Za-z-][0-9A-Za-z-]*)(?:\.(?:0|[1-9][0-9]*|[0-9]*[A-Za-z-][0-9A-Za-z-]*))*))?(?:\+([0-9A-Za-z-]+(?:\.[0-9A-Za-z-]+)*))?$'

if ([string]::IsNullOrWhiteSpace($BinDir)) { $BinDir = [Environment]::GetEnvironmentVariable("TERMCOURSE_BIN_DIR") }
if ([string]::IsNullOrWhiteSpace($BinDir)) {
    if (-not [string]::IsNullOrWhiteSpace($env:LOCALAPPDATA)) { $BinDir = Join-Path $env:LOCALAPPDATA "Programs\termcourse\bin" }
    else { $BinDir = Join-Path $HOME ".local\bin" }
}
if ($Repository -notmatch '^[A-Za-z0-9._-]+/[A-Za-z0-9._-]+$') { Fail "TERMCOURSE_REPOSITORY must have the form owner/repository" }
if ((Test-Path -LiteralPath $BinDir) -and -not (Test-Path -LiteralPath $BinDir -PathType Container)) { Fail "TERMCOURSE_BIN_DIR exists and is not a directory: $BinDir" }
if ($Version -ne "latest" -and $Version -cnotmatch $semanticTagPattern) { Fail "invalid semantic release tag: $Version" }

$osArchitecture = ""
try {
    $osArchitecture = [Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
} catch {
    # Some Windows PowerShell 5.1/.NET Framework environments do not expose
    # this property (or its type). Use Windows' architecture variables instead.
}
$releaseArch = Resolve-ReleaseArchitecture $osArchitecture `
    ([Environment]::GetEnvironmentVariable("PROCESSOR_ARCHITEW6432")) `
    ([Environment]::GetEnvironmentVariable("PROCESSOR_ARCHITECTURE"))

[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
$headers = @{ "User-Agent" = "termcourse-release-installer" }
$webRequestArgs = @{}
if ($PSVersionTable.PSVersion.Major -lt 6) { $webRequestArgs.UseBasicParsing = $true }
$temporaryDirectory = Join-Path ([IO.Path]::GetTempPath()) ("termcourse-release-install-" + [Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $temporaryDirectory | Out-Null

try {
    $releaseTag = $Version
    if ($releaseTag -eq "latest") {
        Write-Host "Resolving the latest Termcourse release..."
        try { $release = Invoke-RestMethod -Uri "$GitHubApiUrl/repos/$Repository/releases/latest" -Headers $headers }
        catch { Fail "could not resolve the latest release: $($_.Exception.Message)" }
        if ($release -is [string]) { $release = $release | ConvertFrom-Json }
        $releaseTag = [string]$release.tag_name
    }
    if ($releaseTag -cnotmatch $semanticTagPattern) { Fail "invalid semantic release tag: $releaseTag" }
    $releaseVersion = $releaseTag -replace '^v', ''
    $archiveName = "termcourse_${releaseVersion}_windows_${releaseArch}.zip"
    $releaseUrl = "$GitHubUrl/$Repository/releases/download/$releaseTag"
    $archivePath = Join-Path $temporaryDirectory $archiveName
    $checksumsPath = Join-Path $temporaryDirectory "checksums.txt"

    Write-Host "Downloading Termcourse $releaseTag for windows/$releaseArch..."
    try {
        Invoke-WebRequest -Uri "$releaseUrl/$archiveName" -Headers $headers -OutFile $archivePath @webRequestArgs
        Invoke-WebRequest -Uri "$releaseUrl/checksums.txt" -Headers $headers -OutFile $checksumsPath @webRequestArgs
    } catch { Fail "release download failed: $($_.Exception.Message)" }

    $matchingChecksums = @(Get-Content -LiteralPath $checksumsPath | ForEach-Object {
        if ($_ -match '^([0-9A-Fa-f]{64})\s+\*?(.+)$' -and $Matches[2] -eq $archiveName) { $Matches[1] }
    })
    if ($matchingChecksums.Count -ne 1) { Fail "checksums.txt does not contain exactly one valid checksum for $archiveName" }
    if ((Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash.ToLowerInvariant() -ne $matchingChecksums[0].ToLowerInvariant()) {
        Fail "SHA-256 checksum verification failed for $archiveName"
    }
    Write-Host "Verified the release checksum."

    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [IO.Compression.ZipFile]::OpenRead($archivePath)
    try {
        $entries = @($archive.Entries | Where-Object { $_.FullName -eq "termcourse.exe" })
        if ($entries.Count -ne 1) { Fail "release archive does not contain exactly one root-level termcourse.exe binary" }
        $candidate = Join-Path $temporaryDirectory "termcourse.exe"
        $source = $entries[0].Open()
        try {
            $destination = [IO.File]::Create($candidate)
            try { $source.CopyTo($destination) } finally { $destination.Dispose() }
        } finally { $source.Dispose() }
    } finally { $archive.Dispose() }

    $versionOutput = (& $candidate --version 2>&1 | Out-String).Trim()
    if ($LASTEXITCODE -ne 0) { Fail "the downloaded termcourse binary failed its version check" }
    if ($versionOutput -ne "termcourse $releaseVersion") { Fail "the downloaded binary reported an unexpected version: $versionOutput" }

    New-Item -ItemType Directory -Path $BinDir -Force | Out-Null
    $target = Join-Path $BinDir "termcourse.exe"
    if (Test-Path -LiteralPath $target -PathType Container) { Fail "installation target exists and is a directory: $target" }
    $stagedTarget = Join-Path $BinDir (".termcourse-" + [Guid]::NewGuid().ToString("N") + ".exe")
    try {
        Copy-Item -LiteralPath $candidate -Destination $stagedTarget
        Move-Item -LiteralPath $stagedTarget -Destination $target -Force
    } catch {
        if (Test-Path -LiteralPath $stagedTarget -PathType Leaf) { Remove-Item -LiteralPath $stagedTarget -Force }
        Fail "could not install into ${BinDir}: $($_.Exception.Message); set TERMCOURSE_BIN_DIR to a writable directory"
    }
    Write-Host "Installed termcourse to $target ($versionOutput)."
    if (@($env:PATH -split ';') -notcontains $BinDir) { Write-Host "Add $BinDir to PATH before invoking termcourse." }
} finally {
    if (Test-Path -LiteralPath $temporaryDirectory) { Remove-Item -LiteralPath $temporaryDirectory -Recurse -Force }
}
