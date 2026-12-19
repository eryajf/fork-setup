package ghcmd

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
)

// ParentInfo holds parent repository metadata from GitHub.
type ParentInfo struct {
	IsFork        bool
	ParentOwner   string
	ParentName    string
	DefaultBranch string
}

// Client interacts with the GitHub CLI (`gh`).
type Client interface {
	IsSupportedHost(host string) bool
	RepoSpec(host, slug string) string
	CurrentUser(host string) (string, error)
	RepoParentInfo(host, slug string) (*ParentInfo, error)
	FindExistingFork(host, user, repoName, upstreamSlug string) (string, error)
	CreateFork(host, spec string) error
	SetDefault(dir, spec string) error
}

// CLIClient invokes the real `gh` binary.
type CLIClient struct{}

// New returns a default gh CLI client.
func New() Client {
	return &CLIClient{}
}

func runGH(dir string, args ...string) (string, error) {
	cmd := exec.Command("gh", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		if msg != "" {
			return "", fmt.Errorf("%s", msg)
		}
		return "", err
	}
	return strings.TrimSpace(stdout.String()), nil
}

// IsSupportedHost returns true if `gh` is installed and authenticated for host.
func (c *CLIClient) IsSupportedHost(host string) bool {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" {
		return false
	}
	if _, err := exec.LookPath("gh"); err != nil {
		return false
	}
	_, err := runGH("", "auth", "status", "--hostname", h)
	return err == nil
}

// RepoSpec builds the repository identifier expected by `gh`.
func (c *CLIClient) RepoSpec(host, slug string) string {
	h := strings.ToLower(strings.TrimSpace(host))
	if h == "" || h == "github.com" {
		return slug
	}
	return host + "/" + slug
}

// CurrentUser returns the authenticated GitHub login for host.
func (c *CLIClient) CurrentUser(host string) (string, error) {
	h := host
	if h == "" {
		h = "github.com"
	}
	out, err := runGH("", "api", "user", "--hostname", h)
	if err != nil {
		return "", err
	}
	var resp struct {
		Login string `json:"login"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		return "", err
	}
	return resp.Login, nil
}

// RepoParentInfo inspects whether a repository is a fork and returns its parent metadata.
func (c *CLIClient) RepoParentInfo(host, slug string) (*ParentInfo, error) {
	spec := c.RepoSpec(host, slug)
	out, err := runGH("", "repo", "view", spec, "--json", "isFork,parent")
	if err != nil {
		return nil, err
	}
	var resp struct {
		IsFork bool `json:"isFork"`
		Parent *struct {
			Name  string `json:"name"`
			Owner struct {
				Login string `json:"login"`
			} `json:"owner"`
			DefaultBranchRef *struct {
				Name string `json:"name"`
			} `json:"defaultBranchRef"`
		} `json:"parent"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		return nil, err
	}
	info := &ParentInfo{IsFork: resp.IsFork}
	if resp.Parent != nil {
		info.ParentOwner = resp.Parent.Owner.Login
		info.ParentName = resp.Parent.Name
		if resp.Parent.DefaultBranchRef != nil {
			info.DefaultBranch = resp.Parent.DefaultBranchRef.Name
		}
	}
	return info, nil
}

// FindExistingFork checks whether user already has a fork of upstreamSlug.
func (c *CLIClient) FindExistingFork(host, user, repoName, upstreamSlug string) (string, error) {
	h := host
	if h == "" {
		h = "github.com"
	}
	out, err := runGH("", "api", fmt.Sprintf("repos/%s/%s", user, repoName), "--hostname", h)
	if err != nil {
		return "", nil
	}
	var resp struct {
		Fork     bool   `json:"fork"`
		FullName string `json:"full_name"`
		Parent   *struct {
			FullName string `json:"full_name"`
		} `json:"parent"`
	}
	if err := json.Unmarshal([]byte(out), &resp); err != nil {
		return "", nil
	}
	if resp.Fork && resp.Parent != nil && strings.EqualFold(resp.Parent.FullName, upstreamSlug) {
		return resp.FullName, nil
	}
	return "", nil
}

// CreateFork ensures a fork exists for the current user without modifying local remotes.
func (c *CLIClient) CreateFork(host, spec string) error {
	_, err := runGH("", "repo", "fork", spec, "--remote=false")
	return err
}

// SetDefault runs `gh repo set-default <spec>` in dir.
func (c *CLIClient) SetDefault(dir, spec string) error {
	_, err := runGH(dir, "repo", "set-default", spec)
	return err
}
