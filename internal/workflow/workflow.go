package workflow

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/eryajf/fork-setup/internal/ghcmd"
	"github.com/eryajf/fork-setup/internal/gitcmd"
	"github.com/eryajf/fork-setup/internal/urlnorm"
)

// ExitCodeError represents a controlled non-zero exit status.
type ExitCodeError struct {
	Code   int
	Msg    string
	Silent bool
}

func (e *ExitCodeError) Error() string {
	return e.Msg
}

// Runner executes fork-setup workflows with injectable IO and gh client.
type Runner struct {
	Out io.Writer
	Err io.Writer
	GH  ghcmd.Client
}

// NewRunner returns a Runner backed by standard streams and the real gh CLI.
func NewRunner(out, errOut io.Writer) *Runner {
	if out == nil {
		out = os.Stdout
	}
	if errOut == nil {
		errOut = os.Stderr
	}
	return &Runner{
		Out: out,
		Err: errOut,
		GH:  ghcmd.New(),
	}
}

func (r *Runner) info(format string, args ...any) {
	fmt.Fprintf(r.Out, "==> "+format+"\n", args...)
}

func (r *Runner) warn(format string, args ...any) {
	fmt.Fprintf(r.Err, "提示: "+format+"\n", args...)
}

func (r *Runner) dry(format string, args ...any) {
	fmt.Fprintf(r.Out, "  [dry-run] "+format+"\n", args...)
}

// SetupOptions controls the main fork-setup flow.
type SetupOptions struct {
	UpstreamArg  string
	RepoDir      string
	Branch       string
	BranchSet    bool
	FromUpstream bool
	ForkArg      string
	SetupGlobal  bool
	DryRun       bool
}

// CheckOptions controls the read-only compliance check flow.
type CheckOptions struct {
	UpstreamArg string
	RepoDir     string
	Branch      string
	BranchSet   bool
}

// SyncOptions controls the `fork-setup sync` subcommand.
type SyncOptions struct {
	RepoDir string
	DryRun  bool
}

func openRepo(repoDir string) (*gitcmd.Client, string, string, error) {
	dir := repoDir
	if dir == "" {
		dir = "."
	}
	st, err := os.Stat(dir)
	if err != nil || !st.IsDir() {
		return nil, "", "", fmt.Errorf("目录不存在: %s", dir)
	}

	probe := gitcmd.New(dir)
	root, err := probe.RepoRoot()
	if err != nil {
		return nil, "", "", fmt.Errorf("不是 git 工作区仓库: %s", dir)
	}
	g := gitcmd.New(root)
	originURL, ok, err := g.RemoteURL("origin")
	if err != nil || !ok || originURL == "" {
		return nil, "", "", errors.New("仓库没有 origin 远端，请先确认仓库配置")
	}
	return g, root, originURL, nil
}

// Check verifies whether the target repository matches the fork collaboration conventions.
func (r *Runner) Check(opts CheckOptions) error {
	g, root, originURL, err := openRepo(opts.RepoDir)
	if err != nil {
		return err
	}

	r.info("仓库: %s", root)
	r.info("origin: %s", originURL)

	diffs := 0
	checkOK := func(format string, args ...any) {
		fmt.Fprintf(r.Out, "  [OK]   "+format+"\n", args...)
	}
	checkDiff := func(format string, args ...any) {
		fmt.Fprintf(r.Out, "  [DIFF] "+format+"\n", args...)
		diffs++
	}

	curUpstream, hasUpstream, _ := g.RemoteURL("upstream")
	switch {
	case !hasUpstream || curUpstream == "":
		checkDiff("缺少 upstream 远端")
	case urlnorm.NormalizeRepoID(originURL) == urlnorm.NormalizeRepoID(curUpstream):
		checkDiff("origin 与 upstream 指向同一仓库: %s", curUpstream)
	case opts.UpstreamArg != "":
		expected := urlnorm.ResolveRepoURL(opts.UpstreamArg, originURL)
		if urlnorm.NormalizeRepoID(curUpstream) == urlnorm.NormalizeRepoID(expected) {
			checkOK("upstream -> %s", curUpstream)
		} else {
			checkDiff("upstream 当前为 %s（期望: %s）", curUpstream, expected)
		}
	default:
		checkOK("upstream -> %s", curUpstream)
	}

	// Determine target branch for validation.
	checkBranch := opts.Branch
	if !opts.BranchSet {
		if b, ok := g.DetectConfiguredUpstreamBranch(); ok {
			checkBranch = b
		} else if curUpstream != "" {
			if b, ok := g.ProbeDefaultBranch(curUpstream); ok {
				checkBranch = b
			}
		}
		if checkBranch == "" {
			checkBranch = "main"
		}
	}

	// pushurl
	pushURLs := g.ConfigGetAll("", "remote.upstream.pushurl")
	if len(pushURLs) == 1 && pushURLs[0] == "DISABLED" {
		checkOK("upstream pushurl = DISABLED")
	} else {
		cur := "<未设置>"
		if len(pushURLs) > 0 {
			cur = strings.Join(pushURLs, ";")
		}
		checkDiff("upstream pushurl 当前为 '%s'（期望: DISABLED）", cur)
	}

	// fetch refspec
	expectedFetch := fmt.Sprintf("+refs/heads/%s:refs/remotes/upstream/%s", checkBranch, checkBranch)
	fetchSpecs := g.ConfigGetAll("", "remote.upstream.fetch")
	if len(fetchSpecs) == 1 && fetchSpecs[0] == expectedFetch {
		checkOK("remote.upstream.fetch = %s", expectedFetch)
	} else {
		cur := "<未设置>"
		if len(fetchSpecs) > 0 {
			cur = strings.Join(fetchSpecs, ";")
		}
		checkDiff("remote.upstream.fetch 不匹配（当前: %s，期望: %s）", cur, expectedFetch)
	}

	// tagOpt
	tagOpt, _ := g.ConfigGet("", "remote.upstream.tagOpt")
	if tagOpt == "--no-tags" {
		checkOK("remote.upstream.tagOpt = --no-tags")
	} else {
		if tagOpt == "" {
			tagOpt = "<未设置>"
		}
		checkDiff("remote.upstream.tagOpt 当前为 '%s'（期望: --no-tags）", tagOpt)
	}

	// Extra refs/remotes/upstream/*
	keepRef := "refs/remotes/upstream/" + checkBranch
	refs, _ := g.ForEachRef("refs/remotes/upstream", "%(refname)")
	var extraRefs []string
	for _, ref := range refs {
		if ref != keepRef {
			extraRefs = append(extraRefs, ref)
		}
	}
	if len(extraRefs) == 0 {
		checkOK("无多余的 refs/remotes/upstream/* 引用")
	} else {
		checkDiff("存在多余的 upstream 引用: %s", strings.Join(extraRefs, " "))
	}

	// Local repository configs
	localExpects := [][2]string{
		{"remote.pushDefault", "origin"},
		{"push.default", "current"},
		{"push.autoSetupRemote", "true"},
		{"fetch.prune", "true"},
	}
	for _, kv := range localExpects {
		cur, _ := g.ConfigGet("local", kv[0])
		if cur == kv[1] {
			checkOK("%s = %s (local)", kv[0], kv[1])
		} else {
			if cur == "" {
				cur = "<未设置>"
			}
			checkDiff("%s 当前局部值为 '%s'（期望: %s）", kv[0], cur, kv[1])
		}
	}

	// gh default repository check (only for GitHub hosts with authenticated gh)
	if curUpstream != "" && r.GH != nil {
		parsed := urlnorm.Parse(curUpstream)
		if r.GH.IsSupportedHost(parsed.Host) {
			ghResolved, _ := g.ConfigGet("local", "remote.upstream.gh-resolved")
			if ghResolved == "base" {
				checkOK("gh 默认仓库已指向 upstream")
			} else {
				if ghResolved == "" {
					ghResolved = "<未设置>"
				}
				checkDiff("gh 默认仓库尚未指向 upstream（remote.upstream.gh-resolved='%s'）", ghResolved)
			}
		}
	}

	fmt.Fprintln(r.Out)
	if diffs == 0 {
		r.info("检查通过：当前仓库已符合 fork 协作配置")
		return nil
	}
	fmt.Fprintf(r.Err, "检查发现 %d 项差异，可运行 fork-setup 自动修复。\n", diffs)
	return &ExitCodeError{Code: 1, Silent: true}
}

// Setup configures the repository for upstream fork collaboration.
func (r *Runner) Setup(opts SetupOptions) error {
	g, root, originURL, err := openRepo(opts.RepoDir)
	if err != nil {
		return err
	}

	r.info("仓库: %s", root)
	r.info("origin: %s", originURL)

	var (
		upstreamURL      string
		ghDetectedBranch string
		forkURL          string
		needGHFork       bool
		ghUser           string
		repoName         string
	)

	if opts.FromUpstream {
		if opts.UpstreamArg != "" {
			upstreamURL = urlnorm.ResolveRepoURL(opts.UpstreamArg, originURL)
			if urlnorm.NormalizeRepoID(originURL) != urlnorm.NormalizeRepoID(upstreamURL) {
				return fmt.Errorf("--from-upstream 要求当前 origin 指向上游仓库，但当前 origin (%s) 与指定 upstream (%s) 不一致", originURL, upstreamURL)
			}
		} else {
			upstreamURL = originURL
		}

		parsedUp := urlnorm.Parse(upstreamURL)
		repoName = urlnorm.RepoNameFromSlug(parsedUp.Slug)

		if opts.ForkArg != "" {
			st, statErr := os.Stat(opts.ForkArg)
			isDir := statErr == nil && st.IsDir()
			if !strings.Contains(opts.ForkArg, "/") && !strings.Contains(opts.ForkArg, ":") && !isDir {
				forkURL = urlnorm.BuildFromSlug(opts.ForkArg+"/"+repoName, upstreamURL)
			} else {
				forkURL = urlnorm.ResolveRepoURL(opts.ForkArg, upstreamURL)
			}
		} else {
			if r.GH == nil || !r.GH.IsSupportedHost(parsedUp.Host) {
				return errors.New("--from-upstream 省略 fork 参数时仅支持已登录 gh 的 GitHub 仓库；请显式指定 --from-upstream=<你的fork地址或owner/repo>")
			}
			ghUser, err = r.GH.CurrentUser(parsedUp.Host)
			if err != nil || ghUser == "" {
				return errors.New("无法通过 gh 获取当前登录用户名，请显式指定 --from-upstream=<你的fork>")
			}
			existingSlug, _ := r.GH.FindExistingFork(parsedUp.Host, ghUser, repoName, parsedUp.Slug)
			if existingSlug != "" {
				forkURL = urlnorm.BuildFromSlug(existingSlug, upstreamURL)
				r.info("已检测到你的 fork: %s", forkURL)
			} else {
				needGHFork = true
				forkURL = urlnorm.BuildFromSlug(ghUser+"/"+repoName, upstreamURL)
			}
		}

		if urlnorm.NormalizeRepoID(forkURL) == urlnorm.NormalizeRepoID(upstreamURL) {
			return fmt.Errorf("目标 fork (%s) 与上游仓库 (%s) 指向同一个仓库，无法转换", forkURL, upstreamURL)
		}
	} else {
		if opts.UpstreamArg != "" {
			upstreamURL = urlnorm.ResolveRepoURL(opts.UpstreamArg, originURL)
		} else if existing, ok, _ := g.RemoteURL("upstream"); ok && existing != "" {
			upstreamURL = existing
			r.info("复用已有 upstream: %s", upstreamURL)
		} else {
			parsedOrigin := urlnorm.Parse(originURL)
			if r.GH != nil && r.GH.IsSupportedHost(parsedOrigin.Host) && parsedOrigin.Slug != "" {
				pInfo, pErr := r.GH.RepoParentInfo(parsedOrigin.Host, parsedOrigin.Slug)
				if pErr == nil && pInfo != nil {
					if pInfo.IsFork && pInfo.ParentOwner != "" && pInfo.ParentName != "" {
						upstreamURL = urlnorm.BuildFromSlug(pInfo.ParentOwner+"/"+pInfo.ParentName, originURL)
						ghDetectedBranch = pInfo.DefaultBranch
						r.info("通过 gh 自动识别上游: %s", upstreamURL)
					} else if !pInfo.IsFork {
						return fmt.Errorf("当前 origin (%s) 不是 fork 仓库。如果你直接 clone 了上游仓库并准备协作，请运行: fork-setup --from-upstream", originURL)
					}
				}
			}
			if upstreamURL == "" {
				return errors.New("未指定 <upstream> 且无法自动识别（请传入 owner/repo 或完整 URL，--help 查看用法）")
			}
		}

		if urlnorm.NormalizeRepoID(originURL) == urlnorm.NormalizeRepoID(upstreamURL) {
			return fmt.Errorf("origin 与 upstream 指向同一个仓库 (%s)。如果你直接 clone 了上游仓库，请改用: fork-setup --from-upstream", upstreamURL)
		}
	}

	parsedUp := urlnorm.Parse(upstreamURL)

	// Determine default branch.
	branch := opts.Branch
	if !opts.BranchSet {
		if ghDetectedBranch != "" {
			branch = ghDetectedBranch
			r.info("自动识别上游默认分支: %s", branch)
		} else if probed, ok := g.ProbeDefaultBranch(upstreamURL); ok {
			branch = probed
			r.info("自动探测上游默认分支: %s", branch)
		} else {
			branch = "main"
			r.warn("无法探测上游默认分支，回退使用: %s（可用 -b 指定）", branch)
		}
	}

	// Execute --from-upstream origin switch.
	if opts.FromUpstream {
		if needGHFork {
			ghTarget := r.GH.RepoSpec(parsedUp.Host, parsedUp.Slug)
			if opts.DryRun {
				r.dry("gh repo fork %s --remote=false（创建或复用你的 fork -> %s）", ghTarget, forkURL)
			} else {
				r.info("正在通过 gh 创建你的 fork: %s ...", ghTarget)
				if err := r.GH.CreateFork(parsedUp.Host, ghTarget); err != nil {
					return fmt.Errorf("通过 gh 创建 fork 失败: %w", err)
				}
				if createdSlug, _ := r.GH.FindExistingFork(parsedUp.Host, ghUser, repoName, parsedUp.Slug); createdSlug != "" {
					forkURL = urlnorm.BuildFromSlug(createdSlug, upstreamURL)
				}
			}
		}

		if opts.DryRun {
			r.dry("git remote set-url origin %s", forkURL)
			r.dry("git fetch --prune origin")
			r.dry("如有本地 %s，将 tracking 指向 origin/%s", branch, branch)
		} else {
			if err := g.SetRemoteURL("origin", forkURL); err != nil {
				return err
			}
			originURL = forkURL
			r.info("已将 origin 切换为你的 fork: %s", originURL)
			if out, err := g.Fetch("--prune", "origin"); err != nil {
				if out != "" {
					fmt.Fprintln(r.Err, out)
				}
				return errors.New("拉取 fork (origin) 失败，请确认你的 fork 已就绪且具备访问权限")
			}
			if g.RefExists("refs/heads/"+branch) && g.RefExists("refs/remotes/origin/"+branch) {
				_ = g.SetBranchUpstream(branch, "origin/"+branch)
			}
		}
	}

	// Configure upstream remote.
	if _, hasUp, _ := g.RemoteURL("upstream"); hasUp {
		if opts.DryRun {
			r.dry("git remote set-url upstream %s", upstreamURL)
		} else {
			if err := g.SetRemoteURL("upstream", upstreamURL); err != nil {
				return err
			}
			r.info("upstream 已存在，更新地址为 %s", upstreamURL)
		}
	} else {
		if opts.DryRun {
			r.dry("git remote add upstream %s", upstreamURL)
		} else {
			if err := g.AddRemote("upstream", upstreamURL); err != nil {
				return err
			}
			r.info("已添加 upstream -> %s", upstreamURL)
		}
	}

	fetchRefspec := fmt.Sprintf("+refs/heads/%s:refs/remotes/upstream/%s", branch, branch)
	type configOp struct {
		desc       string
		replaceAll bool
		key, val   string
	}
	repoConfigs := []configOp{
		{"git config --replace-all remote.upstream.pushurl DISABLED", true, "remote.upstream.pushurl", "DISABLED"},
		{"git config --replace-all remote.upstream.fetch " + fetchRefspec, true, "remote.upstream.fetch", fetchRefspec},
		{"git config remote.upstream.tagOpt --no-tags", false, "remote.upstream.tagOpt", "--no-tags"},
		{"git config remote.pushDefault origin", false, "remote.pushDefault", "origin"},
		{"git config push.default current", false, "push.default", "current"},
		{"git config push.autoSetupRemote true", false, "push.autoSetupRemote", "true"},
		{"git config fetch.prune true", false, "fetch.prune", "true"},
	}
	for _, op := range repoConfigs {
		if opts.DryRun {
			r.dry("%s", op.desc)
			continue
		}
		if op.replaceAll {
			if err := g.ConfigReplaceAll("local", op.key, op.val); err != nil {
				return err
			}
		} else {
			if err := g.ConfigSet("local", op.key, op.val); err != nil {
				return err
			}
		}
	}

	// Fetch upstream before pruning stale upstream/* refs.
	if opts.DryRun {
		r.dry("git fetch --no-tags upstream")
	} else {
		r.info("拉取上游 %s ...", branch)
		out, err := g.Fetch("--no-tags", "upstream")
		if err != nil {
			if out != "" {
				fmt.Fprintln(r.Err, out)
			}
			return fmt.Errorf("拉取上游分支 %s 失败（请检查网络、权限或用 -b 指定正确分支）", branch)
		}
		if out != "" {
			lines := strings.Split(strings.ReplaceAll(out, "\r\n", "\n"), "\n")
			if len(lines) > 5 {
				lines = lines[len(lines)-5:]
			}
			for _, line := range lines {
				if line != "" {
					fmt.Fprintln(r.Out, line)
				}
			}
		}
	}

	// Clean stale refs/remotes/upstream/* (including symrefs like upstream/HEAD).
	keepRef := "refs/remotes/upstream/" + branch
	refs, _ := g.ForEachRef("refs/remotes/upstream", "%(refname)")
	for _, ref := range refs {
		if ref == keepRef {
			continue
		}
		if opts.DryRun {
			r.dry("git update-ref --no-deref -d %s", ref)
		} else {
			if err := g.DeleteRefNoDeref(ref); err != nil {
				return err
			}
		}
	}

	// Optional global git configuration (--setup-global).
	if opts.SetupGlobal {
		globalWritten := 0
		setGlobalIfUnset := func(key, val string) error {
			existing, ok := g.ConfigGet("global", key)
			if ok && existing == val {
				return nil
			}
			if ok && existing != "" {
				r.warn("全局配置 %s 已有值 (%s)，保留未覆盖（推荐值: %s）", key, existing, val)
				return nil
			}
			if opts.DryRun {
				r.dry("git config --global %s %s", key, val)
				return nil
			}
			if err := g.ConfigSet("global", key, val); err != nil {
				return err
			}
			globalWritten++
			return nil
		}

		if err := setGlobalIfUnset("pull.rebase", "true"); err != nil {
			return err
		}
		if err := setGlobalIfUnset("rerere.enabled", "true"); err != nil {
			return err
		}
		if ge, ver := g.VersionGE(2, 35); ge {
			if err := setGlobalIfUnset("merge.conflictStyle", "zdiff3"); err != nil {
				return err
			}
		} else {
			r.warn("当前 %s 低于 2.35，merge.conflictStyle 使用 diff3 替代 zdiff3", ver)
			if err := setGlobalIfUnset("merge.conflictStyle", "diff3"); err != nil {
				return err
			}
		}
		if err := setGlobalIfUnset("alias.sync-main", "!fork-setup sync"); err != nil {
			return err
		}

		if !opts.DryRun {
			if globalWritten > 0 {
				r.info("已写入 %d 项全局 git 配置（pull.rebase / rerere / conflictStyle / alias.sync-main）", globalWritten)
			} else {
				r.info("全局 git 配置已就绪，无需新增")
			}
		}
	}

	// Set gh default repository for GitHub hosts.
	if r.GH != nil && parsedUp.Host != "" && r.GH.IsSupportedHost(parsedUp.Host) {
		ghTarget := r.GH.RepoSpec(parsedUp.Host, parsedUp.Slug)
		if opts.DryRun {
			r.dry("gh repo set-default %s", ghTarget)
		} else {
			if err := r.GH.SetDefault(root, ghTarget); err != nil {
				r.warn("gh repo set-default %s 未成功: %v", ghTarget, err)
			} else {
				r.info("gh 默认仓库 -> %s", ghTarget)
			}
		}
	} else if strings.EqualFold(parsedUp.Host, "github.com") {
		r.warn("未检测到可用的 gh 登录态，跳过 gh 默认仓库设置")
	}

	if opts.DryRun {
		fmt.Fprintln(r.Out)
		r.info("dry-run 预览完成，未执行任何修改。")
		return nil
	}

	// Summary & verification output.
	fmt.Fprintln(r.Out)
	fmt.Fprintln(r.Out, "===== 配置结果 =====")
	if rv, err := g.RemotesVerbose(); err == nil {
		for _, line := range strings.Split(strings.ReplaceAll(rv, "\r\n", "\n"), "\n") {
			if line != "" {
				fmt.Fprintf(r.Out, "  %s\n", line)
			}
		}
	}
	fetchAll := g.ConfigGetAll("", "remote.upstream.fetch")
	tagOpt, _ := g.ConfigGet("", "remote.upstream.tagOpt")
	pushDefault, _ := g.ConfigGet("", "remote.pushDefault")
	pushMode, _ := g.ConfigGet("", "push.default")
	fmt.Fprintf(r.Out, "  fetch refspec: %s\n", strings.Join(fetchAll, " "))
	fmt.Fprintf(r.Out, "  upstream tagOpt: %s\n", tagOpt)
	fmt.Fprintf(r.Out, "  pushDefault: %s  (push.default=%s)\n", pushDefault, pushMode)

	fmt.Fprintln(r.Out)
	fmt.Fprintln(r.Out, "===== 验证 =====")
	fmt.Fprintln(r.Out, "  refs/remotes/upstream:")
	shortRefs, _ := g.ForEachRef("refs/remotes/upstream", "%(refname:short)")
	for _, sr := range shortRefs {
		fmt.Fprintf(r.Out, "    %s\n", sr)
	}
	for _, b := range []string{branch, "origin/" + branch, "upstream/" + branch} {
		sha, ok := g.RevParseShort(b)
		if !ok {
			sha = "(不存在)"
		}
		fmt.Fprintf(r.Out, "  %-24s %s\n", b, sha)
	}

	fmt.Fprintln(r.Out)
	if _, ok := g.ConfigGet("global", "alias.sync-main"); ok {
		fmt.Fprintln(r.Out, "之后同步上游: fork-setup sync  （或 git sync-main）")
	} else {
		fmt.Fprintln(r.Out, "之后同步上游: fork-setup sync")
		fmt.Fprintln(r.Out, "（如需安装全局 git sync-main 别名与协作偏好，可运行: fork-setup --setup-global）")
	}

	return nil
}

// Sync safely fast-forwards the tracked default branch from upstream and pushes it to origin.
func (r *Runner) Sync(opts SyncOptions) error {
	g, root, _, err := openRepo(opts.RepoDir)
	if err != nil {
		return err
	}
	if _, hasUp, _ := g.RemoteURL("upstream"); !hasUp {
		return errors.New("仓库没有 upstream 远端，请先运行 fork-setup")
	}

	branch, ok := g.DetectConfiguredUpstreamBranch()
	if !ok {
		branch = "main"
	}

	r.info("仓库: %s（同步分支: %s）", root, branch)

	cur, onBranch := g.CurrentBranch()
	if opts.DryRun {
		r.dry("git fetch --no-tags upstream")
		if onBranch && cur == branch {
			r.dry("检查工作区干净后执行 git merge --ff-only upstream/%s", branch)
		} else {
			r.dry("当前分支为 %s，不切换分支，直接快进更新本地 %s -> upstream/%s", branchDisplay(cur, onBranch), branch, branch)
		}
		r.dry("git push origin %s", branch)
		r.info("dry-run 预览完成，未执行任何修改。")
		return nil
	}

	if out, err := g.Fetch("--no-tags", "upstream"); err != nil {
		if out != "" {
			fmt.Fprintln(r.Err, out)
		}
		return fmt.Errorf("拉取上游 %s 失败: %w", branch, err)
	}

	if onBranch && cur == branch {
		if !g.IsWorkingTreeClean() {
			return errors.New("工作区有未提交改动，已中止同步（请先 stash 或 commit）")
		}
		if out, err := g.MergeFFOnly("upstream/" + branch); err != nil {
			if out != "" {
				fmt.Fprintln(r.Err, out)
			}
			return fmt.Errorf("本地 %s 无法快进合并 upstream/%s（可能已分叉，请手动处理）", branch, branch)
		}
	} else {
		src := "refs/remotes/upstream/" + branch
		dst := "refs/heads/" + branch
		if out, err := g.FastForwardLocalBranch(src, dst); err != nil {
			if out != "" {
				fmt.Fprintln(r.Err, out)
			}
			return fmt.Errorf("本地 %s 与 upstream/%s 已分叉，已中止同步（请手动处理）", branch, branch)
		}
	}

	if out, err := g.Push("origin", branch); err != nil {
		if out != "" {
			fmt.Fprintln(r.Err, out)
		}
		return fmt.Errorf("推送 %s 到 origin 失败: %w", branch, err)
	}

	sha, _ := g.RevParseShort(branch)
	r.info("同步完成: %s / origin/%s -> %s", branch, branch, sha)
	return nil
}

func branchDisplay(cur string, onBranch bool) string {
	if !onBranch || cur == "" {
		return "(detached HEAD)"
	}
	return cur
}
