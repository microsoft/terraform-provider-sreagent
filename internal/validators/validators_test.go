// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package validators

import (
	"context"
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
