// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const preToolHookTimeout = 45 * time.Second

type toolHookInput struct {
	ToolName string          `json:"toolName"`
	ToolArgs json.RawMessage `json:"toolArgs"`
}

type preToolHookOutput struct {
	PermissionDecision       string `json:"permissionDecision,omitempty"`
	PermissionDecisionReason string `json:"permissionDecisionReason,omitempty"`
}

type postToolHookOutput struct {
	AdditionalContext string `json:"additionalContext,omitempty"`
}

var pushOrPRCommandRe = regexp.MustCompile(`(?i)\b(git\s+push|gh\s+pr\s+create)\b`)

func runPreToolHookCmd(ctx context.Context, _ []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	repoRoot, err := findRepoRoot(cwd)
	if err != nil {
		return err
	}
	return executePreToolHook(ctx, repoRoot, os.Stdin, os.Stdout, exec.LookPath)
}

func runPostToolHookCmd(_ context.Context, _ []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	repoRoot, err := findRepoRoot(cwd)
	if err != nil {
		return err
	}
	return executePostToolHook(repoRoot, os.Stdin, os.Stdout)
}

func executePreToolHook(
	ctx context.Context,
	repoRoot string,
	stdin io.Reader,
	stdout io.Writer,
	lookPath func(string) (string, error),
) error {
	in, ok := decodeToolHookInput(stdin)
	if !ok {
		return writeJSONLine(stdout, preToolHookOutput{})
	}
	cmdStr := extractShellCommand(in.ToolName, in.ToolArgs)
	if !pushOrPRCommandRe.MatchString(cmdStr) {
		return writeJSONLine(stdout, preToolHookOutput{})
	}

	hookCtx, cancel := context.WithTimeout(ctx, preToolHookTimeout)
	defer cancel()

	var blockers []string

	// Block pushing or opening a PR when generated docs/ have uncommitted drift.
	if out, err := runCaptured(hookCtx, repoRoot, nil, "git", "status", "--porcelain", "docs/"); err == nil {
		if strings.TrimSpace(out) != "" {
			blockers = append(blockers, "uncommitted changes in docs/; commit regenerated docs or run 'go run -C tools ./cmd/providertool check -fix'")
		}
	}

	// Block local replace directives in go.mod or tools/go.mod.
	if violations, err := checkGoModLocalReplaces(repoRoot); err == nil {
		blockers = append(blockers, violations...)
	}

	// Block LICENSE regressions.
	if err := checkLicenseFile(repoRoot); err != nil {
		blockers = append(blockers, err.Error())
	}

	// Block GoReleaser checksum regressions that include SBOMs in *_SHA256SUMS.
	if err := checkGoReleaserChecksumConfig(repoRoot); err != nil {
		blockers = append(blockers, err.Error())
	}

	// If go.mod or tools/go.mod is modified in the working tree, run tidy and govulncheck.
	if changed, err := gitChangedFiles(hookCtx, repoRoot); err == nil {
		for _, rel := range changed {
			if rel != "go.mod" && rel != "tools/go.mod" {
				continue
			}
			modDir := repoRoot
			if rel == "tools/go.mod" {
				modDir = filepath.Join(repoRoot, "tools")
			}
			if out, err := runCaptured(hookCtx, modDir, nil, "go", "mod", "tidy", "-diff"); err != nil && !errors.Is(hookCtx.Err(), context.DeadlineExceeded) {
				blockers = append(blockers, fmt.Sprintf("%s is not tidy: %s", rel, compactOutput(out, err)))
			}
			if lookPath != nil {
				if _, err := lookPath("govulncheck"); err == nil {
					if out, err := runCaptured(hookCtx, modDir, nil, "govulncheck", "./..."); err != nil && !errors.Is(hookCtx.Err(), context.DeadlineExceeded) {
						blockers = append(blockers, fmt.Sprintf("govulncheck failed for %s: %s", rel, compactOutput(out, err)))
					}
				}
			}
		}
	}

	if errors.Is(hookCtx.Err(), context.DeadlineExceeded) || len(blockers) == 0 {
		return writeJSONLine(stdout, preToolHookOutput{})
	}

	var b strings.Builder
	b.WriteString("Blocked before push/PR. Fix these issues first:\n")
	for _, item := range blockers {
		b.WriteString("- ")
		b.WriteString(item)
		b.WriteByte('\n')
	}
	return writeJSONLine(stdout, preToolHookOutput{
		PermissionDecision:       "deny",
		PermissionDecisionReason: strings.TrimSpace(b.String()),
	})
}

func executePostToolHook(repoRoot string, stdin io.Reader, stdout io.Writer) error {
	in, ok := decodeToolHookInput(stdin)
	if !ok {
		return writeJSONLine(stdout, postToolHookOutput{})
	}
	relPath := extractEditedFilePath(repoRoot, in.ToolName, in.ToolArgs)
	if relPath == "" {
		return writeJSONLine(stdout, postToolHookOutput{})
	}

	nudge := postEditNudge(relPath)
	if nudge == "" {
		return writeJSONLine(stdout, postToolHookOutput{})
	}
	return writeJSONLine(stdout, postToolHookOutput{
		AdditionalContext: nudge,
	})
}

func postEditNudge(normRelPath string) string {
	p := strings.TrimPrefix(filepath.ToSlash(normRelPath), "./")
	switch {
	case p == "go.mod" || p == "tools/go.mod":
		return "Go module manifest changed. Run 'go run -C tools ./cmd/providertool check -deps' to verify tidy manifests and zero govulncheck findings in both root and tools/."
	case strings.HasPrefix(p, ".github/workflows/"):
		return "GitHub workflow changed. Pin every action to a full commit SHA with a version comment and keep top-level permissions minimal."
	case strings.HasPrefix(p, "internal/services/") && strings.HasSuffix(p, "/schema.go"):
		return "Resource or data-source schema changed. Run 'go run -C tools ./cmd/providertool check -fix' to regenerate docs/ and validate examples."
	case strings.HasPrefix(p, "examples/") || strings.HasPrefix(p, "templates/"):
		return "Example or doc template changed. Run 'go run -C tools ./cmd/providertool check -fix' to keep docs/ and Terraform formatting in sync."
	case p == "LICENSE":
		return "LICENSE changed. Keep 'MIT License' on the first line so GitHub and the Terraform Registry detect MIT."
	case p == ".goreleaser.yml":
		return ".goreleaser.yml changed. Run 'goreleaser check' and 'go run -C tools ./cmd/providertool check' to verify checksum.ids excludes *.sbom.json from *_SHA256SUMS."
	default:
		return ""
	}
}

func decodeToolHookInput(stdin io.Reader) (toolHookInput, bool) {
	if stdin == nil || isInteractiveTerminal(stdin) {
		return toolHookInput{}, false
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, 1<<20))
	if err != nil || len(strings.TrimSpace(string(raw))) == 0 {
		return toolHookInput{}, false
	}
	var in toolHookInput
	if err := json.Unmarshal(raw, &in); err != nil {
		return toolHookInput{}, false
	}
	return in, true
}

func decodeToolArgsMap(raw json.RawMessage) map[string]any {
	if len(raw) == 0 {
		return nil
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err == nil {
		return obj
	}
	var encoded string
	if err := json.Unmarshal(raw, &encoded); err == nil {
		if err := json.Unmarshal([]byte(encoded), &obj); err == nil {
			return obj
		}
	}
	return nil
}

func extractShellCommand(toolName string, toolArgs json.RawMessage) string {
	lower := strings.ToLower(strings.TrimSpace(toolName))
	switch lower {
	case "powershell", "bash", "shell", "run_in_terminal":
	default:
		return ""
	}
	args := decodeToolArgsMap(toolArgs)
	if args == nil {
		return ""
	}
	for _, key := range []string{"command", "cmd"} {
		if v, ok := args[key].(string); ok {
			return v
		}
	}
	return ""
}

func extractEditedFilePath(repoRoot, toolName string, toolArgs json.RawMessage) string {
	lower := strings.ToLower(strings.TrimSpace(toolName))
	switch lower {
	case "edit", "create", "replace_string_in_file", "create_file", "write_file":
	default:
		return ""
	}
	args := decodeToolArgsMap(toolArgs)
	if args == nil {
		return ""
	}
	var candidate string
	for _, key := range []string{"path", "filePath", "file_path"} {
		if v, ok := args[key].(string); ok && strings.TrimSpace(v) != "" {
			candidate = strings.TrimSpace(v)
			break
		}
	}
	if candidate == "" {
		return ""
	}
	cleanRoot := filepath.Clean(repoRoot)
	if filepath.IsAbs(candidate) {
		if rel, err := filepath.Rel(cleanRoot, filepath.Clean(candidate)); err == nil && !strings.HasPrefix(rel, "..") {
			return filepath.ToSlash(rel)
		}
		// Fallback for Windows drive-letter casing or slash differences.
		normRoot := strings.ToLower(filepath.ToSlash(cleanRoot))
		normCand := filepath.ToSlash(candidate)
		if strings.HasPrefix(strings.ToLower(normCand), normRoot+"/") {
			return normCand[len(normRoot)+1:]
		}
		return ""
	}
	return filepath.ToSlash(filepath.Clean(candidate))
}

func writeJSONLine(w io.Writer, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%s\n", data)
	return err
}

func runPrePushCmd(ctx context.Context, _ []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	repoRoot, err := findRepoRoot(cwd)
	if err != nil {
		return err
	}
	toolsDir := filepath.Join(repoRoot, "tools")

	steps := []struct {
		name string
		fn   func() error
	}{
		{
			name: "Checking gofmt",
			fn: func() error {
				out, err := runCaptured(ctx, repoRoot, nil, "gofmt", "-s", "-l", ".")
				if err != nil {
					return err
				}
				if strings.TrimSpace(out) != "" {
					return fmt.Errorf("unformatted Go files:\n%s", strings.TrimSpace(out))
				}
				return nil
			},
		},
		{
			name: "Checking MIT SPDX headers",
			fn: func() error {
				missing, err := checkAllGoHeaders(repoRoot)
				if err != nil {
					return err
				}
				if len(missing) > 0 {
					return fmt.Errorf("missing MIT SPDX header in %s", strings.Join(missing, ", "))
				}
				return nil
			},
		},
		{
			name: "Checking LICENSE file",
			fn:   func() error { return checkLicenseFile(repoRoot) },
		},
		{
			name: "Checking .goreleaser.yml checksum artifact filtering",
			fn:   func() error { return checkGoReleaserChecksumConfig(repoRoot) },
		},
		{
			name: "Checking public repository hygiene",
			fn: func() error {
				findings, err := checkPublicHygiene(repoRoot)
				if err != nil {
					return err
				}
				if len(findings) > 0 {
					return fmt.Errorf("public-hygiene issues:\n  %s", strings.Join(findings, "\n  "))
				}
				return nil
			},
		},
		{
			name: "Checking go.mod local replaces and tidiness (root and tools/)",
			fn: func() error {
				if violations, err := checkGoModLocalReplaces(repoRoot); err != nil {
					return err
				} else if len(violations) > 0 {
					return fmt.Errorf("local replace directives:\n  %s", strings.Join(violations, "\n  "))
				}
				if err := runStreaming(ctx, repoRoot, "go", "mod", "tidy", "-diff"); err != nil {
					return fmt.Errorf("root go.mod is not tidy: %w", err)
				}
				if err := runStreaming(ctx, toolsDir, "go", "mod", "tidy", "-diff"); err != nil {
					return fmt.Errorf("tools/go.mod is not tidy: %w", err)
				}
				return nil
			},
		},
		{
			name: "Running go vet (root and tools/)",
			fn: func() error {
				if err := runStreaming(ctx, repoRoot, "go", "vet", "./..."); err != nil {
					return err
				}
				return runStreaming(ctx, toolsDir, "go", "vet", "./...")
			},
		},
		{
			name: "Running govulncheck (root and tools/)",
			fn: func() error {
				if _, err := exec.LookPath("govulncheck"); err != nil {
					fmt.Println("  warning: govulncheck not found on PATH; install with 'go install golang.org/x/vuln/cmd/govulncheck@v1.11.0'")
					return nil
				}
				if err := runStreaming(ctx, repoRoot, "govulncheck", "./..."); err != nil {
					return fmt.Errorf("root govulncheck failed: %w", err)
				}
				if err := runStreaming(ctx, toolsDir, "govulncheck", "./..."); err != nil {
					return fmt.Errorf("tools govulncheck failed: %w", err)
				}
				return nil
			},
		},
	}

	for _, step := range steps {
		fmt.Printf("==> [pre-push] %s\n", step.name)
		if err := step.fn(); err != nil {
			return fmt.Errorf("%s: %w", step.name, err)
		}
	}
	fmt.Println("Pre-push checks passed.")
	return nil
}

func runInstallHooksCmd(ctx context.Context, _ []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	repoRoot, err := findRepoRoot(cwd)
	if err != nil {
		return err
	}
	hookFile := filepath.Join(repoRoot, ".githooks", "pre-push")
	if !fileExists(hookFile) {
		return fmt.Errorf("expected hook file %s to exist", hookFile)
	}
	if err := os.Chmod(hookFile, 0o755); err != nil {
		return fmt.Errorf("setting executable bit on %s: %w", hookFile, err)
	}
	if err := runStreaming(ctx, repoRoot, "git", "config", "--local", "core.hooksPath", ".githooks"); err != nil {
		return fmt.Errorf("configuring core.hooksPath: %w", err)
	}
	fmt.Println("Configured repo-local Git hooks (core.hooksPath=.githooks).")
	return nil
}
