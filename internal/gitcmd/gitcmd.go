package gitcmd

import (
	"bytes"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
)

// Client wraps git CLI invocations for a target working directory.
type Client struct {
	Dir string
}

// New creates a git client bound to dir (empty uses the current working directory).
func New(dir string) *Client {
	return &Client{Dir: dir}
}

func (c *Client) command(args ...string) *exec.Cmd {
	cmd := exec.Command("git", args...)
	if c.Dir != "" {
		cmd.Dir = c.Dir
	}
	return cmd
}

// Run executes git and returns trimmed stdout. On error, stderr/stdout is included.
func (c *Client) Run(args ...string) (string, error) {
	cmd := c.command(args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg != "" {
			return strings.TrimSpace(stdout.String()), fmt.Errorf("git %s: %s", strings.Join(args, " "), msg)
		}
		return strings.TrimSpace(stdout.String()), fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(stdout.String()), nil
}

// RunCombined executes git and returns combined stdout+stderr output.
func (c *Client) RunCombined(args ...string) (string, error) {
	cmd := c.command(args...)
	out, err := cmd.CombinedOutput()
	return strings.TrimSpace(string(out)), err
}

// RepoRoot verifies Dir is inside a Git working tree and returns the repository root path.
func (c *Client) RepoRoot() (string, error) {
	inside, err := c.Run("rev-parse", "--is-inside-work-tree")
	if err != nil || inside != "true" {
		return "", errors.New("not inside a git working tree")
	}
	return c.Run("rev-parse", "--show-toplevel")
}

// RemoteURL returns the fetch URL of remote name and whether it exists.
func (c *Client) RemoteURL(name string) (string, bool, error) {
	out, err := c.Run("remote", "get-url", name)
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) || strings.Contains(err.Error(), "No such remote") {
			return "", false, nil
		}
		// git remote get-url exits non-zero when remote does not exist
		return "", false, nil
	}
	return out, true, nil
}

// RemotesVerbose returns the output of `git remote -v`.
func (c *Client) RemotesVerbose() (string, error) {
	return c.Run("remote", "-v")
}

// AddRemote adds a new remote.
func (c *Client) AddRemote(name, url string) error {
	_, err := c.Run("remote", "add", name, url)
	return err
}

// SetRemoteURL updates an existing remote's URL.
func (c *Client) SetRemoteURL(name, url string) error {
	_, err := c.Run("remote", "set-url", name, url)
	return err
}

func scopeArgs(scope string) []string {
	switch scope {
	case "local":
		return []string{"--local"}
	case "global":
		return []string{"--global"}
	default:
		return nil
	}
}

// ConfigGet reads a single git config value for scope ("", "local", or "global").
func (c *Client) ConfigGet(scope, key string) (string, bool) {
	args := append([]string{"config"}, scopeArgs(scope)...)
	args = append(args, "--get", key)
	out, err := c.Run(args...)
	if err != nil {
		return "", false
	}
	return out, true
}

// ConfigGetAll reads all values of a git config key for scope ("", "local", or "global").
func (c *Client) ConfigGetAll(scope, key string) []string {
	args := append([]string{"config"}, scopeArgs(scope)...)
	args = append(args, "--get-all", key)
	out, err := c.Run(args...)
	if err != nil || out == "" {
		return nil
	}
	return splitNonEmptyLines(out)
}

// ConfigSet sets a git config key.
func (c *Client) ConfigSet(scope, key, val string) error {
	args := append([]string{"config"}, scopeArgs(scope)...)
	args = append(args, key, val)
	_, err := c.Run(args...)
	return err
}

// ConfigReplaceAll replaces all values of a git config key with a single value.
func (c *Client) ConfigReplaceAll(scope, key, val string) error {
	args := append([]string{"config"}, scopeArgs(scope)...)
	args = append(args, "--replace-all", key, val)
	_, err := c.Run(args...)
	return err
}

// Fetch runs `git fetch` with the given arguments and returns combined output.
func (c *Client) Fetch(args ...string) (string, error) {
	full := append([]string{"fetch"}, args...)
	return c.RunCombined(full...)
}

// ForEachRef lists refs under prefix using the given format.
func (c *Client) ForEachRef(prefix, format string) ([]string, error) {
	out, err := c.Run("for-each-ref", prefix, "--format="+format)
	if err != nil {
		return nil, err
	}
	return splitNonEmptyLines(out), nil
}

// DeleteRefNoDeref deletes a ref (including symrefs like HEAD) without dereferencing it.
func (c *Client) DeleteRefNoDeref(ref string) error {
	_, err := c.Run("update-ref", "--no-deref", "-d", ref)
	return err
}

// RefExists reports whether the exact full ref exists.
func (c *Client) RefExists(ref string) bool {
	_, err := c.Run("show-ref", "--verify", "--quiet", ref)
	return err == nil
}

// SetBranchUpstream configures branch tracking.
func (c *Client) SetBranchUpstream(branch, upstream string) error {
	_, err := c.Run("branch", "--set-upstream-to="+upstream, branch)
	return err
}

// CurrentBranch returns the short name of HEAD, or ("", false) if detached.
func (c *Client) CurrentBranch() (string, bool) {
	out, err := c.Run("symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil || out == "" {
		return "", false
	}
	return out, true
}

// IsWorkingTreeClean checks both unstaged and staged changes.
func (c *Client) IsWorkingTreeClean() bool {
	if _, err := c.Run("diff", "--quiet"); err != nil {
		return false
	}
	if _, err := c.Run("diff", "--cached", "--quiet"); err != nil {
		return false
	}
	return true
}

// MergeFFOnly runs `git merge --ff-only <ref>`.
func (c *Client) MergeFFOnly(ref string) (string, error) {
	return c.RunCombined("merge", "--ff-only", ref)
}

// FastForwardLocalBranch fast-forwards a non-checked-out local branch from srcRef using local fetch.
func (c *Client) FastForwardLocalBranch(srcRef, dstRef string) (string, error) {
	return c.RunCombined("fetch", ".", srcRef+":"+dstRef)
}

// Push pushes branch to remote.
func (c *Client) Push(remote, branch string) (string, error) {
	return c.RunCombined("push", remote, branch)
}

// RevParseShort returns the abbreviated commit hash of ref.
func (c *Client) RevParseShort(ref string) (string, bool) {
	out, err := c.Run("rev-parse", "--short", ref)
	if err != nil || out == "" {
		return "", false
	}
	return out, true
}

// ProbeDefaultBranch probes the remote HEAD symref via `git ls-remote --symref`.
func (c *Client) ProbeDefaultBranch(url string) (string, bool) {
	out, err := c.Run("ls-remote", "--symref", url, "HEAD")
	if err != nil {
		return "", false
	}
	for _, line := range splitNonEmptyLines(out) {
		fields := strings.Fields(line)
		if len(fields) >= 3 && fields[0] == "ref:" && fields[2] == "HEAD" && strings.HasPrefix(fields[1], "refs/heads/") {
			return strings.TrimPrefix(fields[1], "refs/heads/"), true
		}
	}
	return "", false
}

var gitVersionRe = regexp.MustCompile(`(\d+)\.(\d+)`)

// VersionGE checks whether the installed git version is >= targetMajor.targetMinor.
func (c *Client) VersionGE(targetMajor, targetMinor int) (bool, string) {
	out, err := c.Run("--version")
	if err != nil {
		return false, ""
	}
	m := gitVersionRe.FindStringSubmatch(out)
	if len(m) < 3 {
		return false, out
	}
	major, err1 := strconv.Atoi(m[1])
	minor, err2 := strconv.Atoi(m[2])
	if err1 != nil || err2 != nil {
		return false, out
	}
	if major > targetMajor || (major == targetMajor && minor >= targetMinor) {
		return true, out
	}
	return false, out
}

// DetectConfiguredUpstreamBranch extracts the branch name from remote.upstream.fetch if it tracks a single branch.
func (c *Client) DetectConfiguredUpstreamBranch() (string, bool) {
	spec, ok := c.ConfigGet("", "remote.upstream.fetch")
	if !ok {
		return "", false
	}
	const prefix = "refs/heads/"
	idx := strings.Index(spec, prefix)
	if idx < 0 {
		return "", false
	}
	rest := spec[idx+len(prefix):]
	branch, _, found := strings.Cut(rest, ":")
	if !found || branch == "" || strings.Contains(branch, "*") {
		return "", false
	}
	return branch, true
}

func splitNonEmptyLines(s string) []string {
	raw := strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n")
	out := make([]string, 0, len(raw))
	for _, line := range raw {
		if line != "" {
			out = append(out, line)
		}
	}
	return out
}
