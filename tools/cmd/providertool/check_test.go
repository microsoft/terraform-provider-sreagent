// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScanGoModLocalReplaces(t *testing.T) {
	t.Parallel()

	t.Run("allows clean go.mod and remote replaces", func(t *testing.T) {
		t.Parallel()
		content := strings.Join([]string{
			"module example.com/provider",
			"",
			"go 1.27.5",
			"",
			"replace github.com/example/old => github.com/example/new v1.2.3",
			"",
			"replace (",
			"\t// github.com/example/commented => ../local-ignored",
			"\tgithub.com/example/a v0.1.0 => github.com/example/b v0.2.0",
			")",
		}, "\n")

		got := scanGoModLocalReplaces("go.mod", content)
		if len(got) != 0 {
			t.Fatalf("expected 0 violations, got %v", got)
		}
	})

	t.Run("flags local filesystem paths across single and block replaces", func(t *testing.T) {
		t.Parallel()
		content := strings.Join([]string{
			"module example.com/provider",
			"",
			"replace example.com/dot => ./local",
			"replace example.com/parent v1.0.0 => ../sibling",
			"replace example.com/abs => /tmp/local-mod",
			`replace example.com/unc => \server\share\mod`,
			`replace example.com/win => C:\dev\local-mod`,
			`replace example.com/win-slash => "D:/dev/my mod"`,
			"replace (",
			"\texample.com/ok => github.com/example/ok v1.0.0",
			"\texample.com/block-local => ../in-block // trailing comment",
			")",
		}, "\n")

		got := scanGoModLocalReplaces("go.mod", content)
		wantTargets := []string{
			`go.mod:3: local replace directive points to "./local"`,
			`go.mod:4: local replace directive points to "../sibling"`,
			`go.mod:5: local replace directive points to "/tmp/local-mod"`,
			`go.mod:6: local replace directive points to "\\server\\share\\mod"`,
			`go.mod:7: local replace directive points to "C:\\dev\\local-mod"`,
			`go.mod:8: local replace directive points to "D:/dev/my mod"`,
			`go.mod:11: local replace directive points to "../in-block"`,
		}
		if len(got) != len(wantTargets) {
			t.Fatalf("got %d violations (%v), want %d (%v)", len(got), got, len(wantTargets), wantTargets)
		}
		for i, want := range wantTargets {
			if got[i] != want {
				t.Errorf("violation[%d] = %q, want %q", i, got[i], want)
			}
		}
	})
}

func TestCheckGoModLocalReplaces_BothRootAndTools(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	toolsDir := filepath.Join(tmp, "tools")
	if err := os.MkdirAll(toolsDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(tmp, "go.mod"), []byte("module example.com/root\n\ngo 1.27\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(toolsDir, "go.mod"), []byte("module example.com/tools\n\ngo 1.27\n\nreplace example.com/local => ./sub\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := checkGoModLocalReplaces(tmp)
	if err != nil {
		t.Fatalf("checkGoModLocalReplaces() error: %v", err)
	}
	if len(got) != 1 || !strings.Contains(got[0], `tools/go.mod:5: local replace directive points to "./sub"`) {
		t.Fatalf("got %v, want single tools/go.mod violation", got)
	}
}

func TestCheckSpecTODOs(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	specDir := filepath.Join(tmp, "spec", "resources")
	if err := os.MkdirAll(specDir, 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(specDir, "clean.md"), []byte("# Clean Spec\n\nVerified.\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(specDir, "pending.md"), []byte("# Pending\n\n- TODO: probe live endpoint\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	got, err := checkSpecTODOs(tmp)
	if err != nil {
		t.Fatalf("checkSpecTODOs() error: %v", err)
	}
	if len(got) != 1 || !strings.Contains(got[0], "spec/resources/pending.md:3:") {
		t.Fatalf("got %v, want single pending.md:3 finding", got)
	}
}

func TestCheckLicenseFile(t *testing.T) {
	t.Parallel()

	t.Run("accepts MIT License first line", func(t *testing.T) {
		t.Parallel()
		tmp := t.TempDir()
		if err := os.WriteFile(filepath.Join(tmp, "LICENSE"), []byte("MIT License\n\nCopyright (c) Microsoft Corporation.\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := checkLicenseFile(tmp); err != nil {
			t.Fatalf("checkLicenseFile() unexpected error: %v", err)
		}
	})

	t.Run("rejects custom title line above MIT License", func(t *testing.T) {
		t.Parallel()
		tmp := t.TempDir()
		if err := os.WriteFile(filepath.Join(tmp, "LICENSE"), []byte("Project Title\n\nMIT License\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := checkLicenseFile(tmp); err == nil {
			t.Fatal("checkLicenseFile() expected error for custom title line, got nil")
		}
	})
}

func TestScanPublicHygieneContent(t *testing.T) {
	t.Parallel()

	if got := scanPublicHygieneContent("README.md", "Public docs for registry.terraform.io/microsoft/sreagent\n", publicHygieneRules); len(got) != 0 {
		t.Fatalf("expected 0 findings on clean content, got %v", got)
	}
	if got := scanPublicHygieneContent("README.md", "-----BEGIN RSA PRIVATE KEY-----\n", publicHygieneRules); len(got) != 1 {
		t.Fatalf("expected 1 finding for private key block, got %v", got)
	}
}

func TestPrivateDenylistRules(t *testing.T) {
	t.Parallel()

	rules := privateDenylistRules([]string{"# comment", "", " Zqterm \r", "zqterm", "other.term"})
	if len(rules) != 2 {
		t.Fatalf("expected 2 deduplicated rules, got %d", len(rules))
	}
	for _, line := range []string{"Route ZQTERM incidents.\n", "type = \"zqterm\"\n", "see other.term here\n"} {
		got := scanPublicHygieneContent("README.md", line, rules)
		if len(got) != 1 {
			t.Fatalf("expected 1 finding for %q, got %v", line, got)
		}
		if strings.Contains(strings.ToLower(got[0]), "zqterm") || strings.Contains(got[0], "other.term") {
			t.Fatalf("finding must not echo the private term: %q", got[0])
		}
	}
	if got := scanPublicHygieneContent("README.md", "\"zqtermFilterSettings\": null\nanother_term\n", rules); len(got) != 0 {
		t.Fatalf("expected no findings for longer identifiers, got %v", got)
	}
}

func TestLoadPrivateDenylistRules_Env(t *testing.T) {
	t.Setenv(privateDenylistEnv, "zqterm, second-term\nthird")
	if got := loadPrivateDenylistRules(t.TempDir()); len(got) != 3 {
		t.Fatalf("expected 3 rules from env, got %d", len(got))
	}
}

func TestValidateGoReleaserChecksumConfig(t *testing.T) {
	t.Parallel()

	t.Run("accepts explicit archive id filtering when sboms are enabled", func(t *testing.T) {
		t.Parallel()
		cfg := strings.Join([]string{
			"archives:",
			"  - id: provider",
			"    formats: [zip]",
			"checksum:",
			"  ids:",
			"    - provider",
			"sboms:",
			"  - id: archive",
			"    artifacts: archive",
		}, "\n")
		if err := validateGoReleaserChecksumConfig(cfg); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("rejects sboms without checksum.ids", func(t *testing.T) {
		t.Parallel()
		cfg := strings.Join([]string{
			"archives:",
			"  - formats: [zip]",
			"checksum:",
			"  algorithm: sha256",
			"sboms:",
			"  - id: archive",
			"    artifacts: archive",
		}, "\n")
		if err := validateGoReleaserChecksumConfig(cfg); err == nil {
			t.Fatal("expected error when sboms are configured without checksum.ids")
		}
	})

	t.Run("rejects checksum.ids referencing an sbom id", func(t *testing.T) {
		t.Parallel()
		cfg := strings.Join([]string{
			"archives:",
			"  - id: provider",
			"checksum:",
			"  ids: [provider, archive]",
			"sboms:",
			"  - id: archive",
		}, "\n")
		if err := validateGoReleaserChecksumConfig(cfg); err == nil {
			t.Fatal("expected error when checksum.ids includes an sbom id")
		}
	})

	t.Run("rejects implicit default sbom id collision", func(t *testing.T) {
		t.Parallel()
		cfg := strings.Join([]string{
			"archives:",
			"    - id: default",
			"checksum:",
			"    ids:",
			"        - default",
			"sboms:",
			"    - artifacts: archive",
		}, "\n")
		if err := validateGoReleaserChecksumConfig(cfg); err == nil {
			t.Fatal("expected error when checksum.ids matches implicit default sbom id")
		}
	})

	t.Run("allows config without sboms", func(t *testing.T) {
		t.Parallel()
		cfg := strings.Join([]string{
			"archives:",
			"  - formats: [zip]",
			"checksum:",
			"  algorithm: sha256",
		}, "\n")
		if err := validateGoReleaserChecksumConfig(cfg); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	})
}
