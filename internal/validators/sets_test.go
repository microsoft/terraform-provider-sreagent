// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package validators

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestCaseInsensitiveUniqueSet(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		value     types.Set
		wantError bool
	}{
		{
			name:  "null set",
			value: types.SetNull(types.StringType),
		},
		{
			name:  "unknown set",
			value: types.SetUnknown(types.StringType),
		},
		{
			name:  "distinct values",
			value: types.SetValueMust(types.StringType, []attr.Value{types.StringValue("Get*"), types.StringValue("List*")}),
		},
		{
			name:  "unknown elements ignored",
			value: types.SetValueMust(types.StringType, []attr.Value{types.StringValue("Get*"), types.StringUnknown()}),
		},
		{
			name:      "duplicate differing only by case",
			value:     types.SetValueMust(types.StringType, []attr.Value{types.StringValue("Get*"), types.StringValue("get*")}),
			wantError: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var resp validator.SetResponse
			CaseInsensitiveUniqueSet().ValidateSet(context.Background(), validator.SetRequest{
				Path:        path.Root("allow"),
				ConfigValue: tc.value,
			}, &resp)
			if got := resp.Diagnostics.HasError(); got != tc.wantError {
				t.Errorf("CaseInsensitiveUniqueSet() hasError = %t, want %t (diags: %v)", got, tc.wantError, resp.Diagnostics)
			}
		})
	}
}
