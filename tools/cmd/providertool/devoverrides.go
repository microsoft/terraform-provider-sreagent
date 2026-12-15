// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

func runDevOverridesCmd(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("dev-overrides", flag.ContinueOnError)
	build := fs.Bool("build", false, "Build the provider binary in the repository root before printing the snippet")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	repoRoot, err := findRepoRoot(cwd)
	if err != nil {
		return err
	}

	if *build {
		binName := "terraform-provider-sreagent"
		if runtime.GOOS == "windows" {
			binName += ".exe"
		}
		binPath := filepath.Join(repoRoot, binName)
		cmd := exec.CommandContext(ctx, "go", "build", "-o", binPath, ".")
		cmd.Dir = repoRoot
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("building provider binary: %w", err)
		}
	}

	hclPath := repoRoot
	if runtime.GOOS == "windows" {
		hclPath = filepath.ToSlash(repoRoot)
	}

	var configHint, envExample string
	if runtime.GOOS == "windows" {
		configHint = `%APPDATA%\terraform.rc`
		envExample = `#   $env:TF_CLI_CONFIG_FILE = "C:\path\to\dev.tfrc"`
	} else {
		configHint = `~/.terraformrc`
		envExample = `#   export TF_CLI_CONFIG_FILE="/path/to/dev.tfrc"`
	}

	fmt.Printf(`# Save this to a temporary file and point TF_CLI_CONFIG_FILE at it,
# or merge into %s.
# Do not run 'terraform init' when dev_overrides is active.

provider_installation {
  dev_overrides {
    "registry.terraform.io/microsoft/sreagent" = "%s"
  }

  direct {}
}

# Example usage with an isolated config file:
%s
#   terraform providers schema -json
#   terraform plan
`, configHint, hclPath, envExample)

	return nil
}
