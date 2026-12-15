// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package tfconv converts between Terraform Plugin Framework collection values and API slices.
package tfconv

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// StringSetToSorted converts a Terraform string set to a deterministically sorted non-nil slice.
// Null and unknown sets return an empty non-nil slice.
func StringSetToSorted(ctx context.Context, s types.Set) ([]string, diag.Diagnostics) {
	if s.IsNull() || s.IsUnknown() {
		return []string{}, nil
	}
	var out []string
	diags := s.ElementsAs(ctx, &out, false)
	if diags.HasError() {
		return nil, diags
	}
	if out == nil {
		out = []string{}
	}
	sort.Strings(out)
	return out, diags
}

// StringSetFromAPI converts an API string slice into a Terraform string set.
// When vals is empty, it preserves null when prior is null and returns an empty set otherwise,
// while surfacing non-empty remote additions as drift.
func StringSetFromAPI(ctx context.Context, vals []string, prior types.Set) (types.Set, diag.Diagnostics) {
	if len(vals) == 0 {
		if prior.IsNull() {
			return types.SetNull(types.StringType), nil
		}
		return types.SetValueMust(types.StringType, []attr.Value{}), nil
	}
	return types.SetValueFrom(ctx, types.StringType, vals)
}
