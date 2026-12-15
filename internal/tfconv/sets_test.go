// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package tfconv

import (
	"context"
	"reflect"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestStringSetToSorted(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	gotNull, diags := StringSetToSorted(ctx, types.SetNull(types.StringType))
	if diags.HasError() || gotNull == nil || len(gotNull) != 0 {
		t.Fatalf("null set -> (%#v, %v), want empty non-nil slice", gotNull, diags)
	}

	gotUnknown, diags := StringSetToSorted(ctx, types.SetUnknown(types.StringType))
	if diags.HasError() || gotUnknown == nil || len(gotUnknown) != 0 {
		t.Fatalf("unknown set -> (%#v, %v), want empty non-nil slice", gotUnknown, diags)
	}

	in, d := types.SetValueFrom(ctx, types.StringType, []string{"zeta", "alpha", "mid"})
	if d.HasError() {
		t.Fatalf("SetValueFrom: %v", d)
	}
	got, diags := StringSetToSorted(ctx, in)
	if diags.HasError() {
		t.Fatalf("StringSetToSorted: %v", diags)
	}
	want := []string{"alpha", "mid", "zeta"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v", got, want)
	}
}

func TestStringSetFromAPI(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	emptyPrior := types.SetValueMust(types.StringType, []attr.Value{})

	t.Run("empty api with null prior stays null", func(t *testing.T) {
		t.Parallel()
		got, diags := StringSetFromAPI(ctx, nil, types.SetNull(types.StringType))
		if diags.HasError() || !got.IsNull() {
			t.Fatalf("got (%v, %v), want null set", got, diags)
		}
	})

	t.Run("empty api with non-null prior stays empty set", func(t *testing.T) {
		t.Parallel()
		got, diags := StringSetFromAPI(ctx, []string{}, emptyPrior)
		if diags.HasError() || got.IsNull() || len(got.Elements()) != 0 {
			t.Fatalf("got (%v, %v), want empty non-null set", got, diags)
		}
	})

	t.Run("non-empty api with null prior surfaces remote additions", func(t *testing.T) {
		t.Parallel()
		got, diags := StringSetFromAPI(ctx, []string{"RemoteTool"}, types.SetNull(types.StringType))
		if diags.HasError() || got.IsNull() || len(got.Elements()) != 1 {
			t.Fatalf("got (%v, %v), want 1-element set", got, diags)
		}
	})
}
