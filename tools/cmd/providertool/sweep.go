// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"os"
	"os/exec"
)

// runSweepCmd runs the root module's sweeper (internal/sweep/cmd), which
// reuses the provider's typed data-plane client and authentication. Flags are
// passed through unchanged.
func runSweepCmd(ctx context.Context, args []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	repoRoot, err := findRepoRoot(cwd)
	if err != nil {
		return err
	}
	cmd := exec.CommandContext(ctx, "go", append([]string{"run", "./internal/sweep/cmd"}, args...)...)
	cmd.Dir = repoRoot
	cmd.Stdin = os.Stdin
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}
