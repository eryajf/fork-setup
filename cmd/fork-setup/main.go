package main

import (
	"errors"
	"fmt"
	"os"

	"github.com/eryajf/fork-setup/internal/cli"
	"github.com/eryajf/fork-setup/internal/workflow"
)

var (
	version = "dev"
	commit  = "none"
	date    = "unknown"
)

func main() {
	info := cli.BuildInfo{
		Version: version,
		Commit:  commit,
		Date:    date,
	}
	cmd := cli.NewRootCmd(info, workflow.NewRunner(os.Stdout, os.Stderr))
	if err := cmd.Execute(); err != nil {
		var exitErr *workflow.ExitCodeError
		if errors.As(err, &exitErr) {
			if !exitErr.Silent && exitErr.Msg != "" {
				fmt.Fprintf(os.Stderr, "错误: %s\n", exitErr.Msg)
			}
			os.Exit(exitErr.Code)
		}
		fmt.Fprintf(os.Stderr, "错误: %s\n", err)
		os.Exit(1)
	}
}
