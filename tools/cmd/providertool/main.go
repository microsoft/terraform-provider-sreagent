// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	if err := run(context.Background(), os.Args[1:]); err != nil {
		fmt.Fprintf(os.Stderr, "providertool: %v\n", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		printUsage(os.Stderr)
		return errors.New("subcommand is required")
	}

	switch args[0] {
	case "check":
		return runCheckCmd(ctx, args[1:])
	case "test-cli":
		return runTestCLICmd(ctx, args[1:])
	case "stop-hook":
		return runStopHookCmd(ctx, args[1:])
	case "pre-tool-hook":
		return runPreToolHookCmd(ctx, args[1:])
	case "post-tool-hook":
		return runPostToolHookCmd(ctx, args[1:])
	case "pre-push":
		return runPrePushCmd(ctx, args[1:])
	case "install-hooks":
		return runInstallHooksCmd(ctx, args[1:])
	case "scaffold":
		return runScaffoldCmd(args[1:])
	case "dev-overrides":
		return runDevOverridesCmd(ctx, args[1:])
	case "schema-diff":
		return runSchemaDiffCmd(ctx, args[1:])
	case "changelog":
		return runChangelogCmd(args[1:])
	case "acc-summary":
		return runAccSummaryCmd(args[1:])
	case "sweep":
		return runSweepCmd(ctx, args[1:])
	case "-h", "--help", "help":
		printUsage(os.Stdout)
		return nil
	default:
		printUsage(os.Stderr)
		return fmt.Errorf("unknown subcommand %q", args[0])
	}
}

func printUsage(w *os.File) {
	_, _ = fmt.Fprintln(w, `Usage: go run -C tools ./cmd/providertool <subcommand> [flags]

Subcommands:
  check [-fix] [-quick] [-race | -race-all] [-nocache] [-p N] [-skip-cli-tests] [-docs | -static] [-deps]
      Run formatting, license header, documentation style, lint, test, doc generation,
      and Terraform example validation checks.
  test-cli [-shard k/n] [-race] [-nocache] [-p N]
      Run the tests of packages that drive the Terraform CLI, optionally one shard of n.
  stop-hook
      Run targeted fast verification on modified files for GitHub Copilot agentStop hooks.
  pre-tool-hook
      Run fast pre-push/pre-PR guardrails for GitHub Copilot preToolUse hooks.
  post-tool-hook
      Return contextual follow-up nudges for GitHub Copilot postToolUse hooks.
  pre-push
      Run fast local formatting, license, hygiene, vet, tidy, and vulnerability checks before git push.
  install-hooks
      Configure repo-local Git hooks (core.hooksPath=.githooks) for pre-push verification.
  scaffold -name <snake_name> -path </api/v2/...> -wire-type <WireType> [-dir <repo_root>]
      Generate boilerplate files for a new named data-plane resource and companion data sources.
  dev-overrides [-build]
      Optionally build the provider binary and print a Terraform CLI dev_overrides snippet.
  schema-diff [-write] [-ref <git-ref>]
      Compare the provider schema with schema/baseline.json and fail on breaking changes,
      or write the baseline from a release tag with -write -ref vX.Y.Z.
  changelog -version vX.Y.Z [-o <file>] [-batch]
      Assemble .changes/unreleased fragments into release notes, or batch them into
      .changes/vX.Y.Z.md with -batch.
  acc-summary [-in <file>] [-summary <file>] [-prefix TestAcc]
      Summarize go test -json output per package into $GITHUB_STEP_SUMMARY and fail
      when a test failed or no acceptance test ran.
  sweep -endpoint <url> [-apply]
      List objects named tfacc-* or tfprobe-* on one dedicated test agent, and delete
      them with -apply.`)
}

// findRepoRoot locates the repository root starting from startDir by walking up
// until a directory containing both go.mod and tools/go.mod (or .git) is found.
func findRepoRoot(startDir string) (string, error) {
	dir, err := filepath.Abs(startDir)
	if err != nil {
		return "", fmt.Errorf("resolving working directory: %w", err)
	}

	var gitFallback string
	for {
		if fileExists(filepath.Join(dir, "go.mod")) && fileExists(filepath.Join(dir, "tools", "go.mod")) {
			return dir, nil
		}
		if gitFallback == "" {
			if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
				gitFallback = dir
			}
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}

	if gitFallback != "" {
		return gitFallback, nil
	}
	return "", fmt.Errorf("could not locate repository root from %q", startDir)
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}
