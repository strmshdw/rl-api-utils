param(
    [ValidateSet("production", "prod", "development", "dev", "debug")]
    [string]$Mode = "production",
    [string]$Output = "rl-sync.exe",
    [switch]$ForceInstall
)

$ErrorActionPreference = "Stop"
$RepoRoot = Split-Path -Parent $MyInvocation.MyCommand.Path
Push-Location $RepoRoot

function Get-WebDepsFingerprint {
    param(
        [Parameter(Mandatory = $true)]
        [string]$WebDir
    )

    $Entries = New-Object System.Collections.Generic.List[string]

    $LockFilePath = Join-Path $WebDir "package-lock.json"
    $PackageJsonPath = Join-Path $WebDir "package.json"
    if (Test-Path -Path $LockFilePath -PathType Leaf) {
        $LockHash = (Get-FileHash -Path $LockFilePath -Algorithm SHA256).Hash.ToLowerInvariant()
        $Entries.Add("package-lock.json:$LockHash")
    } elseif (Test-Path -Path $PackageJsonPath -PathType Leaf) {
        $PkgHash = (Get-FileHash -Path $PackageJsonPath -Algorithm SHA256).Hash.ToLowerInvariant()
        $Entries.Add("package.json:$PkgHash")
    } else {
        throw "Neither web/package-lock.json nor web/package.json was found in $WebDir"
    }

    $VendorDir = Join-Path $WebDir "vendor"
    if (Test-Path -Path $VendorDir -PathType Container) {
        $TarballMap = @{}
        foreach ($Tarball in @(Get-ChildItem -Path $VendorDir -Filter "*.tgz" -File)) {
            if ($null -ne $Tarball) {
                $TarballMap[$Tarball.Name] = $Tarball.FullName
            }
        }
        if ($TarballMap.Count -gt 0) {
            [string[]]$SortedNames = @($TarballMap.Keys)
            [System.Array]::Sort($SortedNames, [System.StringComparer]::Ordinal)
            foreach ($Name in $SortedNames) {
                $TarballHash = (Get-FileHash -Path $TarballMap[$Name] -Algorithm SHA256).Hash.ToLowerInvariant()
                $Entries.Add("vendor/$($Name):$TarballHash")
            }
        }
    }

    $Manifest = ($Entries.ToArray() -join "`n") + "`n"
    $ManifestBytes = [System.Text.Encoding]::UTF8.GetBytes($Manifest)
    $Sha256 = [System.Security.Cryptography.SHA256]::Create()
    try {
        $HashBytes = $Sha256.ComputeHash($ManifestBytes)
        return ([System.BitConverter]::ToString($HashBytes) -replace "-", "").ToLowerInvariant()
    } finally {
        $Sha256.Dispose()
    }
}

try {
    $Version = (Get-Content -Path (Join-Path $RepoRoot "VERSION") -Raw).Trim()
    $Commit = "HEAD"
    try {
        $Commit = (git rev-parse --short HEAD 2>$null).Trim()
    } catch {}

    $NormalizedMode = if ($Mode -in @("development", "dev", "debug")) { "development" } else { "production" }
    $BuildTime = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")

    Write-Host "==> Building rl-sync $Version ($NormalizedMode, commit $Commit)" -ForegroundColor Cyan

    $WebDir = Join-Path $RepoRoot "web"
    $NodeModulesDir = Join-Path $WebDir "node_modules"
    $ViewerSdkScopeDir = Join-Path $NodeModulesDir "@rl-replay"
    $ViewerSdkDir = Join-Path $ViewerSdkScopeDir "viewer-sdk"
    $DepsStampFileName = ".rl-sync-deps.sha256"
    $DepsStampPath = Join-Path $NodeModulesDir $DepsStampFileName

    $ExpectedDepsFingerprint = Get-WebDepsFingerprint -WebDir $WebDir
    $InstallReason = $null

    if ($ForceInstall) {
        $InstallReason = "-ForceInstall was requested"
    } elseif (-not (Test-Path -Path $NodeModulesDir -PathType Container)) {
        $InstallReason = "web/node_modules is missing"
    } elseif (-not (Test-Path -Path $ViewerSdkDir -PathType Container)) {
        $InstallReason = "web/node_modules/@rl-replay/viewer-sdk is missing"
    } elseif (-not (Test-Path -Path $DepsStampPath -PathType Leaf)) {
        $InstallReason = "dependency stamp ($DepsStampFileName) is missing"
    } else {
        $RawStamp = Get-Content -Path $DepsStampPath -Raw -ErrorAction SilentlyContinue
        $ExistingFingerprint = if ($null -ne $RawStamp) { $RawStamp.Trim().ToLowerInvariant() } else { "" }
        if ($ExistingFingerprint -ne $ExpectedDepsFingerprint) {
            $InstallReason = "dependency fingerprint mismatch (stale/updated web/vendor/*.tgz tarball or web/package-lock.json)"
        }
    }

    if ($null -ne $InstallReason) {
        Write-Host "==> Refreshing web dependencies via npm ci ($InstallReason)..." -ForegroundColor Yellow
        npm.cmd --prefix web ci
        if ($LASTEXITCODE -ne 0) {
            throw "Web dependency install (npm ci) failed with exit code $LASTEXITCODE"
        }
        if (-not (Test-Path -Path $ViewerSdkDir -PathType Container)) {
            throw "Web dependency install completed, but web/node_modules/@rl-replay/viewer-sdk is still missing"
        }
        $Utf8NoBom = New-Object System.Text.UTF8Encoding($false)
        [System.IO.File]::WriteAllText($DepsStampPath, "$ExpectedDepsFingerprint`n", $Utf8NoBom)
        Write-Host "==> Updated web dependency stamp ($DepsStampFileName)" -ForegroundColor DarkGray
    } else {
        Write-Host "==> Web dependencies up to date; skipping npm ci." -ForegroundColor DarkGray
    }

    if ($NormalizedMode -eq "development") {
        Write-Host "==> Building web frontend in DEVELOPMENT/DEBUG mode (Preview toggle enabled)..." -ForegroundColor Yellow
        npm.cmd --prefix web run build:dev
    } else {
        Write-Host "==> Building web frontend in PRODUCTION mode (Preview disabled)..." -ForegroundColor Green
        npm.cmd --prefix web run build
    }
    if ($LASTEXITCODE -ne 0) {
        throw "Web frontend build failed with exit code $LASTEXITCODE"
    }

    $LdFlags = "-s -w " +
        "-X main.Version=$Version " +
        "-X github.com/dank/rl-api-utils/internal/version.Version=$Version " +
        "-X github.com/dank/rl-api-utils/internal/version.Commit=$Commit " +
        "-X github.com/dank/rl-api-utils/internal/version.BuildMode=$NormalizedMode " +
        "-X github.com/dank/rl-api-utils/internal/version.BuildTime=$BuildTime"

    Write-Host "==> Compiling Go server binary ($Output)..." -ForegroundColor Cyan
    go build -ldflags $LdFlags -o $Output ./cmd/rl-sync
    if ($LASTEXITCODE -ne 0) {
        throw "Go build failed with exit code $LASTEXITCODE"
    }

    Write-Host "==> Build complete: $Output (v$Version, mode=$NormalizedMode, commit=$Commit)" -ForegroundColor Green
} finally {
    Pop-Location
}
