// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package validators

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestValidateExtensionName(t *testing.T) {
	t.Parallel()

	for _, valid := range []string{"a", "incident-triage", "agent_v1.2", "0-test"} {
		if err := ValidateExtensionName(valid, "skill"); err != nil {
			t.Errorf("ValidateExtensionName(%q) unexpected error: %v", valid, err)
		}
	}

	for _, invalid := range []string{"", " ", "../escape", "a/b", `a\b`, "a..b", "-bad", "has space", "ctrl\x00char", "line\nbreak"} {
		if err := ValidateExtensionName(invalid, "subagent"); err == nil {
			t.Errorf("ValidateExtensionName(%q) expected error, got nil", invalid)
		}
	}
}

func TestExtensionNameValidator(t *testing.T) {
	t.Parallel()

	v := ExtensionName("skill")
	ctx := context.Background()

	var okResp validator.StringResponse
	v.ValidateString(ctx, validator.StringRequest{
		Path:        path.Root("name"),
		ConfigValue: types.StringValue("valid-name"),
	}, &okResp)
	if okResp.Diagnostics.HasError() {
		t.Fatalf("unexpected error for valid-name: %v", okResp.Diagnostics)
	}

	var errResp validator.StringResponse
	v.ValidateString(ctx, validator.StringRequest{
		Path:        path.Root("name"),
		ConfigValue: types.StringValue("../bad"),
	}, &errResp)
	if !errResp.Diagnostics.HasError() {
		t.Fatal("expected error diagnostic for ../bad")
	}
}

func TestNonBlankStringValidator(t *testing.T) {
	t.Parallel()

	v := NonBlankString()
	ctx := context.Background()

	for _, blank := range []string{"", "   ", "\t\n"} {
		var resp validator.StringResponse
		v.ValidateString(ctx, validator.StringRequest{
			Path:        path.Root("description"),
			ConfigValue: types.StringValue(blank),
		}, &resp)
		if !resp.Diagnostics.HasError() {
			t.Errorf("NonBlankString(%q) expected error, got none", blank)
		}
	}

	var okResp validator.StringResponse
	v.ValidateString(ctx, validator.StringRequest{
		Path:        path.Root("description"),
		ConfigValue: types.StringValue("ok"),
	}, &okResp)
	if okResp.Diagnostics.HasError() {
		t.Fatalf("NonBlankString(ok) unexpected error: %v", okResp.Diagnostics)
	}
}

func TestA2AValidators(t *testing.T) {
	t.Parallel()

	if err := ValidateLowercaseUUID("11111111-1111-1111-1111-111111111111", "tenant_id"); err != nil {
		t.Errorf("valid lowercase UUID failed: %v", err)
	}
	for _, bad := range []string{"", "00000000-0000-0000-0000-000000000000", "11111111-1111-1111-1111-11111111111A", "not-a-uuid"} {
		if err := ValidateLowercaseUUID(bad, "tenant_id"); err == nil {
			t.Errorf("ValidateLowercaseUUID(%q) expected error", bad)
		}
	}

	validKey := "11111111-1111-1111-1111-111111111111_22222222-2222-2222-2222-222222222222"
	if err := ValidateA2ACallerKey(validKey); err != nil {
		t.Errorf("ValidateA2ACallerKey(%q) unexpected error: %v", validKey, err)
	}
	for _, bad := range []string{"", "ok-name", "../x", "11111111-1111-1111-1111-111111111111-22222222-2222-2222-2222-222222222222"} {
		if err := ValidateA2ACallerKey(bad); err == nil {
			t.Errorf("ValidateA2ACallerKey(%q) expected error", bad)
		}
	}

	if err := ValidateA2AOutgoingName("peer-agent_01"); err != nil {
		t.Errorf("ValidateA2AOutgoingName valid failed: %v", err)
	}
	for _, bad := range []string{"", "has.dot", "../x", "a/b"} {
		if err := ValidateA2AOutgoingName(bad); err == nil {
			t.Errorf("ValidateA2AOutgoingName(%q) expected error", bad)
		}
	}

	if err := ValidateA2AAgentCardURL("https://peer.swedencentral.azuresre.ai/.well-known/agent-card.json"); err != nil {
		t.Errorf("ValidateA2AAgentCardURL valid failed: %v", err)
	}
	for _, bad := range []string{
		"",
		"http://peer.azuresre.ai/card.json",
		"https://peer.azuresre.ai:8443/card.json",
		"https://user:pass@peer.azuresre.ai/card.json",
		"https://peer.azuresre.ai/card.json#frag",
		"https://127.0.0.1/card.json",
		"https://localhost/card.json",
		"https://peer.azuresre.ai/../card.json",
		"https://Peer.azuresre.ai/card.json",
		"https://peer.azuresre.ai",
	} {
		if err := ValidateA2AAgentCardURL(bad); err == nil {
			t.Errorf("ValidateA2AAgentCardURL(%q) expected error", bad)
		}
	}

	userMI := "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/rg/providers/Microsoft.ManagedIdentity/userAssignedIdentities/caller-mi"
	sysMI := "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/rg/providers/Microsoft.App/agents/caller-agent"
	if err := ValidateA2AManagedIdentityReference("userAssigned", userMI); err != nil {
		t.Errorf("valid userAssigned MI failed: %v", err)
	}
	if err := ValidateA2AManagedIdentityReference("systemAssigned", sysMI); err != nil {
		t.Errorf("valid systemAssigned MI failed: %v", err)
	}
	if err := ValidateA2AManagedIdentityReference("userAssigned", sysMI); err == nil {
		t.Error("expected userAssigned with non-MI resource ID to fail")
	}
}

func TestNonNullMapValues(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	v := NonNullMapValues()

	okMap, diags := types.MapValueFrom(ctx, types.StringType, map[string]string{"a.md": "hello"})
	if diags.HasError() {
		t.Fatalf("MapValueFrom unexpected diags: %v", diags)
	}
	var okResp validator.MapResponse
	v.ValidateMap(ctx, validator.MapRequest{Path: path.Root("additional_files"), ConfigValue: okMap}, &okResp)
	if okResp.Diagnostics.HasError() {
		t.Fatalf("expected no error for non-null map values, got %v", okResp.Diagnostics)
	}

	badMap, diags := types.MapValueFrom(ctx, types.StringType, map[string]types.String{"a.md": types.StringNull()})
	if diags.HasError() {
		t.Fatalf("MapValueFrom unexpected diags: %v", diags)
	}
	var badResp validator.MapResponse
	v.ValidateMap(ctx, validator.MapRequest{Path: path.Root("additional_files"), ConfigValue: badMap}, &badResp)
	if !badResp.Diagnostics.HasError() {
		t.Fatal("expected error for null map entry value, got none")
	}
}

func TestValidateStrictName(t *testing.T) {
	t.Parallel()

	for _, valid := range []string{"a", "_internal", "Triage-Agent_2", strings.Repeat("n", 128)} {
		if err := ValidateStrictName(valid, "hook"); err != nil {
			t.Errorf("ValidateStrictName(%q) unexpected error: %v", valid, err)
		}
	}
	for _, invalid := range []string{"", "has.dot", "has space", "../escape", strings.Repeat("n", 129)} {
		if err := ValidateStrictName(invalid, "hook"); err == nil {
			t.Errorf("ValidateStrictName(%q) expected error, got nil", invalid)
		}
	}
}

func TestAgentModeValidator(t *testing.T) {
	t.Parallel()

	for value, want := range map[string]struct{ errors, warnings int }{
		"review":     {0, 0},
		"autonomous": {0, 0},
		"readonly":   {0, 1},
		"Review":     {1, 0},
	} {
		var resp validator.StringResponse
		AgentMode().ValidateString(context.Background(), validator.StringRequest{
			Path:        path.Root("agent_mode"),
			ConfigValue: types.StringValue(value),
		}, &resp)
		if got := resp.Diagnostics.ErrorsCount(); got != want.errors {
			t.Errorf("AgentMode(%q) errors = %d, want %d", value, got, want.errors)
		}
		if got := resp.Diagnostics.WarningsCount(); got != want.warnings {
			t.Errorf("AgentMode(%q) warnings = %d, want %d", value, got, want.warnings)
		}
	}
}

func TestCustomInstructionsValidator(t *testing.T) {
	t.Parallel()

	for value, wantError := range map[string]bool{
		"Check recent deployments first.": false,
		"Use {single} braces.":            false,
		strings.Repeat("a", 16384):        false,
		strings.Repeat("a", 16385):        true,
		strings.Repeat("\u00e9", 8193):    true,
		"Hello {{name}}":                  true,
		"</User-Instruction>":             true,
	} {
		var resp validator.StringResponse
		CustomInstructions().ValidateString(context.Background(), validator.StringRequest{
			Path:        path.Root("custom_instructions"),
			ConfigValue: types.StringValue(value),
		}, &resp)
		if got := resp.Diagnostics.HasError(); got != wantError {
			t.Errorf("CustomInstructions(%.20q) error = %t, want %t", value, got, wantError)
		}
	}
}

func TestAzureStringValidators(t *testing.T) {
	t.Parallel()

	const identity = "/subscriptions/11111111-2222-3333-4444-555555555555/resourceGroups/rg/providers/Microsoft.ManagedIdentity/userAssignedIdentities/id1"
	cases := map[string]struct {
		validator validator.String
		valid     []string
		invalid   []string
	}{
		"GUID": {
			GUID(),
			[]string{"11111111-2222-3333-4444-555555555555", "ABCDEF01-2222-3333-4444-555555555555"},
			[]string{"", "thread-1", "11111111222233334444555555555555"},
		},
		"UserAssignedIdentityID": {
			UserAssignedIdentityID(),
			[]string{identity, strings.ToLower(identity)},
			[]string{"id1", "11111111-2222-3333-4444-555555555555", identity + "/extra", strings.Replace(identity, "ManagedIdentity", "Web", 1)},
		},
		"KeyVaultKeyURI": {
			KeyVaultKeyURI(),
			[]string{
				"https://kv.vault.azure.net/keys/app", "https://kv.vault.azure.net/keys/app/0123456789abcdef",
				"https://kv.vault.usgovcloudapi.net/keys/app", "https://kv.vault.azure.net/secrets/app",
			},
			[]string{
				"http://kv.vault.azure.net/keys/app", "https://kv.vault.azure.net/certificates/app", "https://kv.vault.azure.net/keys/",
				"https://kv.vault.azure.net/keys/app/", "https://kv.vault.azure.net:8443/keys/app", "https://u:p@kv.vault.azure.net/keys/app",
				"https://kv.vault.azure.net/keys/app?x=1", "https://kv.vault.azure.net/keys/app#x", "kv/keys/app",
			},
		},
	}
	for name, tc := range cases {
		check := func(value string) bool {
			var resp validator.StringResponse
			tc.validator.ValidateString(context.Background(), validator.StringRequest{
				Path:        path.Root("value"),
				ConfigValue: types.StringValue(value),
			}, &resp)
			return !resp.Diagnostics.HasError()
		}
		for _, value := range tc.valid {
			if !check(value) {
				t.Errorf("%s rejected %q", name, value)
			}
		}
		for _, value := range tc.invalid {
			if check(value) {
				t.Errorf("%s accepted %q", name, value)
			}
		}
	}
	if !IsKeyVaultSecretURI("https://kv.vault.azure.net/Secrets/app") || IsKeyVaultSecretURI("https://kv.vault.azure.net/keys/app") {
		t.Error("IsKeyVaultSecretURI must match only the secrets collection")
	}
}
