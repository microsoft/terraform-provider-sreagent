// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package providerdata

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
)

// RequirePreview verifies that provider-level preview mode is enabled before managing a preview
// resource. Returns true when preview is enabled; otherwise appends an error diagnostic and
// returns false.
func RequirePreview(c *client.Client, resourceType string, diags *diag.Diagnostics) bool {
	if c != nil && c.PreviewEnabled() {
		return true
	}
	diags.AddError(
		"Preview Resource Requires Opt-In",
		fmt.Sprintf("%s is a preview resource and requires preview = true in the sreagent provider block (or SREAGENT_PREVIEW=true).", resourceType),
	)
	return false
}

// RequirePreviewDataSource verifies that provider-level preview mode is enabled before reading
// a preview data source. Returns true when preview is enabled; otherwise appends an error
// diagnostic and returns false.
func RequirePreviewDataSource(c *client.Client, dataSourceType string, diags *diag.Diagnostics) bool {
	if c != nil && c.PreviewEnabled() {
		return true
	}
	diags.AddError(
		"Preview Data Source Requires Opt-In",
		fmt.Sprintf("data.%s is a preview data source and requires preview = true in the sreagent provider block (or SREAGENT_PREVIEW=true).", dataSourceType),
	)
	return false
}
