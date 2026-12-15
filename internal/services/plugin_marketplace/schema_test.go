// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package plugin_marketplace

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
)

func TestPluginMarketplaceSourceURLValidator_NeverEchoesSecrets(t *testing.T) {
	t.Parallel()

	const secret = "s3cr3t-token-value"
	inputs := []string{
		" https://user:" + secret + "@github.com/org/repo",
		"http://user:" + secret + "@github.com/org/repo",
		"https://user:" + secret + "@github.com/org/repo",
		"https://github.com/org/repo?token=" + secret,
		"https://user:" + secret + "@github.com:invalidport/org/repo",
		"user:" + secret + "@org/repo",
	}

	v := pluginMarketplaceSourceURLValidator{}
	for _, raw := range inputs {
		var resp validator.StringResponse
		v.ValidateString(context.Background(), validator.StringRequest{
			Path:        path.Root("source_url"),
			ConfigValue: types.StringValue(raw),
		}, &resp)
		if !resp.Diagnostics.HasError() {
			t.Fatalf("expected error for %q", raw)
		}
		for _, d := range resp.Diagnostics {
			if strings.Contains(d.Summary(), secret) || strings.Contains(d.Detail(), secret) {
				t.Errorf("diagnostic leaked secret for %q: %s - %s", raw, d.Summary(), d.Detail())
			}
		}
	}
}

func TestOwnerFromAPI_PreservesTrailingSpaces(t *testing.T) {
	t.Parallel()

	ctx := context.Background()

	obj, diags := ownerFromAPI(ctx, &client.PluginMarketplaceOwner{
		Name: "Platform Team ",
	})
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics: %v", diags)
	}
	if obj.IsNull() {
		t.Fatal("expected non-null owner object")
	}
	var got PluginMarketplaceOwnerModel
	if d := obj.As(ctx, &got, basetypes.ObjectAsOptions{}); d.HasError() {
		t.Fatalf("object decode error: %v", d)
	}
	if got.Name.ValueString() != "Platform Team " {
		t.Fatalf("owner.name = %q, want verbatim %q", got.Name.ValueString(), "Platform Team ")
	}

	blankObj, diags := ownerFromAPI(ctx, &client.PluginMarketplaceOwner{
		Name: "   ",
	})
	if diags.HasError() {
		t.Fatalf("unexpected diagnostics for blank owner: %v", diags)
	}
	if !blankObj.IsNull() {
		t.Fatalf("expected null owner object for whitespace-only name with nil email, got %v", blankObj)
	}
}
