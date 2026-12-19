#Requires -Version 5.1
<#
.SYNOPSIS
    fork-setup Windows 一键安装与更新脚本（带 SHA256 校验，支持 GitHub / CNB 源）
.EXAMPLE
    # CNB 源（默认）
    irm https://cnb.cool/znb/fork-setup/-/git/raw/main/scripts/install.ps1 | iex
    # GitHub 源
    $env:SOURCE="github"; irm https://raw.githubusercontent.com/eryajf/fork-setup/main/scripts/install.ps1 | iex
#>
param(
    [string]$Version = $env:VERSION,
    [string]$Source = $(if ($env:SOURCE) { $env:SOURCE } else { "cnb" }),
    [string]$InstallDir = $(if ($env:INSTALL_DIR) { $env:INSTALL_DIR } else { Join-Path $env:LOCALAPPDATA "fork-setup\bin" }),
    [string]$Repo = $(if ($env:GITHUB_REPO) { $env:GITHUB_REPO } else { "eryajf/fork-setup" }),
    [string]$CnbRepo = $(if ($env:CNB_REPO) { $env:CNB_REPO } else { "znb/fork-setup" })
)

$ErrorActionPreference = "Stop"
[Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12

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
$headers = @{ "User-Agent" = "fork-setup-installer" }

$tmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("fork-setup-install-" + [System.Guid]::NewGuid().ToString("N"))
New-Item -ItemType Directory -Path $tmpDir -Force | Out-Null

try {
    $checksumPath = Join-Path $tmpDir "checksums.txt"
    $baseUrl = $null
    $archive = $null
    $expected = $null
    $checksumReady = $false

    # 未指定版本时，优先直接拉取 releases/latest/download/checksums.txt，
    # 既避免 GitHub API 匿名限流（403），也避免列表页与 latest 标记不一致导致 404。
    if ([string]::IsNullOrWhiteSpace($Version) -and [string]::IsNullOrWhiteSpace($env:DOWNLOAD_BASE)) {
        if ($Source -eq "cnb") {
            $latestBase = "https://cnb.cool/$CnbRepo/-/releases/latest/download"
            Write-Host "==> 查询 CNB ($CnbRepo) 最新版本..."
        } elseif ($Source -eq "github") {
            $latestBase = "https://github.com/$Repo/releases/latest/download"
            Write-Host "==> 查询 GitHub ($Repo) 最新版本..."
        } else {
            throw "不支持的下载源 Source=$Source（可选: github | cnb）"
        }
        try {
            Invoke-WebRequest -Uri "$latestBase/checksums.txt" -OutFile $checksumPath -UseBasicParsing -Headers $headers
            $pattern = "^\s*([0-9a-fA-F]{64})\s+\*?(fork-setup_(.+)_windows_${arch}\.zip)\s*$"
            foreach ($line in Get-Content $checksumPath) {
                if ($line -match $pattern) {
                    $expected = $Matches[1].ToLowerInvariant()
                    $archive = $Matches[2]
                    $Version = "v" + $Matches[3]
                    $baseUrl = $latestBase
                    $checksumReady = $true
                    break
                }
            }
        } catch {
            $checksumReady = $false
        }
    }

    if (-not $checksumReady) {
        if ([string]::IsNullOrWhiteSpace($Version)) {
            if ($Source -eq "cnb") {
                try {
                    $page = Invoke-WebRequest -Uri "https://cnb.cool/$CnbRepo/-/releases" -UseBasicParsing -Headers $headers
                    if ($page.Content -match '"tag_ref"\s*:\s*"refs/tags/([^"]+)"') {
                        $Version = $Matches[1]
                    }
                } catch {
                    $Version = ""
                }
                if ([string]::IsNullOrWhiteSpace($Version)) {
                    throw "无法从 CNB 获取最新版本号，请通过 `$env:VERSION='vX.Y.Z' 手动指定"
                }
            } elseif ($Source -eq "github") {
                Write-Host "==> 查询 GitHub ($Repo) 最新版本..."
                $release = Invoke-RestMethod -Uri "https://api.github.com/repos/$Repo/releases/latest" -Headers $headers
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
        } elseif ($Source -eq "github") {
            $baseUrl = "https://github.com/$Repo/releases/download/$Version"
        } else {
            throw "不支持的下载源 Source=$Source（可选: github | cnb）"
        }

        Write-Host "==> 下载 $archive ($Version, source=$Source)..."
        Invoke-WebRequest -Uri "$baseUrl/checksums.txt" -OutFile $checksumPath -UseBasicParsing -Headers $headers
        foreach ($line in Get-Content $checksumPath) {
            if ($line -match '^\s*([0-9a-fA-F]{64})\s+\*?(.+?)\s*$') {
                if ($Matches[2] -eq $archive) {
                    $expected = $Matches[1].ToLowerInvariant()
                    break
                }
            }
        }
    } else {
        Write-Host "==> 下载 $archive ($Version, source=$Source)..."
    }

    if (-not $expected) {
        throw "checksums.txt 中未找到 $archive 的校验值"
    }

    $archivePath = Join-Path $tmpDir $archive
    Invoke-WebRequest -Uri "$baseUrl/$archive" -OutFile $archivePath -UseBasicParsing -Headers $headers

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
