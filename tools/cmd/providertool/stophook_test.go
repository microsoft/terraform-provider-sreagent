// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func initTempGitRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()

	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	runGit("init")
	runGit("config", "user.email", "test@example.com")
	runGit("config", "user.name", "Test User")

	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/test\n\ngo 1.27\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Test Repo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("add", ".")
	runGit("commit", "-m", "initial")

	return dir
}

func TestStopHook_ActiveReturnsEmpty(t *testing.T) {
	t.Parallel()
	dir := initTempGitRepo(t)

	// Even with a dirty file, stop_hook_active=true must short-circuit.
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("Bad \u2014 dash\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	err := executeStopHook(context.Background(), dir, strings.NewReader(`{"stop_hook_active":true}`), &out)
	if err != nil {
		t.Fatalf("executeStopHook() error: %v", err)
	}
	if strings.TrimSpace(out.String()) != "{}" {
		t.Fatalf("output = %q, want {}", out.String())
	}
}

func TestStopHook_CleanTreeReturnsEmpty(t *testing.T) {
	t.Parallel()
	dir := initTempGitRepo(t)

	for _, input := range []string{`{"stop_hook_active":false}`, "", "{malformed"} {
		var out bytes.Buffer
		err := executeStopHook(context.Background(), dir, strings.NewReader(input), &out)
		if err != nil {
			t.Fatalf("executeStopHook(%q) error: %v", input, err)
		}
		if strings.TrimSpace(out.String()) != "{}" {
			t.Fatalf("output for %q = %q, want {}", input, out.String())
		}
	}
}

func TestStopHook_BlocksOnHeaderAndDocstyleWithoutStaleDocsFalsePositive(t *testing.T) {
	t.Parallel()
	dir := initTempGitRepo(t)

	// Dirty README.md with an em dash.
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("# Readme\n\nBad em dash \u2014 here.\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Dirty service schema.go missing MIT SPDX header and without docs/ changes.
	schemaDir := filepath.Join(dir, "internal", "services", "sample")
	if err := os.MkdirAll(schemaDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(schemaDir, "schema.go"), []byte("package sample\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	err := executeStopHook(context.Background(), dir, strings.NewReader(`{"stop_hook_active":false}`), &out)
	if err != nil {
		t.Fatalf("executeStopHook() error: %v", err)
	}

	var parsed stopHookOutput
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &parsed); err != nil {
		t.Fatalf("invalid JSON output %q: %v", out.String(), err)
	}
	if parsed.Decision != "block" {
		t.Fatalf("decision = %q, want block (raw: %s)", parsed.Decision, out.String())
	}
	for _, want := range []string{
		"docs-style: README.md:3: replace em dash",
		"internal/services/sample/schema.go: missing required MIT SPDX header",
		"go run -C tools ./cmd/providertool check",
	} {
		if !strings.Contains(parsed.Reason, want) {
			t.Errorf("reason missing %q:\n%s", want, parsed.Reason)
		}
	}
	if strings.Contains(parsed.Reason, "generated docs/ may be stale") {
		t.Errorf("reason must not contain heuristic stale-docs warning:\n%s", parsed.Reason)
	}
}

func TestStopHook_SkipsMissingLintAndFormatBinaries(t *testing.T) {
	t.Parallel()
	dir := initTempGitRepo(t)

	pkgDir := filepath.Join(dir, "internal", "services", "sample")
	if err := os.MkdirAll(pkgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	validGo := "// Copyright Microsoft Corporation 2026\n// SPDX-License-Identifier: MIT\n\npackage sample\n"
	if err := os.WriteFile(filepath.Join(pkgDir, "schema.go"), []byte(validGo), 0o600); err != nil {
		t.Fatal(err)
	}

	missingLookPath := func(name string) (string, error) {
		if name == "golangci-lint" || name == "gofmt" {
			return "", exec.ErrNotFound
		}
		return exec.LookPath(name)
	}

	var out bytes.Buffer
	err := executeStopHookWithLookPath(context.Background(), dir, strings.NewReader(`{}`), &out, missingLookPath)
	if err != nil {
		t.Fatalf("executeStopHookWithLookPath() error: %v", err)
	}
	if strings.TrimSpace(out.String()) != "{}" {
		t.Fatalf("output = %q, want {} when gofmt and golangci-lint are absent", out.String())
	}
}

func TestStopHook_SkipsPackageWithNoBuildableGoFiles(t *testing.T) {
	t.Parallel()
	dir := initTempGitRepo(t)

	toolsDir := filepath.Join(dir, "tools")
	if err := os.MkdirAll(toolsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(toolsDir, "go.mod"), []byte("module example.com/test/tools\n\ngo 1.27\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	toolsGo := "// Copyright Microsoft Corporation 2026\n// SPDX-License-Identifier: MIT\n\n//go:build generate\n\npackage tools\n"
	if err := os.WriteFile(filepath.Join(toolsDir, "tools.go"), []byte(toolsGo), 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	err := executeStopHook(context.Background(), dir, strings.NewReader(`{}`), &out)
	if err != nil {
		t.Fatalf("executeStopHook() error: %v", err)
	}
	if strings.TrimSpace(out.String()) != "{}" {
		t.Fatalf("output = %q, want {} when tools/ contains only build-tagged files", out.String())
	}
}

func TestStopHook_AllowsOnDeadlineExceeded(t *testing.T) {
	t.Parallel()
	dir := initTempGitRepo(t)

	expiredCtx, cancel := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer cancel()

	var out bytes.Buffer
	err := executeStopHook(expiredCtx, dir, strings.NewReader(`{}`), &out)
	if err != nil {
		t.Fatalf("executeStopHook() error: %v", err)
	}
	if strings.TrimSpace(out.String()) != "{}" {
		t.Fatalf("output = %q, want {} on deadline exceeded", out.String())
	}
}

func TestStopHook_BlocksOnGoModLocalReplace(t *testing.T) {
	t.Parallel()
	dir := initTempGitRepo(t)

	badGoMod := "module example.com/test\n\ngo 1.27\n\nreplace example.com/other => ../other\n"
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte(badGoMod), 0o600); err != nil {
		t.Fatal(err)
	}

	var out bytes.Buffer
	err := executeStopHook(context.Background(), dir, strings.NewReader(`{}`), &out)
	if err != nil {
		t.Fatalf("executeStopHook() error: %v", err)
	}

	var parsed stopHookOutput
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &parsed); err != nil {
		t.Fatalf("invalid JSON output %q: %v", out.String(), err)
	}
	if parsed.Decision != "block" {
		t.Fatalf("decision = %q, want block (raw: %s)", parsed.Decision, out.String())
	}
	if !strings.Contains(parsed.Reason, `go.mod:5: local replace directive points to "../other"`) {
		t.Errorf("reason missing local replace error:\n%s", parsed.Reason)
	}
}
