# fork-setup

[![Go Version](https://img.shields.io/github/go-mod/go-version/eryajf/fork-setup?logo=go)](https://github.com/eryajf/fork-setup)
[![License](https://img.shields.io/github/license/eryajf/fork-setup?label=License&logo=apache)](https://github.com/eryajf/fork-setup/blob/main/LICENSE)
[![CNB](https://img.shields.io/badge/CNB-fork--setup-F76945)](https://cnb.cool/znb/fork-setup)

一键把 fork 出来的 Git 仓库配置成「上游协作」模式：`origin` 指向你自己的 fork，`upstream` 指向原仓库，并且只跟踪上游的默认分支，不拉上游其它分支和 tag。

使用 Go 构建为跨平台单文件二进制（支持 macOS / Linux / Windows），可重复执行、幂等，用户仅需 `git`（可选 `gh`）。

## 背景

维护 fork 仓库时，手工配置往往要敲一串命令，还容易踩坑：

- 忘了加 `upstream`，或者加了之后默认 fetch 把上游几十个分支全拉进本地；
- 上游 tag 很多，`git fetch upstream` 顺带刷一堆 tag；
- 不小心 `git push upstream`，直接把分支推到上游仓库；
- 一开始直接 `git clone` 了上游仓库，改到一半想提 PR，还要手动倒腾 `origin` / `upstream`；
- 跨 macOS / Linux / Windows 多端使用时，shell 脚本和复杂 git 别名经常出现平台兼容问题。

`fork-setup` 把这一套固定下来，一条命令完成。

## 特性

- **零依赖跨平台二进制**：Go 静态编译，原生支持 macOS / Linux / Windows（`amd64` / `arm64`）
- **零参数自动识别**：省略 `<upstream>` 时自动复用已有 `upstream`，或通过 `gh` 自动读取当前 fork 的上游仓库与默认分支
- **自动继承协议与主机**：传入 `owner/repo` 简写时，自动沿用 `origin` 的协议（SSH / HTTPS）和主机（兼容 GitHub、GHE、GitLab、CNB 等）
- **自动探测默认分支**：未传 `-b` 时通过 `git ls-remote --symref` 自动识别 `main` / `master` / `develop` 等默认分支
- **上游安全隔离**：
  - `upstream` 的 `pushurl` 设为 `DISABLED`，防止误推上游
  - `upstream` 的 fetch refspec 收窄到单个默认分支（自动覆盖旧的多条 fetch 规则）
  - `upstream` 加 `--no-tags`，不拉上游 tag
  - 自动清理残留的其它 `upstream/*` 跟踪引用（含 `upstream/HEAD`）
  - 防呆校验 `origin` 与 `upstream` 不能指向同一仓库
- **支持反向接管（`--from-upstream`）**：把直接 `git clone` 的上游仓库一键转为 fork 协作模式，不切分支、不碰工作区未提交代码
- **内置跨平台安全同步（`fork-setup sync`）**：自动识别目标分支、保护未提交改动、绝不 `reset --hard` 静默丢提交
- **默认不污染全局配置**：
  - 默认只在当前仓库写入局部三角工作流配置：`remote.pushDefault=origin`、`push.default=current`、`push.autoSetupRemote=true`、`fetch.prune=true`
  - 仅在显式传 `--setup-global` 时按需写入 `~/.gitconfig`（`pull.rebase`、`rerere.enabled`、按 Git 版本自适应的 `merge.conflictStyle=zdiff3/diff3` 与 `alias.sync-main=!fork-setup sync`），且不会覆盖你已有的不同全局配置
- **支持预览与巡检**：`--dry-run` 只预览不落盘，`--check` 巡检当前仓库是否合规并返回退出码
- **GitHub CLI 集成**：目标为 GitHub 且检测到已登录 `gh` 时，自动执行 `gh repo set-default <上游仓库>`

## 安装与更新

### 方式一：一键脚本安装 / 更新（推荐，带 SHA256 校验）

**macOS / Linux**：

```bash
# CNB 源（默认）
curl -fsSL https://cnb.cool/znb/fork-setup/-/git/raw/main/scripts/install.sh | sh

# GitHub 源
curl -fsSL https://raw.githubusercontent.com/eryajf/fork-setup/main/scripts/install.sh | SOURCE=github sh
```

- 默认使用 CNB 源；如需从 GitHub 下载，通过 `SOURCE=github` 指定；
- 默认安装到 `~/.local/bin/fork-setup`（可通过 `INSTALL_DIR=/usr/local/bin` 覆盖，通过 `VERSION=v0.1.0` 指定版本）；
- macOS 默认 zsh 通常不包含 `~/.local/bin`，如提示找不到命令，请将 `export PATH="$HOME/.local/bin:$PATH"` 加到 `~/.zshrc`；
- **更新到最新版本**：直接重新执行同一条命令即可。

**Windows (PowerShell)**：

```powershell
# CNB 源（默认）
irm https://cnb.cool/znb/fork-setup/-/git/raw/main/scripts/install.ps1 | iex

# GitHub 源
$env:SOURCE="github"; irm https://raw.githubusercontent.com/eryajf/fork-setup/main/scripts/install.ps1 | iex
```

- 默认使用 CNB 源；如需从 GitHub 下载，设置 `$env:SOURCE="github"`；
- 默认安装到 `%LOCALAPPDATA%\fork-setup\bin\fork-setup.exe` 并自动加入用户 `PATH`；
- **更新到最新版本**：直接重新执行同一条命令即可。

### 方式二：手动下载 Releases

前往 [GitHub Releases](https://github.com/eryajf/fork-setup/releases) 或 [CNB Releases](https://cnb.cool/znb/fork-setup/-/releases) 下载对应平台压缩包（附 `checksums.txt` 校验文件），解压后将 `fork-setup`（Windows 为 `fork-setup.exe`）放入 `PATH` 即可。

### 方式三：Go 开发者通过 `go install`

```bash
go install github.com/eryajf/fork-setup/cmd/fork-setup@latest
```

验证安装：

```bash
fork-setup --version
```

## 用法

```text
用法:
  fork-setup [upstream] [仓库路径] [选项]
  fork-setup sync [仓库路径] [--dry-run]
  fork-setup version

参数:
  [upstream]                上游仓库，支持 owner/repo 或完整 URL；
                            省略时复用已有 upstream，或通过 gh 自动识别当前 fork 的上游
  [仓库路径]                默认当前目录

选项:
  -b, --branch <name>       指定上游默认分支（默认自动探测）
  --from-upstream [fork]    将直接 clone 的上游仓库转换为 fork 协作模式：
                            把原 origin 转为 upstream，并将 origin 指向你的 fork
                            （省略 fork 时借助 gh 查找或创建；可用 --from-upstream=<fork>）
  --setup-global            写入全局 git 配置与 sync-main 别名（不覆盖已有不同配置）
  --dry-run                 只预览将要执行的变更，不修改任何配置、引用或远端
  --check                   只检查当前仓库是否符合 fork 协作配置（合格返回 0，有差异返回 1）
  --version                 显示版本与构建信息
  -h, --help                显示帮助
```

### 示例

```bash
# 在 fork 仓库内直接运行：自动识别上游仓库与默认分支
cd ~/code/github/dbx
fork-setup

# 显式指定上游（自动沿用 origin 的 SSH / HTTPS 协议）
fork-setup t8y2/dbx

# 指定仓库路径
fork-setup t8y2/dbx ~/code/github/dbx

# 显式指定上游默认分支
fork-setup owner/repo -b master

# 原本直接 clone 了上游仓库，现在要转为 fork 协作模式
fork-setup --from-upstream                 # 借助 gh 查找或自动创建你的 fork
fork-setup --from-upstream=eryajf/dbx      # 显式指定自己的 fork（也可只写用户名 eryajf）

# 预览将要执行的变更，不修改任何内容
fork-setup --dry-run

# 巡检当前仓库配置是否合规
fork-setup --check

# 首次使用时顺带写入全局便利配置和 git sync-main 别名（不覆盖已有不同值）
fork-setup --setup-global

# 安全同步上游默认分支到本地与 fork
fork-setup sync
```

执行完会打印配置结果和验证信息，例如：

```text
===== 配置结果 =====
  origin	https://github.com/eryajf/dbx (fetch)
  origin	https://github.com/eryajf/dbx (push)
  upstream	https://github.com/t8y2/dbx.git (fetch)
  upstream	DISABLED (push)
  fetch refspec: +refs/heads/main:refs/remotes/upstream/main
  upstream tagOpt: --no-tags
  pushDefault: origin  (push.default=current)

===== 验证 =====
  refs/remotes/upstream:
    upstream/main
  main                     5e9616919
  origin/main              5e9616919
  upstream/main            5e9616919
```

## 配置之后怎么用

### 1. 同步上游默认分支到自己的 fork

```bash
fork-setup sync
# 如果执行过 fork-setup --setup-global，也等价于：
git sync-main
```

`fork-setup sync` 会自动读取当前仓库 `upstream` 跟踪的默认分支（兼容 `main`、`master`、`develop` 等）：

- 如果你正在开发其它特性分支：直接快进更新本地默认分支并推送到 `origin`，**不切换分支、不打断工作区**；
- 如果你当前就在默认分支上：先检查工作区干净，再 `--ff-only` 合并并推送到 `origin`（绝不执行 `reset --hard` 静默丢改动；本地若分叉会安全报错提示）。

### 2. 开新分支做 PR

```bash
git switch -c fix/xxx upstream/main
# ...修改并提交...
git push
gh pr create --fill
```

因为局部配置已写入 `remote.pushDefault=origin`、`push.default=current` 和 `push.autoSetupRemote=true`，直接 `git push` 就会推到你自己的 `origin/fix/xxx`，不会推到上游也不会报分支名不匹配。

### 3. PR 提交后同步上游最新代码（解冲突 / 变基）

```bash
git fetch upstream
git rebase upstream/main
git push --force-with-lease
```

### 4. PR 合并后清理本地分支

```bash
fork-setup sync
git switch main
git branch -d fix/xxx
```

若远端分支已在 GitHub 合并时自动删除，配合 `fetch.prune=true`，下次 `git fetch origin` 会自动清理本地失效的 `origin/fix/xxx` 引用。

### 5. 按需检出上游 PR 评审或续做

因为已配置 `gh repo set-default` 指向上游仓库，直接按 PR 编号即可检出：

```bash
gh pr checkout 123
```

### 6. 按需拉取单个上游 Tag（如排查发版 / `git bisect`）

`--no-tags` 仅禁止默认 `git fetch` 顺带拉取全量 tag，随时可以按需拉取单个 tag：

```bash
git fetch upstream tag v1.2.3 --no-tags
```

### 7. 单独巡检配置

```bash
fork-setup --check
```

## 发版与 CNB 同步

仓库已内置与 [CNB](https://cnb.cool/znb/fork-setup) 的全自动双向对齐流程：

- **代码与 Tag 自动同步**（[`.github/workflows/sync-to-cnb.yml`](.github/workflows/sync-to-cnb.yml)）：每次推送分支或 Tag 到 GitHub，自动同步到 CNB（也支持手动 `workflow_dispatch` 全量同步）。
- **发版与 Release 资产同步**（[`.github/workflows/release.yml`](.github/workflows/release.yml)）：推送语义化版本 tag 即可触发 GitHub Actions + GoReleaser 自动编译多端二进制并发布到 GitHub Releases，随后自动调用 `mpgrm` 将 Release 与全量构建包同步到 CNB Releases，并将本次同步的版本标记为 CNB latest：

```bash
git tag v0.1.0
git push origin v0.1.0
```

在 GitHub 仓库 `Settings -> Secrets and variables -> Actions` 中配置以下项即可启用 CNB 同步：

- Secrets：`CNB_USERNAME`、`CNB_TOKEN`（`CNB_TOKEN` 需要具备 `repo-release:rw` 权限，用于同步后将版本标记为 latest）
- Variables（可选）：`CNB_REPO`（默认 `znb/fork-setup`）

手动触发 `Release` workflow 时，可以通过 `set_latest` 开关控制是否把本次同步的版本设置为 CNB latest（默认开启）。

## 注意

- 默认只修改当前仓库的 `.git/config` 和 `refs/remotes/upstream/*` 引用，不会改动你的本地分支提交、工作区文件，也不会修改全局 `~/.gitconfig`（除非显式传入 `--setup-global`）。
- 如果在运行本工具之前已经把上游的大量历史 tag 拉进了本地，程序**不会**自动删除任何本地 tag——因为 Git 的 tag 不区分远端命名空间，自动删除存在误删你个人 tag 的风险；如需清理请手动核对后用 `git tag -d` 处理。
- 依赖：`git`，可选 `gh`（用于自动识别上游、`--from-upstream` 自动建 fork、设置默认仓库）。

## License

[Apache-2.0](./LICENSE)
