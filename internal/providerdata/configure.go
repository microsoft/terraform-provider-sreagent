// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package providerdata extracts typed provider dependencies in resource and data-source Configure hooks.
package providerdata

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
)

// ClientFromProviderData extracts *client.Client from req.ProviderData.
// Returns nil without diagnostics when data is nil. When data has an unexpected type,
// appends an error diagnostic referencing kind (for example "Resource" or "Data Source") and returns nil.
func ClientFromProviderData(data any, kind string, diags *diag.Diagnostics) *client.Client {
	if data == nil {
		return nil
	}
	c, ok := data.(*client.Client)
	if !ok {
		diags.AddError(
			fmt.Sprintf("Unexpected %s Configure Type", kind),
			fmt.Sprintf("Expected *client.Client, got: %T. Please report this issue to the provider maintainers.", data),
		)
		return nil
	}
	return c
}
