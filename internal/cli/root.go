package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/spf13/cobra"

	"github.com/eryajf/fork-setup/internal/urlnorm"
	"github.com/eryajf/fork-setup/internal/workflow"
)

const autoForkSentinel = "__auto__"

// BuildInfo carries release metadata injected at build time.
type BuildInfo struct {
	Version string
	Commit  string
	Date    string
}

func isExistingDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func looksLikeDir(p string) bool {
	if strings.Contains(p, "://") || strings.HasPrefix(p, "git@") {
		return false
	}
	return urlnorm.IsExplicitLocalPath(p) || isExistingDir(p)
}

// NewRootCmd constructs the Cobra root command for fork-setup.
func NewRootCmd(info BuildInfo, runner *workflow.Runner) *cobra.Command {
	if runner == nil {
		runner = workflow.NewRunner(os.Stdout, os.Stderr)
	}
	if info.Version == "" {
		info.Version = "dev"
	}

	var (
		branch          string
		fromUpstreamVal string
		setupGlobal     bool
		dryRun          bool
		checkMode       bool
	)

	rootCmd := &cobra.Command{
		Use:   "fork-setup [upstream] [仓库路径]",
		Short: "一键把 fork 仓库配置成「origin = 自己的 fork，upstream = 上游」协作模式",
		Long: `fork-setup — 一键把 fork 出来的 Git 仓库配置成「上游协作」模式（可重复执行，幂等）：
  - origin   指向你自己的 fork（默认不修改；--from-upstream 时切换为你的 fork）
  - upstream 指向上游仓库，且禁止 push（pushurl=DISABLED）
  - 只 fetch 上游的默认分支（自动探测，失败回退 main），不拉其它分支和 tag
  - 清理残留的其它 upstream/* 跟踪引用（含 upstream/HEAD）
  - 默认只写入当前仓库局部配置（pushDefault / push.default / autoSetupRemote / fetch.prune）
  - 传 --setup-global 时按需写入全局 git 配置与安全的 sync-main 别名
  - 目标为 GitHub 且装了 gh 时，自动把 gh 默认仓库指向上游`,
		Example: `  fork-setup                                # 自动识别上游与默认分支
  fork-setup t8y2/dbx                       # 按 origin 协议自动拼接上游地址
  fork-setup t8y2/dbx ~/code/github/dbx
  fork-setup t8y2/dbx -b master
  fork-setup --from-upstream                # 把直接 clone 的上游仓库转为 fork 协作模式
  fork-setup --from-upstream=eryajf/dbx     # 显式指定自己的 fork
  fork-setup --setup-global                 # 同时写入全局 git 便利配置与别名
  fork-setup --dry-run                      # 预览将要执行的变更
  fork-setup --check                        # 巡检当前仓库配置
  fork-setup sync                           # 安全同步上游默认分支到 fork`,
		SilenceUsage:  true,
		SilenceErrors: true,
		Version:       fmt.Sprintf("%s (commit: %s, built: %s)", info.Version, info.Commit, info.Date),
		Args:          cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			fromUpstream := cmd.Flags().Changed("from-upstream")
			branchSet := cmd.Flags().Changed("branch")

			if checkMode && dryRun {
				return errors.New("--check 与 --dry-run 不能同时使用")
			}
			if checkMode && fromUpstream {
				return errors.New("--check 与 --from-upstream 不能同时使用")
			}

			forkArg := ""
			if fromUpstream && fromUpstreamVal != autoForkSentinel {
				forkArg = strings.TrimSpace(fromUpstreamVal)
				if forkArg == "" {
					return errors.New("--from-upstream= 需要提供 fork 地址或 owner/repo")
				}
			}

			var upstreamArg, repoDir string
			if fromUpstream && forkArg == "" {
				// Support both `--from-upstream ~/repo` and `--from-upstream eryajf/dbx [~/repo]`.
				switch len(args) {
				case 0:
					repoDir = "."
				case 1:
					if looksLikeDir(args[0]) {
						repoDir = args[0]
					} else {
						forkArg = args[0]
						repoDir = "."
					}
				case 2:
					if looksLikeDir(args[1]) && !looksLikeDir(args[0]) {
						forkArg = args[0]
						repoDir = args[1]
					} else {
						upstreamArg = args[0]
						repoDir = args[1]
					}
				}
			} else {
				switch len(args) {
				case 0:
					repoDir = "."
				case 1:
					if looksLikeDir(args[0]) {
						repoDir = args[0]
					} else {
						upstreamArg = args[0]
						repoDir = "."
					}
				case 2:
					upstreamArg = args[0]
					repoDir = args[1]
				}
			}

			if checkMode {
				return runner.Check(workflow.CheckOptions{
					UpstreamArg: upstreamArg,
					RepoDir:     repoDir,
					Branch:      branch,
					BranchSet:   branchSet,
				})
			}

			return runner.Setup(workflow.SetupOptions{
				UpstreamArg:  upstreamArg,
				RepoDir:      repoDir,
				Branch:       branch,
				BranchSet:    branchSet,
				FromUpstream: fromUpstream,
				ForkArg:      forkArg,
				SetupGlobal:  setupGlobal,
				DryRun:       dryRun,
			})
		},
	}

	rootCmd.SetOut(runner.Out)
	rootCmd.SetErr(runner.Err)

	flags := rootCmd.Flags()
	flags.StringVarP(&branch, "branch", "b", "", "指定上游默认分支（默认自动探测）")
	flags.StringVar(&fromUpstreamVal, "from-upstream", "", "将直接 clone 的上游仓库转换为 fork 协作模式（可选 --from-upstream=<fork>）")
	flags.Lookup("from-upstream").NoOptDefVal = autoForkSentinel
	flags.BoolVar(&setupGlobal, "setup-global", false, "写入全局 git 配置与 sync-main 别名（不覆盖已有不同配置）")
	flags.BoolVar(&dryRun, "dry-run", false, "只预览将要执行的变更，不修改任何配置、引用或远端")
	flags.BoolVar(&checkMode, "check", false, "只检查当前仓库是否符合 fork 协作配置（合格返回 0，有差异返回 1）")

	rootCmd.AddCommand(newSyncCmd(runner))
	rootCmd.AddCommand(newVersionCmd(info, runner.Out))

	return rootCmd
}

func newSyncCmd(runner *workflow.Runner) *cobra.Command {
	var dryRun bool
	cmd := &cobra.Command{
		Use:   "sync [仓库路径]",
		Short: "安全同步上游默认分支到本地和 origin",
		Long: `安全同步上游默认分支到本地和 origin（兼容 main / master / develop 等任意默认分支）：
  - 当前不在默认分支时：直接快进更新本地默认分支并推送到 origin，不切换分支、不碰工作区
  - 当前在默认分支时：先检查工作区干净，再 --ff-only 合并并推送到 origin（绝不 reset --hard 丢改动）`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			repoDir := "."
			if len(args) == 1 {
				repoDir = args[0]
			}
			return runner.Sync(workflow.SyncOptions{
				RepoDir: repoDir,
				DryRun:  dryRun,
			})
		},
	}
	cmd.Flags().BoolVar(&dryRun, "dry-run", false, "只预览同步步骤，不执行修改")
	return cmd
}

func newVersionCmd(info BuildInfo, out io.Writer) *cobra.Command {
	return &cobra.Command{
		Use:   "version",
		Short: "显示版本与构建信息",
		Args:  cobra.NoArgs,
		Run: func(cmd *cobra.Command, args []string) {
			fmt.Fprintf(out, "fork-setup %s (commit: %s, built: %s)\n", info.Version, info.Commit, info.Date)
		},
	}
}
