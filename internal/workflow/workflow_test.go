package workflow

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/eryajf/fork-setup/internal/ghcmd"
	"github.com/eryajf/fork-setup/internal/gitcmd"
)

type fakeGH struct {
	supportedHosts map[string]bool
	user           string
	parentInfo     *ghcmd.ParentInfo
	existingFork   string
	forkCreated    bool
	defaultSetTo   string
}

func (f *fakeGH) IsSupportedHost(host string) bool {
	return f.supportedHosts[strings.ToLower(host)]
}

func (f *fakeGH) RepoSpec(host, slug string) string {
	if strings.EqualFold(host, "github.com") || host == "" {
		return slug
	}
	return host + "/" + slug
}

func (f *fakeGH) CurrentUser(host string) (string, error) {
	if f.user == "" {
		return "", errors.New("no user")
	}
	return f.user, nil
}

func (f *fakeGH) RepoParentInfo(host, slug string) (*ghcmd.ParentInfo, error) {
	if f.parentInfo == nil {
		return nil, errors.New("no parent")
	}
	return f.parentInfo, nil
}

func (f *fakeGH) FindExistingFork(host, user, repoName, upstreamSlug string) (string, error) {
	return f.existingFork, nil
}

func (f *fakeGH) CreateFork(host, spec string) error {
	f.forkCreated = true
	return nil
}

func (f *fakeGH) SetDefault(dir, spec string) error {
	f.defaultSetTo = spec
	return nil
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v in %q failed: %v\n%s", args, dir, err, string(out))
	}
	return strings.TrimSpace(string(out))
}

type testEnv struct {
	home         string
	upstreamBare string
	forkBare     string
	seedDir      string
}

func setupIsolatedGitEnv(t *testing.T) testEnv {
	t.Helper()
	tmp := t.TempDir()
	home := filepath.Join(tmp, "home")
	if err := os.MkdirAll(home, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_AUTHOR_NAME", "Test User")
	t.Setenv("GIT_AUTHOR_EMAIL", "test@example.com")
	t.Setenv("GIT_COMMITTER_NAME", "Test User")
	t.Setenv("GIT_COMMITTER_EMAIL", "test@example.com")

	upstreamBare := filepath.Join(tmp, "upstream.git")
	forkBare := filepath.Join(tmp, "fork.git")
	seedDir := filepath.Join(tmp, "seed")

	runGit(t, "", "init", "--bare", "-b", "master", upstreamBare)
	runGit(t, "", "clone", upstreamBare, seedDir)
	if err := os.WriteFile(filepath.Join(seedDir, "file.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, seedDir, "add", "file.txt")
	runGit(t, seedDir, "commit", "-m", "init")
	runGit(t, seedDir, "tag", "v1.0.0")
	runGit(t, seedDir, "push", "-u", "origin", "master", "--tags")
	runGit(t, seedDir, "switch", "-c", "extra-branch")
	if err := os.WriteFile(filepath.Join(seedDir, "extra.txt"), []byte("extra\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, seedDir, "add", "extra.txt")
	runGit(t, seedDir, "commit", "-m", "extra")
	runGit(t, seedDir, "push", "-u", "origin", "extra-branch")
	runGit(t, seedDir, "switch", "master")

	runGit(t, "", "clone", "--bare", upstreamBare, forkBare)

	return testEnv{
		home:         home,
		upstreamBare: upstreamBare,
		forkBare:     forkBare,
		seedDir:      seedDir,
	}
}

func newTestRunner(gh ghcmd.Client) (*Runner, *bytes.Buffer, *bytes.Buffer) {
	var out, errBuf bytes.Buffer
	return &Runner{Out: &out, Err: &errBuf, GH: gh}, &out, &errBuf
}

func TestSetupCheckSyncAndTriangularWorkflow(t *testing.T) {
	env := setupIsolatedGitEnv(t)
	w1 := filepath.Join(t.TempDir(), "work1")
	runGit(t, "", "clone", env.forkBare, w1)
	// Remove tag cloned from fork to confirm upstream fetch --no-tags does not re-introduce tags.
	runGit(t, w1, "tag", "-d", "v1.0.0")

	// 1. --dry-run detects master without modifying repo.
	r, out, _ := newTestRunner(&fakeGH{})
	if err := r.Setup(SetupOptions{UpstreamArg: env.upstreamBare, RepoDir: w1, DryRun: true}); err != nil {
		t.Fatalf("dry-run failed: %v", err)
	}
	if !strings.Contains(out.String(), "自动探测上游默认分支: master") {
		t.Fatalf("expected master probe in output, got:\n%s", out.String())
	}
	if _, ok, _ := gitcmd.New(w1).RemoteURL("upstream"); ok {
		t.Fatalf("dry-run should not add upstream remote")
	}

	// 2. Real setup configures local-only configs, narrow refspec, --no-tags, and doesn't touch global gitconfig.
	r, out, _ = newTestRunner(&fakeGH{})
	if err := r.Setup(SetupOptions{UpstreamArg: env.upstreamBare, RepoDir: w1}); err != nil {
		t.Fatalf("setup failed: %v", err)
	}
	if !strings.Contains(out.String(), "origin/master") {
		t.Fatalf("expected dynamic branch in verification output, got:\n%s", out.String())
	}
	g := gitcmd.New(w1)
	if got := g.ConfigGetAll("", "remote.upstream.fetch"); len(got) != 1 || got[0] != "+refs/heads/master:refs/remotes/upstream/master" {
		t.Fatalf("unexpected fetch refspec: %v", got)
	}
	if got := g.ConfigGetAll("", "remote.upstream.pushurl"); len(got) != 1 || got[0] != "DISABLED" {
		t.Fatalf("unexpected pushurl: %v", got)
	}
	if tags := runGit(t, w1, "tag", "-l"); tags != "" {
		t.Fatalf("expected no tags fetched, got: %q", tags)
	}
	if _, err := os.Stat(filepath.Join(env.home, ".gitconfig")); err == nil {
		t.Fatalf("expected no global .gitconfig written without --setup-global")
	}

	// 3. Symref upstream/HEAD + multiple fetch/pushurl + zero-arg reuse idempotency.
	runGit(t, w1, "symbolic-ref", "refs/remotes/upstream/HEAD", "refs/remotes/upstream/master")
	runGit(t, w1, "update-ref", "refs/remotes/upstream/stale", runGit(t, w1, "rev-parse", "HEAD"))
	runGit(t, w1, "config", "--add", "remote.upstream.fetch", "+refs/heads/extra-branch:refs/remotes/upstream/extra-branch")
	runGit(t, w1, "config", "--add", "remote.upstream.pushurl", "https://example.com/extra.git")

	r, out, _ = newTestRunner(&fakeGH{})
	if err := r.Setup(SetupOptions{RepoDir: w1}); err != nil {
		t.Fatalf("idempotent zero-arg setup failed: %v", err)
	}
	if !strings.Contains(out.String(), "复用已有 upstream") {
		t.Fatalf("expected reuse message, got:\n%s", out.String())
	}
	refs, err := g.ForEachRef("refs/remotes/upstream", "%(refname:short)")
	if err != nil || len(refs) != 1 || refs[0] != "upstream/master" {
		t.Fatalf("expected only upstream/master after cleanup, got: %v (err=%v)", refs, err)
	}

	// 4. --check passes from subdirectory, fails on drift, passes after re-setup.
	subDir := filepath.Join(w1, "a", "b")
	if err := os.MkdirAll(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	r, _, _ = newTestRunner(&fakeGH{})
	if err := r.Check(CheckOptions{RepoDir: subDir}); err != nil {
		t.Fatalf("expected check pass from subdir, got: %v", err)
	}

	runGit(t, w1, "config", "--unset", "push.default")
	r, out, _ = newTestRunner(&fakeGH{})
	if err := r.Check(CheckOptions{RepoDir: w1}); err == nil {
		t.Fatalf("expected check failure when push.default unset")
	} else if !strings.Contains(out.String(), "[DIFF]") {
		t.Fatalf("expected [DIFF] in check output, got:\n%s", out.String())
	}

	r, _, _ = newTestRunner(&fakeGH{})
	if err := r.Setup(SetupOptions{RepoDir: w1}); err != nil {
		t.Fatalf("re-setup failed: %v", err)
	}
	if err := r.Check(CheckOptions{RepoDir: w1}); err != nil {
		t.Fatalf("expected check pass after re-setup: %v", err)
	}

	// 5. Triangular workflow: switch -c from upstream/master, plain `git push` pushes to origin.
	runGit(t, w1, "switch", "-c", "fix/triangular", "upstream/master")
	if err := os.WriteFile(filepath.Join(w1, "fix.txt"), []byte("fix\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, w1, "add", "fix.txt")
	runGit(t, w1, "commit", "-m", "fix")
	runGit(t, w1, "push")
	runGit(t, "", "--git-dir="+env.forkBare, "rev-parse", "--verify", "refs/heads/fix/triangular")
	if cmd := exec.Command("git", "--git-dir="+env.upstreamBare, "rev-parse", "--verify", "refs/heads/fix/triangular"); cmd.Run() == nil {
		t.Fatalf("branch should not be pushed to upstream")
	}
	if cmd := exec.Command("git", "-C", w1, "push", "upstream", "fix/triangular"); cmd.Run() == nil {
		t.Fatalf("push to upstream should be blocked by DISABLED")
	}

	// 6. Same-repo guard.
	r, _, _ = newTestRunner(&fakeGH{})
	if err := r.Setup(SetupOptions{UpstreamArg: env.forkBare, RepoDir: w1}); err == nil || !strings.Contains(err.Error(), "--from-upstream") {
		t.Fatalf("expected same-repo guard error mentioning --from-upstream, got: %v", err)
	}

	// 7. --setup-global preserves existing differing global config and writes `!fork-setup sync`.
	runGit(t, "", "config", "--global", "pull.rebase", "false")
	r, _, errBuf := newTestRunner(&fakeGH{})
	if err := r.Setup(SetupOptions{RepoDir: w1, SetupGlobal: true}); err != nil {
		t.Fatalf("--setup-global failed: %v", err)
	}
	if !strings.Contains(errBuf.String(), "保留未覆盖") {
		t.Fatalf("expected warning about preserving pull.rebase, got:\n%s", errBuf.String())
	}
	if v, _ := g.ConfigGet("global", "pull.rebase"); v != "false" {
		t.Fatalf("expected pull.rebase to stay false, got %q", v)
	}
	if v, _ := g.ConfigGet("global", "alias.sync-main"); v != "!fork-setup sync" {
		t.Fatalf("expected alias.sync-main = !fork-setup sync, got %q", v)
	}

	// 8. `fork-setup sync` tests across feature branch + dirty tree, master + dirty tree, clean master, diverged master.
	if err := os.WriteFile(filepath.Join(env.seedDir, "file.txt"), []byte("v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, env.seedDir, "add", "file.txt")
	runGit(t, env.seedDir, "commit", "-m", "v2")
	runGit(t, env.seedDir, "push", "origin", "master")

	// 8a: On feature branch with dirty worktree -> sync fast-forwards master & fork without switching or losing dirty changes.
	if err := os.WriteFile(filepath.Join(w1, "fix.txt"), []byte("dirty-in-feature\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, _, _ = newTestRunner(&fakeGH{})
	if err := r.Sync(SyncOptions{RepoDir: w1}); err != nil {
		t.Fatalf("sync on feature branch failed: %v", err)
	}
	upSHA := runGit(t, "", "--git-dir="+env.upstreamBare, "rev-parse", "master")
	if got := runGit(t, w1, "rev-parse", "master"); got != upSHA {
		t.Fatalf("expected local master=%s, got %s", upSHA, got)
	}
	if got := runGit(t, "", "--git-dir="+env.forkBare, "rev-parse", "master"); got != upSHA {
		t.Fatalf("expected fork master=%s, got %s", upSHA, got)
	}
	if cur, _ := g.CurrentBranch(); cur != "fix/triangular" {
		t.Fatalf("expected to stay on fix/triangular, got %s", cur)
	}
	if b, _ := os.ReadFile(filepath.Join(w1, "fix.txt")); !strings.Contains(string(b), "dirty-in-feature") {
		t.Fatalf("dirty file was lost: %q", string(b))
	}

	// 8b: On master with dirty worktree -> sync safely aborts.
	if err := os.WriteFile(filepath.Join(env.seedDir, "file.txt"), []byte("v3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, env.seedDir, "add", "file.txt")
	runGit(t, env.seedDir, "commit", "-m", "v3")
	runGit(t, env.seedDir, "push", "origin", "master")

	runGit(t, w1, "checkout", "--", "fix.txt")
	runGit(t, w1, "switch", "master")
	if err := os.WriteFile(filepath.Join(w1, "file.txt"), []byte("dirty-on-master\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, _, _ = newTestRunner(&fakeGH{})
	if err := r.Sync(SyncOptions{RepoDir: w1}); err == nil || !strings.Contains(err.Error(), "工作区有未提交改动") {
		t.Fatalf("expected dirty worktree error on master, got: %v", err)
	}
	if b, _ := os.ReadFile(filepath.Join(w1, "file.txt")); !strings.Contains(string(b), "dirty-on-master") {
		t.Fatalf("dirty master file should be preserved")
	}

	// 8c: Clean master -> sync fast-forwards cleanly.
	runGit(t, w1, "checkout", "--", "file.txt")
	if err := r.Sync(SyncOptions{RepoDir: w1}); err != nil {
		t.Fatalf("clean master sync failed: %v", err)
	}
	upSHA3 := runGit(t, "", "--git-dir="+env.upstreamBare, "rev-parse", "master")
	if got := runGit(t, w1, "rev-parse", "master"); got != upSHA3 {
		t.Fatalf("expected local master=%s, got %s", upSHA3, got)
	}

	// 8d: Diverged local master -> sync refuses safely.
	if err := os.WriteFile(filepath.Join(w1, "local.txt"), []byte("local-only\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, w1, "add", "local.txt")
	runGit(t, w1, "commit", "-m", "local divergence")
	runGit(t, w1, "switch", "fix/triangular")
	if err := r.Sync(SyncOptions{RepoDir: w1}); err == nil || !strings.Contains(err.Error(), "分叉") {
		t.Fatalf("expected divergence error, got: %v", err)
	}
}

func TestFromUpstreamPreservesBranchAndWorktree(t *testing.T) {
	env := setupIsolatedGitEnv(t)
	w2 := filepath.Join(t.TempDir(), "work2")
	runGit(t, "", "clone", env.upstreamBare, w2)
	runGit(t, w2, "switch", "-c", "wip/local-change")
	if err := os.WriteFile(filepath.Join(w2, "file.txt"), []byte("uncommitted-wip\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// Dry-run does not mutate origin.
	r, out, _ := newTestRunner(&fakeGH{})
	if err := r.Setup(SetupOptions{FromUpstream: true, ForkArg: env.forkBare, RepoDir: w2, DryRun: true}); err != nil {
		t.Fatalf("from-upstream dry-run failed: %v", err)
	}
	if !strings.Contains(out.String(), "git remote set-url origin "+env.forkBare) {
		t.Fatalf("expected origin switch preview, got:\n%s", out.String())
	}
	if cur, _, _ := gitcmd.New(w2).RemoteURL("origin"); cur != env.upstreamBare {
		t.Fatalf("dry-run mutated origin to %s", cur)
	}

	// Actual run switches origin to fork, sets upstream to original origin, keeps branch & dirty tree intact.
	r, _, _ = newTestRunner(&fakeGH{})
	if err := r.Setup(SetupOptions{FromUpstream: true, ForkArg: env.forkBare, RepoDir: w2}); err != nil {
		t.Fatalf("from-upstream failed: %v", err)
	}
	g := gitcmd.New(w2)
	if cur, _, _ := g.RemoteURL("origin"); cur != env.forkBare {
		t.Fatalf("expected origin=%s, got %s", env.forkBare, cur)
	}
	if cur, _, _ := g.RemoteURL("upstream"); cur != env.upstreamBare {
		t.Fatalf("expected upstream=%s, got %s", env.upstreamBare, cur)
	}
	if cur, _ := g.CurrentBranch(); cur != "wip/local-change" {
		t.Fatalf("expected current branch wip/local-change, got %s", cur)
	}
	if b, _ := os.ReadFile(filepath.Join(w2, "file.txt")); !strings.Contains(string(b), "uncommitted-wip") {
		t.Fatalf("worktree change lost: %q", string(b))
	}
	if up := runGit(t, w2, "rev-parse", "--abbrev-ref", "master@{upstream}"); up != "origin/master" {
		t.Fatalf("expected master upstream origin/master, got %s", up)
	}
	if err := r.Check(CheckOptions{RepoDir: w2}); err != nil {
		t.Fatalf("check failed after --from-upstream: %v", err)
	}
}

func TestGHAutoDetectionAndProtocolInheritanceDryRun(t *testing.T) {
	setupIsolatedGitEnv(t)
	w := filepath.Join(t.TempDir(), "ghrepo")
	runGit(t, "", "init", "-b", "main", w)
	runGit(t, w, "remote", "add", "origin", "git@github.com:eryajf/dbx.git")

	gh := &fakeGH{
		supportedHosts: map[string]bool{"github.com": true},
		parentInfo: &ghcmd.ParentInfo{
			IsFork:        true,
			ParentOwner:   "t8y2",
			ParentName:    "dbx",
			DefaultBranch: "develop",
		},
	}

	r, out, _ := newTestRunner(gh)
	if err := r.Setup(SetupOptions{RepoDir: w, DryRun: true}); err != nil {
		t.Fatalf("gh auto-detect dry-run failed: %v", err)
	}
	got := out.String()
	for _, want := range []string{
		"git remote add upstream git@github.com:t8y2/dbx.git",
		"自动识别上游默认分支: develop",
		"+refs/heads/develop:refs/remotes/upstream/develop",
		"gh repo set-default t8y2/dbx",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("expected %q in output:\n%s", want, got)
		}
	}

	// When origin is not a fork, zero-arg setup guides user to --from-upstream.
	gh.parentInfo = &ghcmd.ParentInfo{IsFork: false}
	r, _, _ = newTestRunner(gh)
	if err := r.Setup(SetupOptions{RepoDir: w, DryRun: true}); err == nil || !strings.Contains(err.Error(), "--from-upstream") {
		t.Fatalf("expected --from-upstream guidance when origin is not a fork, got: %v", err)
	}
}
