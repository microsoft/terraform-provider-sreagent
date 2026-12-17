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
)

func TestExecutePostToolHook(t *testing.T) {
	t.Parallel()

	repoRoot := t.TempDir()

	cases := []struct {
		name     string
		payload  string
		wantText string
	}{
		{
			name:     "schema edit nudges doc regeneration",
			payload:  `{"toolName":"edit","toolArgs":{"path":"internal/services/skill/schema.go"}}`,
			wantText: "providertool check -fix",
		},
		{
			name:     "tools go.mod edit nudges check -deps",
			payload:  `{"toolName":"edit","toolArgs":{"path":"tools/go.mod"}}`,
			wantText: "providertool check -deps",
		},
		{
			name:     "workflow edit nudges SHA pinning",
			payload:  `{"toolName":"edit","toolArgs":{"path":".github/workflows/test.yml"}}`,
			wantText: "full commit SHA",
		},
		{
			name:     "goreleaser edit nudges checksum verification",
			payload:  `{"toolName":"edit","toolArgs":{"path":".goreleaser.yml"}}`,
			wantText: "checksum.ids",
		},
		{
			name:     "ordinary go file produces empty output",
			payload:  `{"toolName":"edit","toolArgs":{"path":"internal/services/skill/resource.go"}}`,
			wantText: "",
		},
		{
			name:     "non-edit tool produces empty output",
			payload:  `{"toolName":"view","toolArgs":{"path":"go.mod"}}`,
			wantText: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var out bytes.Buffer
			if err := executePostToolHook(repoRoot, strings.NewReader(tc.payload), &out); err != nil {
				t.Fatalf("executePostToolHook() error: %v", err)
			}
			var decoded postToolHookOutput
			if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &decoded); err != nil {
				t.Fatalf("invalid JSON output %q: %v", out.String(), err)
			}
			if tc.wantText == "" {
				if decoded.AdditionalContext != "" {
					t.Fatalf("expected empty additionalContext, got %q", decoded.AdditionalContext)
				}
			} else if !strings.Contains(decoded.AdditionalContext, tc.wantText) {
				t.Fatalf("additionalContext = %q, want substring %q", decoded.AdditionalContext, tc.wantText)
			}
		})
	}
}

func TestExecutePreToolHook_DeniesPushWithDocsDriftOrBadLicense(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	runGit := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = tmp
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v failed: %v\n%s", args, err, string(out))
		}
	}

	runGit("init", "-q")
	runGit("config", "user.name", "Test User")
	runGit("config", "user.email", "test@example.com")

	if err := os.WriteFile(filepath.Join(tmp, "LICENSE"), []byte("Custom Title\n\nMIT License\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, ".goreleaser.yml"), []byte("archives:\n  - formats: [zip]\nchecksum:\n  algorithm: sha256\nsboms:\n  - id: archive\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(tmp, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "docs", "index.md"), []byte("# Docs\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	runGit("add", "LICENSE", ".goreleaser.yml", "docs/index.md")
	runGit("commit", "-q", "-m", "initial")

	// Introduce uncommitted docs drift.
	if err := os.WriteFile(filepath.Join(tmp, "docs", "index.md"), []byte("# Updated\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Ordinary commands are allowed untouched.
	var allowOut bytes.Buffer
	if err := executePreToolHook(context.Background(), tmp, strings.NewReader(`{"toolName":"powershell","toolArgs":{"command":"git status"}}`), &allowOut, nil); err != nil {
		t.Fatalf("executePreToolHook(git status) error: %v", err)
	}
	var allowed preToolHookOutput
	if err := json.Unmarshal(bytes.TrimSpace(allowOut.Bytes()), &allowed); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if allowed.PermissionDecision != "" {
		t.Fatalf("expected allow for git status, got %+v", allowed)
	}

	// git push is denied with both docs drift and LICENSE findings.
	var denyOut bytes.Buffer
	if err := executePreToolHook(context.Background(), tmp, strings.NewReader(`{"toolName":"powershell","toolArgs":{"command":"git push origin main"}}`), &denyOut, nil); err != nil {
		t.Fatalf("executePreToolHook(git push) error: %v", err)
	}
	var denied preToolHookOutput
	if err := json.Unmarshal(bytes.TrimSpace(denyOut.Bytes()), &denied); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if denied.PermissionDecision != "deny" {
		t.Fatalf("permissionDecision = %q, want deny", denied.PermissionDecision)
	}
	if !strings.Contains(denied.PermissionDecisionReason, "docs/") ||
		!strings.Contains(denied.PermissionDecisionReason, "MIT License") ||
		!strings.Contains(denied.PermissionDecisionReason, "checksum.ids") {
		t.Fatalf("reason = %q, want docs/, MIT License, and checksum.ids findings", denied.PermissionDecisionReason)
	}
}
