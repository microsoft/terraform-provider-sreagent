// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package validators

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// CaseInsensitiveUniqueSet returns a set validator that rejects strings that differ only by letter case.
// The agent keeps one of them, so Terraform would otherwise report an inconsistent result after apply.
func CaseInsensitiveUniqueSet() validator.Set {
	return caseInsensitiveUniqueSetValidator{}
}

type caseInsensitiveUniqueSetValidator struct{}

func (v caseInsensitiveUniqueSetValidator) Description(_ context.Context) string {
	return "values must not differ only by letter case"
}

func (v caseInsensitiveUniqueSetValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v caseInsensitiveUniqueSetValidator) ValidateSet(_ context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	seen := make(map[string]string)
	for _, element := range req.ConfigValue.Elements() {
		value, ok := element.(types.String)
		if !ok || value.IsNull() || value.IsUnknown() {
			continue
		}
		key := strings.ToLower(value.ValueString())
		if previous, exists := seen[key]; exists {
			resp.Diagnostics.AddAttributeError(
				req.Path,
				"Duplicate Value",
				fmt.Sprintf("Values %q and %q differ only by letter case. Keep one of them.", previous, value.ValueString()),
			)
			continue
		}
		seen[key] = value.ValueString()
	}
}
