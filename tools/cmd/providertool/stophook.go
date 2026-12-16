// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/build"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

const stopHookTimeout = 75 * time.Second

type stopHookInput struct {
	StopHookActive bool `json:"stop_hook_active"`
}

type stopHookOutput struct {
	Decision string `json:"decision,omitempty"`
	Reason   string `json:"reason,omitempty"`
}

func runStopHookCmd(ctx context.Context, _ []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	repoRoot, err := findRepoRoot(cwd)
	if err != nil {
		return err
	}
	return executeStopHook(ctx, repoRoot, os.Stdin, os.Stdout)
}

func executeStopHook(ctx context.Context, repoRoot string, stdin io.Reader, stdout io.Writer) error {
	return executeStopHookWithLookPath(ctx, repoRoot, stdin, stdout, exec.LookPath)
}

func executeStopHookWithLookPath(
	ctx context.Context,
	repoRoot string,
	stdin io.Reader,
	stdout io.Writer,
	lookPath func(string) (string, error),
) error {
	hookCtx, cancel := context.WithTimeout(ctx, stopHookTimeout)
	defer cancel()

	var in stopHookInput
	if stdin != nil && !isInteractiveTerminal(stdin) {
		raw, err := io.ReadAll(io.LimitReader(stdin, 1<<20))
		if err == nil && len(strings.TrimSpace(string(raw))) > 0 {
			_ = json.Unmarshal(raw, &in)
		}
	}

	if in.StopHookActive {
		return writeStopHookJSON(stdout, stopHookOutput{})
	}

	changed, err := gitChangedFiles(hookCtx, repoRoot)
	if errors.Is(hookCtx.Err(), context.DeadlineExceeded) {
		return writeStopHookJSON(stdout, stopHookOutput{})
	}
	if err != nil || len(changed) == 0 {
		return writeStopHookJSON(stdout, stopHookOutput{})
	}

	issues := runTargetedStopChecks(hookCtx, repoRoot, changed, lookPath)
	if errors.Is(hookCtx.Err(), context.DeadlineExceeded) {
		return writeStopHookJSON(stdout, stopHookOutput{})
	}
	if len(issues) == 0 {
		return writeStopHookJSON(stdout, stopHookOutput{})
	}

	var b strings.Builder
	b.WriteString("Provider stop-hook found issues to fix before finishing:\n")
	for _, iss := range issues {
		b.WriteString("- ")
		b.WriteString(iss)
		b.WriteByte('\n')
	}
	b.WriteString("Run 'go run -C tools ./cmd/providertool check' to verify.")

	return writeStopHookJSON(stdout, stopHookOutput{
		Decision: "block",
		Reason:   b.String(),
	})
}

func isInteractiveTerminal(r io.Reader) bool {
	f, ok := r.(*os.File)
	if !ok {
		return false
	}
	info, err := f.Stat()
	if err != nil {
		return false
	}
	return info.Mode()&os.ModeCharDevice != 0
}

func writeStopHookJSON(w io.Writer, out stopHookOutput) error {
	data, err := json.Marshal(out)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(w, "%s\n", data)
	return err
}

func gitChangedFiles(ctx context.Context, repoRoot string) ([]string, error) {
	out, err := runCaptured(ctx, repoRoot, nil, "git", "status", "--porcelain", "-uall")
	if err != nil {
		return nil, err
	}
	return parseGitPorcelain(out), nil
}

func parseGitPorcelain(out string) []string {
	seen := make(map[string]struct{})
	var files []string
	for _, rawLine := range strings.Split(out, "\n") {
		line := strings.TrimSuffix(rawLine, "\r")
		if len(line) < 4 {
			continue
		}
		pathPart := line[3:]
		if idx := strings.Index(pathPart, " -> "); idx >= 0 {
			pathPart = pathPart[idx+4:]
		}
		pathPart = unquoteGitPath(pathPart)
		norm := filepath.ToSlash(pathPart)
		if norm == "" {
			continue
		}
		if _, ok := seen[norm]; !ok {
			seen[norm] = struct{}{}
			files = append(files, norm)
		}
	}
	sort.Strings(files)
	return files
}

func unquoteGitPath(p string) string {
	if len(p) >= 2 && p[0] == '"' && p[len(p)-1] == '"' {
		if unquoted, err := strconv.Unquote(p); err == nil {
			return unquoted
		}
	}
	return p
}

func runTargetedStopChecks(ctx context.Context, repoRoot string, changed []string, lookPath func(string) (string, error)) []string {
	if lookPath == nil {
		lookPath = exec.LookPath
	}

	var issues []string

	var existingGoFiles []string
	var existingCustomMDFiles []string
	rootPkgSet := make(map[string]struct{})
	toolsPkgSet := make(map[string]struct{})

	rootGoModChanged := false
	toolsGoModChanged := false
	licenseChanged := false

	for _, rel := range changed {
		if rel == "go.mod" {
			rootGoModChanged = true
		}
		if rel == "tools/go.mod" {
			toolsGoModChanged = true
		}
		if rel == "LICENSE" {
			licenseChanged = true
		}

		absPath := filepath.Join(repoRoot, filepath.FromSlash(rel))
		if !fileExists(absPath) {
			continue
		}

		if strings.HasSuffix(rel, ".go") {
			existingGoFiles = append(existingGoFiles, rel)
			if strings.HasPrefix(rel, "tools/") {
				sub := strings.TrimPrefix(rel, "tools/")
				dir := filepath.ToSlash(filepath.Dir(sub))
				if dir == "." {
					toolsPkgSet["."] = struct{}{}
				} else {
					toolsPkgSet["./"+dir] = struct{}{}
				}
			} else {
				dir := filepath.ToSlash(filepath.Dir(rel))
				if dir == "." {
					rootPkgSet["."] = struct{}{}
				} else {
					rootPkgSet["./"+dir] = struct{}{}
				}
			}
		}

		if isCustomMarkdownFile(rel) || isGeneratedDocsMarkdownFile(rel) {
			existingCustomMDFiles = append(existingCustomMDFiles, rel)
		}
	}

	// 1. gofmt and MIT SPDX header checks on modified .go files.
	if len(existingGoFiles) > 0 {
		if _, err := lookPath("gofmt"); err == nil {
			gofmtArgs := append([]string{"-s", "-l"}, existingGoFiles...)
			if out, err := runCaptured(ctx, repoRoot, nil, "gofmt", gofmtArgs...); err != nil {
				if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
					issues = append(issues, fmt.Sprintf("gofmt failed: %s", compactOutput(out, err)))
				}
			} else {
				for _, line := range strings.Split(out, "\n") {
					if trimmed := strings.TrimSpace(line); trimmed != "" {
						issues = append(issues, fmt.Sprintf("unformatted Go file: %s (run 'gofmt -s -w .')", filepath.ToSlash(trimmed)))
					}
				}
			}
		}

		for _, rel := range existingGoFiles {
			absPath := filepath.Join(repoRoot, filepath.FromSlash(rel))
			if err := checkGoFileHeader(absPath); err != nil {
				issues = append(issues, fmt.Sprintf("%s: %v", rel, err))
			}
		}
	}

	// 2. Documentation style checks on modified custom .md files.
	if len(existingCustomMDFiles) > 0 {
		docIssues, err := checkDocStyleFiles(repoRoot, existingCustomMDFiles)
		if err != nil {
			issues = append(issues, fmt.Sprintf("documentation style check error: %v", err))
		}
		for _, iss := range docIssues {
			issues = append(issues, iss.String())
		}
	}

	// 3. go vet and golangci-lint on modified buildable packages.
	rootPkgs := filterBuildablePackages(repoRoot, sortedKeys(rootPkgSet))
	if len(rootPkgs) > 0 {
		vetArgs := append([]string{"vet"}, rootPkgs...)
		if out, err := runCaptured(ctx, repoRoot, nil, "go", vetArgs...); err != nil {
			if !errors.Is(ctx.Err(), context.DeadlineExceeded) && !isNoBuildableFilesError(out) {
				issues = append(issues, fmt.Sprintf("go vet failed on %s: %s", strings.Join(rootPkgs, ", "), compactOutput(out, err)))
			}
		}

		if _, err := lookPath("golangci-lint"); err == nil {
			lintArgs := append([]string{"run"}, rootPkgs...)
			if out, err := runCaptured(ctx, repoRoot, nil, "golangci-lint", lintArgs...); err != nil {
				if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
					issues = append(issues, fmt.Sprintf("golangci-lint failed on %s: %s", strings.Join(rootPkgs, ", "), compactOutput(out, err)))
				}
			}
		}
	}

	toolsDir := filepath.Join(repoRoot, "tools")
	toolsPkgs := filterBuildablePackages(toolsDir, sortedKeys(toolsPkgSet))
	if len(toolsPkgs) > 0 {
		vetArgs := append([]string{"vet"}, toolsPkgs...)
		if out, err := runCaptured(ctx, toolsDir, nil, "go", vetArgs...); err != nil {
			if !errors.Is(ctx.Err(), context.DeadlineExceeded) && !isNoBuildableFilesError(out) {
				issues = append(issues, fmt.Sprintf("tools go vet failed on %s: %s", strings.Join(toolsPkgs, ", "), compactOutput(out, err)))
			}
		}
		if _, err := lookPath("golangci-lint"); err == nil {
			lintArgs := append([]string{"run", "--config", filepath.Join(repoRoot, ".golangci.yml")}, toolsPkgs...)
			if out, err := runCaptured(ctx, toolsDir, nil, "golangci-lint", lintArgs...); err != nil {
				if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
					issues = append(issues, fmt.Sprintf("tools golangci-lint failed on %s: %s", strings.Join(toolsPkgs, ", "), compactOutput(out, err)))
				}
			}
		}
	}

	if licenseChanged {
		if err := checkLicenseFile(repoRoot); err != nil {
			issues = append(issues, err.Error())
		}
	}

	// 4. go.mod local-replace, tidy, and vulnerability checks if go.mod changed.
	if rootGoModChanged {
		rootGoMod := filepath.Join(repoRoot, "go.mod")
		if fileExists(rootGoMod) {
			if found, err := checkGoModFileLocalReplaces(rootGoMod, "go.mod"); err != nil {
				issues = append(issues, fmt.Sprintf("go.mod local replace check error: %v", err))
			} else {
				issues = append(issues, found...)
			}
		}
		if out, err := runCaptured(ctx, repoRoot, nil, "go", "mod", "tidy", "-diff"); err != nil {
			if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
				issues = append(issues, fmt.Sprintf("go.mod is not tidy: %s", compactOutput(out, err)))
			}
		}
		if _, err := lookPath("govulncheck"); err == nil {
			if out, err := runCaptured(ctx, repoRoot, nil, "govulncheck", "./..."); err != nil {
				if !errors.Is(ctx.Err(), context.DeadlineExceeded) && !isNoBuildableFilesError(out) {
					issues = append(issues, fmt.Sprintf("root govulncheck failed: %s", compactOutput(out, err)))
				}
			}
		}
	}
	if toolsGoModChanged {
		toolsGoMod := filepath.Join(toolsDir, "go.mod")
		if fileExists(toolsGoMod) {
			if found, err := checkGoModFileLocalReplaces(toolsGoMod, "tools/go.mod"); err != nil {
				issues = append(issues, fmt.Sprintf("tools/go.mod local replace check error: %v", err))
			} else {
				issues = append(issues, found...)
			}
		}
		if out, err := runCaptured(ctx, toolsDir, nil, "go", "mod", "tidy", "-diff"); err != nil {
			if !errors.Is(ctx.Err(), context.DeadlineExceeded) {
				issues = append(issues, fmt.Sprintf("tools/go.mod is not tidy: %s", compactOutput(out, err)))
			}
		}
		if _, err := lookPath("govulncheck"); err == nil {
			if out, err := runCaptured(ctx, toolsDir, nil, "govulncheck", "./..."); err != nil {
				if !errors.Is(ctx.Err(), context.DeadlineExceeded) && !isNoBuildableFilesError(out) {
					issues = append(issues, fmt.Sprintf("tools govulncheck failed: %s", compactOutput(out, err)))
				}
			}
		}
	}

	return issues
}

func filterBuildablePackages(moduleDir string, pkgs []string) []string {
	var buildable []string
	for _, pkg := range pkgs {
		rel := strings.TrimPrefix(pkg, "./")
		absDir := moduleDir
		if rel != "." && rel != "" {
			absDir = filepath.Join(moduleDir, filepath.FromSlash(rel))
		}
		if hasBuildableGoFiles(absDir) {
			buildable = append(buildable, pkg)
		}
	}
	return buildable
}

func hasBuildableGoFiles(absDir string) bool {
	_, err := build.Default.ImportDir(absDir, 0)
	if err != nil {
		var noGoErr *build.NoGoError
		if errors.As(err, &noGoErr) {
			return false
		}
	}
	return true
}

func isNoBuildableFilesError(out string) bool {
	return strings.Contains(out, "build constraints exclude all Go files") ||
		strings.Contains(out, "no packages matched")
}

func sortedKeys(m map[string]struct{}) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func compactOutput(out string, err error) string {
	trimmed := strings.TrimSpace(out)
	if trimmed == "" {
		return err.Error()
	}
	lines := strings.Split(trimmed, "\n")
	if len(lines) > 6 {
		lines = append(lines[:6], fmt.Sprintf("... (%d more lines)", len(lines)-6))
	}
	return strings.Join(lines, " | ")
}
