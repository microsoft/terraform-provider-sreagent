// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package providertest

import (
	"context"
	"strings"
	"testing"

	"github.com/microsoft/terraform-provider-sreagent/internal/services/hook"
)

func TestPlanConfigDiagnostics(t *testing.T) {
	t.Parallel()

	provider := ProviderBlock("http://localhost:1")
	cases := []struct {
		name    string
		cfg     string
		want    string
		wantErr string
	}{
		{
			name: "valid resource plans without errors",
			cfg: provider + `
resource "sreagent_hook" "ok" {
  name       = "ok-hook"
  event_type = "Stop"
  type       = "prompt"
  prompt     = "Check stop."
}
`,
		},
		{
			name: "attribute validator error includes summary, path, and detail",
			cfg: provider + `
resource "sreagent_hook" "bad" {
  name       = "bad-hook"
  event_type = "Stop"
  type       = "prompt"
  prompt     = "Check stop."
  timeout    = 0
}
`,
			want: "  with sreagent_hook.bad.timeout\n\nAttribute timeout value must be at least 1",
		},
		{
			name: "valid data source validates without errors",
			cfg: provider + `
data "sreagent_hook" "one" {
  name = "alpha-hook"
}
`,
		},
		{
			name: "missing required argument is rejected before RPCs",
			cfg: provider + `
resource "sreagent_hook" "bad" {
  name = "bad-hook"
}
`,
			wantErr: `missing required argument "event_type"`,
		},
		{
			name: "unknown argument is rejected",
			cfg: provider + `
resource "sreagent_hook" "bad" {
  name       = "bad-hook"
  event_type = "Stop"
  type       = "prompt"
  bogus      = "x"
}
`,
			wantErr: `unsupported argument "bogus"`,
		},
		{
			name: "references are rejected",
			cfg: provider + `
resource "sreagent_hook" "bad" {
  name       = var.name
  event_type = "Stop"
  type       = "prompt"
}
`,
			wantErr: `evaluating "name"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, err := planConfigDiagnostics(context.Background(), ProviderFactories(hook.NewResource, hook.NewDataSource), tc.cfg)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("expected error containing %q, got %v", tc.wantErr, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if tc.want == "" && got != "" {
				t.Fatalf("expected no error diagnostics, got:\n%s", got)
			}
			if !strings.Contains(got, tc.want) {
				t.Fatalf("expected diagnostics containing %q, got:\n%s", tc.want, got)
			}
		})
	}
}
