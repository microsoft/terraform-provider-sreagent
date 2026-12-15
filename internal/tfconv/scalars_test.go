// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package tfconv

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestOptionalScalarPtrs(t *testing.T) {
	t.Parallel()

	if OptionalStringPtr(types.StringNull()) != nil || OptionalStringPtr(types.StringUnknown()) != nil {
		t.Fatal("OptionalStringPtr should return nil for null/unknown")
	}
	if p := OptionalStringPtr(types.StringValue("abc")); p == nil || *p != "abc" {
		t.Fatalf("OptionalStringPtr(abc) = %v, want abc", p)
	}

	if ClearableStringPtr(types.StringUnknown()) != nil {
		t.Fatal("ClearableStringPtr(unknown) should return nil")
	}
	if p := ClearableStringPtr(types.StringNull()); p == nil || *p != "" {
		t.Fatalf("ClearableStringPtr(null) = %v, want empty string pointer", p)
	}
	if p := ClearableStringPtr(types.StringValue("x")); p == nil || *p != "x" {
		t.Fatalf("ClearableStringPtr(x) = %v, want x", p)
	}

	if OptionalInt64Ptr(types.Int64Null()) != nil || OptionalInt64Ptr(types.Int64Unknown()) != nil {
		t.Fatal("OptionalInt64Ptr should return nil for null/unknown")
	}
	if p := OptionalInt64Ptr(types.Int64Value(42)); p == nil || *p != 42 {
		t.Fatalf("OptionalInt64Ptr(42) = %v, want 42", p)
	}

	if OptionalBoolPtr(types.BoolNull()) != nil || OptionalBoolPtr(types.BoolUnknown()) != nil {
		t.Fatal("OptionalBoolPtr should return nil for null/unknown")
	}
	if p := OptionalBoolPtr(types.BoolValue(true)); p == nil || !*p {
		t.Fatalf("OptionalBoolPtr(true) = %v, want true", p)
	}

	if OptionalFloat64Ptr(types.Float64Null()) != nil || OptionalFloat64Ptr(types.Float64Unknown()) != nil {
		t.Fatal("OptionalFloat64Ptr should return nil for null/unknown")
	}
	if p := OptionalFloat64Ptr(types.Float64Value(0.5)); p == nil || *p != 0.5 {
		t.Fatalf("OptionalFloat64Ptr(0.5) = %v, want 0.5", p)
	}
}

func TestNormalizeAndHelpers(t *testing.T) {
	t.Parallel()

	empty := ""
	val := "hello"
	if !NormalizeOptionalString(nil).IsNull() || !NormalizeOptionalString(&empty).IsNull() {
		t.Fatal("NormalizeOptionalString(nil/empty) should return StringNull")
	}
	if got := NormalizeOptionalString(&val); got.ValueString() != "hello" {
		t.Fatalf("NormalizeOptionalString(hello) = %v", got)
	}

	if !NormalizeStringValue("").IsNull() {
		t.Fatal("NormalizeStringValue(empty) should return StringNull")
	}
	if got := NormalizeStringValue("ok"); got.ValueString() != "ok" {
		t.Fatalf("NormalizeStringValue(ok) = %v", got)
	}

	if NilIfEmpty([]string{}) != nil {
		t.Fatal("NilIfEmpty(empty) should return nil")
	}
	if got := NilIfEmpty([]string{"a"}); len(got) != 1 || got[0] != "a" {
		t.Fatalf("NilIfEmpty([a]) = %v", got)
	}

	if got := PreserveCaseName("My-Skill", types.StringValue("my-skill")); got.ValueString() != "my-skill" {
		t.Fatalf("PreserveCaseName same-fold = %q, want my-skill", got.ValueString())
	}
	if got := PreserveCaseName("other", types.StringValue("my-skill")); got.ValueString() != "other" {
		t.Fatalf("PreserveCaseName different = %q, want other", got.ValueString())
	}
	if got := PreserveCaseName("My-Skill", types.StringNull()); got.ValueString() != "My-Skill" {
		t.Fatalf("PreserveCaseName null prior = %q, want My-Skill", got.ValueString())
	}
}
