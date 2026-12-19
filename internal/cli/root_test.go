package cli

import (
	"bytes"
	"strings"
	"testing"

	"github.com/eryajf/fork-setup/internal/workflow"
)

func TestCLIFlagsAndVersion(t *testing.T) {
	var out, errBuf bytes.Buffer
	runner := &workflow.Runner{Out: &out, Err: &errBuf}
	cmd := NewRootCmd(BuildInfo{Version: "v0.1.0", Commit: "abc1234", Date: "2026-12-19"}, runner)
	cmd.SetArgs([]string{"--version"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("--version failed: %v", err)
	}
	if !strings.Contains(out.String(), "v0.1.0") {
		t.Fatalf("expected version string, got %q", out.String())
	}

	// Mutually exclusive flags.
	out.Reset()
	cmd = NewRootCmd(BuildInfo{Version: "v0.1.0"}, runner)
	cmd.SetArgs([]string{"--check", "--dry-run"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "不能同时使用") {
		t.Fatalf("expected mutually exclusive error, got: %v", err)
	}

	cmd = NewRootCmd(BuildInfo{Version: "v0.1.0"}, runner)
	cmd.SetArgs([]string{"--check", "--from-upstream"})
	if err := cmd.Execute(); err == nil || !strings.Contains(err.Error(), "不能同时使用") {
		t.Fatalf("expected mutually exclusive error, got: %v", err)
	}

	// Extra args rejected.
	cmd = NewRootCmd(BuildInfo{Version: "v0.1.0"}, runner)
	cmd.SetArgs([]string{"owner/repo", ".", "extra"})
	if err := cmd.Execute(); err == nil {
		t.Fatalf("expected error on >2 positional args")
	}
}
