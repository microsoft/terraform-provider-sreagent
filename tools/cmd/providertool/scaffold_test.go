// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"go/format"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestScaffoldResource_GeneratesValidFormattedFiles(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	created, data, err := scaffoldResource(tmp, "alert_policy", "/api/v2/extendedAgent/alertPolicies", "AlertPolicy")
	if err != nil {
		t.Fatalf("scaffoldResource() error: %v", err)
	}
	if data.PluralSnake != "alert_policies" || data.Pascal != "AlertPolicy" || data.PluralPascal != "AlertPolicies" || data.TitlePluralNoun != "Alert policies" {
		t.Fatalf("unexpected scaffoldData: %+v", data)
	}

	wantFiles := []string{
		"spec/resources/alert_policy.md",
		"internal/provider/client/alert_policies.go",
		"internal/provider/client/alert_policies_test.go",
		"internal/services/alert_policy/schema.go",
		"internal/services/alert_policy/model.go",
		"internal/services/alert_policy/resource.go",
		"internal/services/alert_policy/data_source.go",
		"internal/services/alert_policy/list_data_source.go",
		"internal/services/alert_policy/resource_test.go",
		"internal/services/alert_policy/resource_acc_test.go",
		"examples/resources/sreagent_alert_policy/resource.tf",
		"examples/resources/sreagent_alert_policy/import.sh",
		"examples/data-sources/sreagent_alert_policy/data-source.tf",
		"examples/data-sources/sreagent_alert_policies/data-source.tf",
	}

	if len(created) != len(wantFiles) {
		t.Fatalf("created %d files, want %d: %v", len(created), len(wantFiles), created)
	}

	for _, rel := range wantFiles {
		abs := filepath.Join(tmp, filepath.FromSlash(rel))
		raw, err := os.ReadFile(abs)
		if err != nil {
			t.Fatalf("expected generated file %s: %v", rel, err)
		}
		if len(bytes.TrimSpace(raw)) == 0 {
			t.Errorf("generated file %s is empty", rel)
		}

		if strings.HasSuffix(rel, ".go") {
			if err := checkGoFileHeader(abs); err != nil {
				t.Errorf("%s header check failed: %v", rel, err)
			}
			formatted, err := format.Source(raw)
			if err != nil {
				t.Errorf("%s failed go/format: %v", rel, err)
			} else if !bytes.Equal(raw, formatted) {
				t.Errorf("%s is not gofmt-formatted", rel)
			}
		}

		if strings.HasSuffix(rel, ".md") {
			if issues := checkDocStyleContent(rel, string(raw)); len(issues) > 0 {
				t.Errorf("%s has doc style issues: %v", rel, issues)
			}
		}
	}

	// Re-running scaffold must refuse to overwrite existing files.
	if _, _, err := scaffoldResource(tmp, "alert_policy", "/api/v2/extendedAgent/alertPolicies", "AlertPolicy"); err == nil || !strings.Contains(err.Error(), "refusing to overwrite") {
		t.Fatalf("second scaffoldResource() err = %v, want refusing to overwrite error", err)
	}
}

func TestScaffoldResource_PluralizesChSuffix(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir()
	created, data, err := scaffoldResource(tmp, "alert_match", "/api/v2/extendedAgent/alertMatches", "AlertMatch")
	if err != nil {
		t.Fatalf("scaffoldResource() error: %v", err)
	}
	if data.PluralSnake != "alert_matches" || data.Pascal != "AlertMatch" || data.PluralPascal != "AlertMatches" {
		t.Fatalf("unexpected scaffoldData for alert_match: %+v", data)
	}

	wantPluralFiles := []string{
		"internal/provider/client/alert_matches.go",
		"internal/provider/client/alert_matches_test.go",
		"examples/data-sources/sreagent_alert_matches/data-source.tf",
	}
	joined := strings.Join(created, "\n")
	for _, want := range wantPluralFiles {
		if !strings.Contains(joined, want) {
			t.Errorf("created files missing %q:\n%s", want, joined)
		}
	}
}
