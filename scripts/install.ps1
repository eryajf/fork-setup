#Requires -Version 5.1
<#
.SYNOPSIS
    fork-setup Windows 一键安装与更新脚本（带 SHA256 校验，支持 GitHub / CNB 源）
.EXAMPLE
    # GitHub 源（默认）
    irm https://raw.githubusercontent.com/eryajf/fork-setup/main/scripts/install.ps1 | iex
    # CNB 镜像源（国内网络推荐）
    $env:SOURCE="cnb"; irm https://cnb.cool/znb/fork-setup/-/git/raw/main/scripts/install.ps1 | iex
#>
param(
    [string]$Version = $env:VERSION,
    [string]$Source = $(if ($env:SOURCE) { $env:SOURCE } else { "github" }),
    [string]$InstallDir = $(if ($env:INSTALL_DIR) { $env:INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "fork-setup\bin" }),
    [string]$Repo = $(if ($env:GITHUB_REPO) { $env:GITHUB_REPO } else { "eryajf/fork-setup" }),
    [string]$CnbRepo = $(if ($env:CNB_REPO) { $env:CNB_REPO } else { "znb/fork-setup" })
)

$ErrorActionPreference = "Stop"

function Get-Arch {
    $arch = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture
    switch ($arch.ToString().ToLowerInvariant()) {
        "x64"   { return "amd64" }
        "arm64" { return "arm64" }
        default { throw "不支持的 Windows 架构: $arch" }
    }
}

$arch = Get-Arch
$Source = $Source.ToLowerInvariant()

if ([string]::IsNullOrWhiteSpace($Version)) {
    if ($Source -eq "cnb") {
        Write-Host "==> 查询 CNB ($CnbRepo) 最新版本..."
        try {
            $release = Invoke-RestMethod -Uri "https://api.cnb.cool/$CnbRepo/-/releases/latest" -Headers @{ "User-Agent" = "fork-setup-installer" }
            $Version = $release.tag_name
        } catch {
            $Version = ""
        }
        if ([string]::IsNullOrWhiteSpace($Version)) {
            throw "无法从 CNB 获取最新版本号，请通过 `$env:VERSION='vX.Y.Z' 手动指定"
        }
    } elseif ($Source -eq "github") {
        Write-Host "==> 查询 GitHub ($Repo) 最新版本..."
        $release = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -Headers @{ "User-Agent" = "fork-setup-installer" }
        $Version = $release.tag_name
        if ([string]::IsNullOrWhiteSpace($Version)) {
            throw "无法从 GitHub 获取最新版本号，请通过 `$env:VERSION='vX.Y.Z' 手动指定"
        }
    } else {
        throw "不支持的下载源 Source=$Source（可选: github | cnb）"
    }
}

if (-not $Version.StartsWith("v")) {
    $Version = "v$Version"
}
$verNoV = $Version.TrimStart("v")

$archive = "fork-setup_${verNoV}_windows_${arch}.zip"
if ($env:DOWNLOAD_BASE) {
    $baseUrl = $env:DOWNLOAD_BASE.TrimEnd("/")
} elseif ($Source -eq "cnb") {
    $baseUrl = "https://cnb.cool/$CnbRepo/-/releases/download/$Version"
} else {
    $baseUrl = "https://github.com/$Repo/releases/download/$Version"
}

$tmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("fork-setup-install-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $tmpDir -Force | Out-Null

try {
    $archivePath = Join-Path $tmpDir $archive
    $checksumPath = Join-Path $tmpDir "checksums.txt"

    Write-Host "==> 下载 $archive ($Version, source=$Source)..."
    Invoke-WebRequest -Uri "$baseUrl/$archive" -OutFile $archivePath
    Invoke-WebRequest -Uri "$baseUrl/checksums.txt" -OutFile $checksumPath

    $expected = $null
    foreach ($line in Get-Content $checksumPath) {
        if ($line -match '^\s*([0-9a-fA-F]{64})\s+\*?(.+?)\s*$') {
            if ($Matches[2] -eq $archive) {
                $expected = $Matches[1].ToLowerInvariant()
                break
            }
        }
    }
    if (-not $expected) {
        throw "checksums.txt 中未找到 $archive 的校验值"
    }

    $actual = (Get-FileHash -Path $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
    if ($expected -ne $actual) {
        throw "SHA256 校验失败（期望: $expected，实际: $actual）"
    }
    Write-Host "==> SHA256 校验通过"

    Expand-Archive -Path $archivePath -DestinationPath $tmpDir -Force
    $exeSrc = Join-Path $tmpDir "fork-setup.exe"
    if (-not (Test-Path $exeSrc)) {
        throw "压缩包中未找到 fork-setup.exe"
    }

    New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
    $exeDst = Join-Path $InstallDir "fork-setup.exe"
    Copy-Item -Path $exeSrc -Destination $exeDst -Force
    Write-Host "==> 已安装到: $exeDst"

    $userPath = [Environment]::GetEnvironmentVariable("Path", "User")
    $entries = @()
    if ($userPath) { $entries = $userPath -split ';' }
    if ($entries -notcontains $InstallDir) {
        $newPath = if ($userPath) { "$userPath;$InstallDir" } else { $InstallDir }
        [Environment]::SetEnvironmentVariable("Path", $newPath, "User")
        Write-Host "==> 已将 $InstallDir 添加到用户 PATH（新开终端生效）"
    }

    & $exeDst --version
} finally {
    Remove-Item -Path $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
}
