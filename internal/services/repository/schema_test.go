// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package repository

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestRepositoryURLValidator_NeverEchoesSecrets(t *testing.T) {
	t.Parallel()

	const secret = "s3cr3t-token-value"
	inputs := []string{
		" https://user:" + secret + "@github.com/org/repo",
		"http://user:" + secret + "@github.com/org/repo",
		"https://user:" + secret + "@github.com/org/repo",
		"https://user:" + secret + "@dev.azure.com/myorg/proj/_git/repo",
		"https://github.com/org/repo?token=" + secret,
		"https://user:" + secret + "@github.com:invalidport/org/repo",
	}

	v := repositoryURLValidator{}
	for _, raw := range inputs {
		var resp validator.StringResponse
		v.ValidateString(context.Background(), validator.StringRequest{
			Path:        path.Root("url"),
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
