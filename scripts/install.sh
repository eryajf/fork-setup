#!/usr/bin/env sh
# fork-setup 一键安装与更新脚本（macOS / Linux）
# 用法:
#   # 从 CNB 安装/更新（默认）
#   curl -fsSL https://cnb.cool/znb/fork-setup/-/git/raw/main/scripts/install.sh | sh
#   # 从 GitHub Releases 安装/更新
#   curl -fsSL https://raw.githubusercontent.com/eryajf/fork-setup/main/scripts/install.sh | SOURCE=github sh
#   # 指定版本或安装目录
#   VERSION=v0.1.0 INSTALL_DIR=/usr/local/bin sh install.sh
set -eu

SOURCE="${SOURCE:-cnb}"
GITHUB_REPO="${GITHUB_REPO:-eryajf/fork-setup}"
CNB_REPO="${CNB_REPO:-znb/fork-setup}"
BIN_NAME="fork-setup"
INSTALL_DIR="${INSTALL_DIR:-$HOME/.local/bin}"
VERSION="${VERSION:-}"

die()  { printf '错误: %s\n' "$*" >&2; exit 1; }
info() { printf '==> %s\n' "$*"; }

need_cmd() {
  command -v "$1" >/dev/null 2>&1 || die "缺少依赖命令: $1"
}

detect_os() {
  case "$(uname -s)" in
    Darwin) echo "darwin" ;;
    Linux)  echo "linux" ;;
    *)      die "不支持的操作系统: $(uname -s)" ;;
  esac
}

detect_arch() {
  case "$(uname -m)" in
    x86_64|amd64)  echo "amd64" ;;
    arm64|aarch64) echo "arm64" ;;
    *)             die "不支持的 CPU 架构: $(uname -m)" ;;
  esac
}

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    die "缺少 sha256sum 或 shasum，无法校验安装包完整性"
  fi
}

fetch_latest_version_github() {
  api_url="https://api.github.com/repos/${GITHUB_REPO}/releases/latest"
  tag="$(curl -fsSL "$api_url" | sed -n 's/.*"tag_name":[[:space:]]*"\([^"]*\)".*/\1/p' | head -n 1)"
  [ -n "$tag" ] || die "无法从 GitHub Releases 获取最新版本，请通过 VERSION=vX.Y.Z 手动指定"
  printf '%s\n' "$tag"
}

fetch_latest_version_cnb() {
  page_url="https://cnb.cool/${CNB_REPO}/-/releases"
  page="$(curl -fsSL "$page_url" 2>/dev/null || true)"
  tag="$(printf '%s' "$page" | grep -o '"tag_ref":"refs/tags/[^"]*"' | head -n 1 | sed 's#.*refs/tags/##; s/"$//' || true)"
  [ -n "$tag" ] || die "无法从 CNB Releases 获取最新版本，请通过 VERSION=vX.Y.Z 手动指定"
  printf '%s\n' "$tag"
}

main() {
  need_cmd curl
  need_cmd tar

  os="$(detect_os)"
  arch="$(detect_arch)"

  tmp_dir="$(mktemp -d)"
  trap 'rm -rf "$tmp_dir"' EXIT INT TERM

  base_url=""
  archive=""
  expected=""
  checksum_ready=0

  # 未指定版本时，优先直接拉取 releases/latest/download/checksums.txt，
  # 既避免 GitHub API 匿名限流（403），也避免列表页与 latest 标记不一致导致 404。
  if [ -z "$VERSION" ] && [ -z "${DOWNLOAD_BASE:-}" ]; then
    case "$SOURCE" in
      cnb)
        latest_base="https://cnb.cool/${CNB_REPO}/-/releases/latest/download"
        info "查询 CNB (${CNB_REPO}) 最新版本..."
        ;;
      github)
        latest_base="https://github.com/${GITHUB_REPO}/releases/latest/download"
        info "查询 GitHub (${GITHUB_REPO}) 最新版本..."
        ;;
      *)
        die "不支持的下载源 SOURCE=${SOURCE}（可选: github | cnb）"
        ;;
    esac
    if curl -fsSL "${latest_base}/checksums.txt" -o "${tmp_dir}/checksums.txt" 2>/dev/null; then
      suffix="_${os}_${arch}.tar.gz"
      matched="$(awk -v prefix="${BIN_NAME}_" -v suffix="$suffix" '
        {
          name = $2
          sub(/^\*/, "", name)
          if (index(name, prefix) == 1 && length(name) > length(prefix) + length(suffix) &&
              substr(name, length(name) - length(suffix) + 1) == suffix) {
            print $1 " " name
            exit
          }
        }
      ' "${tmp_dir}/checksums.txt")"
      if [ -n "$matched" ]; then
        expected="${matched%% *}"
        archive="${matched#* }"
        ver_no_v="${archive#${BIN_NAME}_}"
        ver_no_v="${ver_no_v%${suffix}}"
        VERSION="v${ver_no_v}"
        base_url="$latest_base"
        checksum_ready=1
      fi
    fi
  fi

  if [ "$checksum_ready" -eq 0 ]; then
    if [ -z "$VERSION" ]; then
      case "$SOURCE" in
        cnb)
          VERSION="$(fetch_latest_version_cnb)"
          ;;
        github)
          info "查询 GitHub (${GITHUB_REPO}) 最新版本..."
          VERSION="$(fetch_latest_version_github)"
          ;;
        *)
          die "不支持的下载源 SOURCE=${SOURCE}（可选: github | cnb）"
          ;;
      esac
    fi

    case "$VERSION" in
      v*) ver_no_v="${VERSION#v}" ;;
      *)  ver_no_v="$VERSION"; VERSION="v${VERSION}" ;;
    esac

    archive="${BIN_NAME}_${ver_no_v}_${os}_${arch}.tar.gz"
    if [ -n "${DOWNLOAD_BASE:-}" ]; then
      base_url="${DOWNLOAD_BASE%/}"
    elif [ "$SOURCE" = "cnb" ]; then
      base_url="https://cnb.cool/${CNB_REPO}/-/releases/download/${VERSION}"
    elif [ "$SOURCE" = "github" ]; then
      base_url="https://github.com/${GITHUB_REPO}/releases/download/${VERSION}"
    else
      die "不支持的下载源 SOURCE=${SOURCE}（可选: github | cnb）"
    fi

    info "下载 ${archive} (${VERSION}, source=${SOURCE})..."
    curl -fsSL "${base_url}/checksums.txt" -o "${tmp_dir}/checksums.txt"
    expected="$(awk -v f="$archive" '{ name=$2; sub(/^\*/, "", name); if (name == f) { print $1; exit } }' "${tmp_dir}/checksums.txt")"
  else
    info "下载 ${archive} (${VERSION}, source=${SOURCE})..."
  fi

  [ -n "$expected" ] || die "checksums.txt 中未找到 ${archive} 的校验值"
  curl -fsSL "${base_url}/${archive}" -o "${tmp_dir}/${archive}"

  actual="$(sha256_file "${tmp_dir}/${archive}")"
  [ "$expected" = "$actual" ] || die "SHA256 校验失败（期望: ${expected}，实际: ${actual}）"
  info "SHA256 校验通过"

  tar -xzf "${tmp_dir}/${archive}" -C "$tmp_dir"
  [ -f "${tmp_dir}/${BIN_NAME}" ] || die "压缩包内未找到 ${BIN_NAME}"

  mkdir -p "$INSTALL_DIR"
  install_path="${INSTALL_DIR}/${BIN_NAME}"
  tmp_bin="${install_path}.tmp.$$"
  cp "${tmp_dir}/${BIN_NAME}" "$tmp_bin"
  chmod 0755 "$tmp_bin"
  mv -f "$tmp_bin" "$install_path"

  info "已安装到: ${install_path}"
  "$install_path" --version || true

  case ":${PATH}:" in
    *":${INSTALL_DIR}:"*) ;;
    *)
      printf '\n提示: %s 尚未加入 PATH，可添加到 ~/.zshrc 或 ~/.bashrc：\n' "$INSTALL_DIR"
      printf '  export PATH="%s:$PATH"\n' "$INSTALL_DIR"
      ;;
  esac
}

main "$@"
