// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package tfconv

import (
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// OptionalStringPtr returns a pointer to the string value of v, or nil when v is null or unknown.
func OptionalStringPtr(v types.String) *string {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	s := v.ValueString()
	return &s
}

// ClearableStringPtr returns a pointer to "" when v is null (for PUT routes that preserve
// prior values on null/omission and require "" to clear), nil when v is unknown, and a pointer
// to v's string value otherwise.
func ClearableStringPtr(v types.String) *string {
	if v.IsUnknown() {
		return nil
	}
	if v.IsNull() {
		empty := ""
		return &empty
	}
	s := v.ValueString()
	return &s
}

// OptionalInt64Ptr returns a pointer to the int64 value of v, or nil when v is null or unknown.
func OptionalInt64Ptr(v types.Int64) *int64 {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	n := v.ValueInt64()
	return &n
}

// OptionalBoolPtr returns a pointer to the bool value of v, or nil when v is null or unknown.
func OptionalBoolPtr(v types.Bool) *bool {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	b := v.ValueBool()
	return &b
}

// OptionalFloat64Ptr returns a pointer to the float64 value of v, or nil when v is null or unknown.
func OptionalFloat64Ptr(v types.Float64) *float64 {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	f := v.ValueFloat64()
	return &f
}

// NormalizeOptionalString maps nil or empty string pointers to types.StringNull().
func NormalizeOptionalString(v *string) types.String {
	if v == nil || *v == "" {
		return types.StringNull()
	}
	return types.StringValue(*v)
}

// NormalizeStringValue maps empty strings to types.StringNull().
func NormalizeStringValue(v string) types.String {
	if v == "" {
		return types.StringNull()
	}
	return types.StringValue(v)
}

// NilIfEmpty returns nil when vals is empty so omitempty omits empty slices from JSON payloads.
func NilIfEmpty(vals []string) []string {
	if len(vals) == 0 {
		return nil
	}
	return vals
}

// PreserveCaseName returns prior when apiName matches prior case-insensitively,
// preventing spurious replace diffs or inconsistent-result errors on case-insensitive routes.
func PreserveCaseName(apiName string, prior types.String) types.String {
	if !prior.IsNull() && !prior.IsUnknown() && strings.EqualFold(apiName, prior.ValueString()) {
		return prior
	}
	return types.StringValue(apiName)
}
