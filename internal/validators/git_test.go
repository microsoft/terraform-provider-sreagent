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

func TestGitBranchValidator(t *testing.T) {
	t.Parallel()

	check := func(value string) bool {
		var resp validator.StringResponse
		GitBranch().ValidateString(context.Background(), validator.StringRequest{
			Path:        path.Root("branch"),
			ConfigValue: types.StringValue(value),
		}, &resp)
		return !resp.Diagnostics.HasError()
	}

	for _, valid := range []string{"main", "release/v1.2", "user@feature", "feature/a-b_c"} {
		if !check(valid) {
			t.Errorf("GitBranch rejected %q", valid)
		}
	}
	for _, invalid := range []string{
		"", " main", "has space", "a..b", "a//b", "a@{1}", "@", "-a", "/a", ".a", "a/", "a.", "a.lock", "a/.b",
		"a~1", "a^", "a:b", "a?", "a*", "a[b", `a\b`, "a\tb",
	} {
		if check(invalid) {
			t.Errorf("GitBranch accepted %q", invalid)
		}
	}
}

func TestValidateRepositoryDirectoryPath(t *testing.T) {
	t.Parallel()

	for _, valid := range []string{"src", "deploy/prod", ".github", "docs/with space"} {
		if err := ValidateRepositoryDirectoryPath(valid); err != nil {
			t.Errorf("ValidateRepositoryDirectoryPath(%q) unexpected error: %v", valid, err)
		}
		var resp validator.StringResponse
		RepositoryDirectoryPath().ValidateString(context.Background(), validator.StringRequest{
			Path:        path.Root("sparse_checkout_paths"),
			ConfigValue: types.StringValue(valid),
		}, &resp)
		if resp.Diagnostics.HasError() {
			t.Errorf("RepositoryDirectoryPath(%q) unexpected diagnostic: %v", valid, resp.Diagnostics)
		}
	}
	for _, invalid := range []string{"", " src", "src/", "/src", "a//b", "../x", "a/./b", "src/**", `a\b`, "-flag", "!src", ".git/hooks"} {
		if err := ValidateRepositoryDirectoryPath(invalid); err == nil {
			t.Errorf("ValidateRepositoryDirectoryPath(%q) expected error, got nil", invalid)
		}
		var resp validator.StringResponse
		RepositoryDirectoryPath().ValidateString(context.Background(), validator.StringRequest{
			Path:        path.Root("sparse_checkout_paths"),
			ConfigValue: types.StringValue(invalid),
		}, &resp)
		if !resp.Diagnostics.HasError() {
			t.Errorf("RepositoryDirectoryPath(%q) expected diagnostic, got none", invalid)
		}
	}
}
