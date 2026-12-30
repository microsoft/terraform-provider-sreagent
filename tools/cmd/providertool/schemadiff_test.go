// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// schemaFixture wraps resource and data source blocks in the
// `terraform providers schema -json` envelope.
func schemaFixture(resources, dataSources string) []byte {
	if dataSources == "" {
		dataSources = "{}"
	}
	return []byte(`{"format_version":"1.0","provider_schemas":{"registry.terraform.io/microsoft/sreagent":{
		"provider":{"version":0,"block":{"attributes":{"endpoint":{"type":"string","description":"d","optional":true}}}},
		"resource_schemas":` + resources + `,
		"data_source_schemas":` + dataSources + `}}}`)
}

const baseResources = `{
	"sreagent_skill":{"version":0,"block":{"attributes":{
		"name":{"type":"string","description":"Name.","required":true},
		"description":{"type":"string","optional":true},
		"tools":{"type":["set","string"],"optional":true,"computed":true},
		"created_at":{"type":"string","computed":true},
		"settings":{"nested_type":{"nesting_mode":"single","attributes":{
			"mode":{"type":"string","optional":true},
			"level":{"type":"number","optional":true}
		}},"optional":true}
	}}},
	"sreagent_hook":{"version":0,"block":{"attributes":{"name":{"type":"string","required":true}}}}
}`

const baseDataSources = `{"sreagent_skill":{"version":0,"block":{"attributes":{
	"name":{"type":"string","required":true},
	"description":{"type":"string","computed":true}
}}}}`

func mustSnapshot(t *testing.T, raw []byte) *schemaSnapshot {
	t.Helper()
	snap, err := snapshotFromTerraformJSON(raw, "v0.0.1")
	if err != nil {
		t.Fatalf("snapshotFromTerraformJSON: %v", err)
	}
	return snap
}

func findingIDs(findings []schemaFinding) []string {
	ids := make([]string, len(findings))
	for i, f := range findings {
		ids[i] = f.ID
	}
	return ids
}

func TestSchemaDiffRules(t *testing.T) {
	t.Parallel()

	base := mustSnapshot(t, schemaFixture(baseResources, baseDataSources))
	cases := []struct {
		name    string
		replace [][2]string
		dataSrc string
		want    []string
	}{
		{name: "unchanged"},
		{
			name:    "description and new optional attribute are compatible",
			replace: [][2]string{{`"description":"Name."`, `"description":"Name of the skill."`}, {`"created_at":`, `"extra":{"type":"string","optional":true},"created_at":`}},
		},
		{
			name:    "Required to Optional is compatible",
			replace: [][2]string{{`"name":{"type":"string","description":"Name.","required":true}`, `"name":{"type":"string","optional":true}`}},
		},
		{
			name:    "removed resource",
			replace: [][2]string{{`"sreagent_hook":{"version":0,"block":{"attributes":{"name":{"type":"string","required":true}}}}`, `"sreagent_other":{"version":0,"block":{}}`}},
			want:    []string{"removed-resource: resource.sreagent_hook"},
		},
		{
			name:    "removed attribute",
			replace: [][2]string{{`"description":{"type":"string","optional":true},`, ``}},
			want:    []string{"removed-attribute: resource.sreagent_skill.description"},
		},
		{
			name:    "removed nested attribute",
			replace: [][2]string{{`"level":{"type":"number","optional":true}`, `"other":{"type":"number","optional":true}`}},
			want:    []string{"removed-attribute: resource.sreagent_skill.settings.level"},
		},
		{
			name:    "type change",
			replace: [][2]string{{`"tools":{"type":["set","string"]`, `"tools":{"type":["list","string"]`}},
			want:    []string{"type-changed: resource.sreagent_skill.tools"},
		},
		{
			name:    "nesting mode change",
			replace: [][2]string{{`"nesting_mode":"single"`, `"nesting_mode":"list"`}},
			want:    []string{"nesting-changed: resource.sreagent_skill.settings"},
		},
		{
			name:    "Optional to Required",
			replace: [][2]string{{`"description":{"type":"string","optional":true}`, `"description":{"type":"string","required":true}`}},
			want:    []string{"optional-to-required: resource.sreagent_skill.description"},
		},
		{
			name:    "new Required attribute",
			replace: [][2]string{{`"created_at":`, `"owner":{"type":"string","required":true},"created_at":`}},
			want:    []string{"new-required: resource.sreagent_skill.owner"},
		},
		{
			name:    "Optional to Computed only",
			replace: [][2]string{{`"tools":{"type":["set","string"],"optional":true,"computed":true}`, `"tools":{"type":["set","string"],"computed":true}`}},
			want:    []string{"no-longer-configurable: resource.sreagent_skill.tools"},
		},
		{
			name:    "Computed to Optional and Computed is compatible",
			replace: [][2]string{{`"created_at":{"type":"string","computed":true}`, `"created_at":{"type":"string","optional":true,"computed":true}`}},
		},
		{
			name:    "removed data source attribute",
			dataSrc: `{"sreagent_skill":{"version":0,"block":{"attributes":{"name":{"type":"string","required":true}}}}}`,
			want:    []string{"removed-attribute: data.sreagent_skill.description"},
		},
		{
			name:    "removed data source",
			dataSrc: `{}`,
			want:    []string{"removed-data-source: data.sreagent_skill"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			res := baseResources
			for _, r := range tc.replace {
				if !strings.Contains(res, r[0]) {
					t.Fatalf("fixture does not contain %q", r[0])
				}
				res = strings.Replace(res, r[0], r[1], 1)
			}
			ds := baseDataSources
			if tc.dataSrc != "" {
				ds = tc.dataSrc
			}
			got := findingIDs(diffSchemas(base, mustSnapshot(t, schemaFixture(res, ds))))
			if !slices.Equal(got, tc.want) {
				t.Errorf("findings = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSchemaDiffExceptions(t *testing.T) {
	t.Parallel()

	findings := []schemaFinding{
		{ID: "removed-attribute: resource.sreagent_skill.description"},
		{ID: "type-changed: resource.sreagent_skill.tools"},
	}
	remaining, problems := applySchemaExceptions(findings, []schemaException{
		{Finding: "removed-attribute: resource.sreagent_skill.description", Reason: "Renamed before any release used it."},
		{Finding: "removed-attribute: resource.sreagent_hook.name", Reason: "Stale entry."},
		{Finding: "type-changed: resource.sreagent_skill.tools"},
	})
	if len(remaining) != 0 {
		t.Errorf("remaining = %v, want none", remaining)
	}
	want := []string{
		`exception "removed-attribute: resource.sreagent_hook.name" matches no finding; remove it`,
		`exception "type-changed: resource.sreagent_skill.tools" has no reason`,
	}
	if !slices.Equal(problems, want) {
		t.Errorf("problems = %q, want %q", problems, want)
	}
}

// TestSchemaCompatibilityCatchesRemoval writes a baseline, removes an
// attribute from the current schema, and checks that the gate fails until a
// reviewed exception accepts the removal.
func TestSchemaCompatibilityCatchesRemoval(t *testing.T) {
	t.Parallel()

	root := t.TempDir()
	if err := writeSchemaSnapshot(filepath.Join(root, filepath.FromSlash(schemaBaselinePath)), mustSnapshot(t, schemaFixture(baseResources, baseDataSources))); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := checkSchemaCompatibility(&out, root, schemaFixture(baseResources, baseDataSources)); err != nil {
		t.Fatalf("unchanged schema: %v\n%s", err, out.String())
	}

	broken := schemaFixture(strings.Replace(baseResources, `"description":{"type":"string","optional":true},`, "", 1), baseDataSources)
	out.Reset()
	err := checkSchemaCompatibility(&out, root, broken)
	if err == nil || !strings.Contains(out.String(), "breaking: removed-attribute: resource.sreagent_skill.description") {
		t.Fatalf("removal not caught: err=%v\n%s", err, out.String())
	}

	exceptions := `[{"finding": "removed-attribute: resource.sreagent_skill.description", "reason": "Test fixture."}]`
	if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(schemaExceptionsPath)), []byte(exceptions), 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := checkSchemaCompatibility(&out, root, broken); err != nil {
		t.Fatalf("reviewed exception not applied: %v\n%s", err, out.String())
	}
}
