// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package azure_devops_auth implements the sreagent_azure_devops_auth resource and Azure DevOps auth data sources.
package azure_devops_auth

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
)

var (
	_ datasource.DataSource              = (*AzureDevOpsAuthDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AzureDevOpsAuthDataSource)(nil)
)

// AzureDevOpsAuthDataSource reads a single Azure DevOps org auth configuration by organization name.
type AzureDevOpsAuthDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_azure_devops_auth data source.
func NewDataSource() datasource.DataSource {
	return &AzureDevOpsAuthDataSource{}
}

func (d *AzureDevOpsAuthDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_azure_devops_auth"
}

func azureDevOpsAuthDataSourceAttributes(nameRequired bool) map[string]dschema.Attribute {
	nameAttr := dschema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Azure DevOps organization name.",
	}
	if nameRequired {
		nameAttr = dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Azure DevOps organization name to look up.",
			Validators:          azureDevOpsOrgNameValidators(),
		}
	}

	return map[string]dschema.Attribute{
		"name": nameAttr,
		"auth_type": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Authentication method reported by the server (`OAuth`, `Pat`, or `ManagedIdentity`).",
		},
		"identity": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Managed identity identifier when `auth_type` is `ManagedIdentity`, or null otherwise.",
		},
		"federated_client_id": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Federated application (client) ID when configured with `ManagedIdentity`, or null otherwise.",
		},
		"federated_tenant_id": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Federated Microsoft Entra tenant ID when configured with `ManagedIdentity`, or null otherwise.",
		},
		"organization_name": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Normalized Azure DevOps organization scope name (`scope.organizationName`).",
		},
		"expires_on": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Read-only UTC expiration timestamp reported by the server, or null when the credential does not expire.",
		},
		"is_healthy": dschema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Point-in-time health status reported by the server on the last credential check, or null if unchecked.",
		},
		"last_error": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Last credential health error or warning reported by the server, or null when none.",
		},
		"last_checked_at": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "UTC timestamp of the last credential health check reported by the server.",
		},
	}
}

func (d *AzureDevOpsAuthDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Reads a single Azure DevOps organization authentication configuration by organization name from the configured Azure SRE Agent data-plane instance. Never exposes stored tokens.",
		Attributes:          azureDevOpsAuthDataSourceAttributes(true),
	}
}

func (d *AzureDevOpsAuthDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *AzureDevOpsAuthDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data AzureDevOpsAuthDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent Azure DevOps auth data source", map[string]any{"name": name})

	auth, err := d.client.GetAzureDevOpsAuth(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"Azure DevOps Auth Not Found",
				fmt.Sprintf("Azure DevOps auth %q was not found on endpoint %q.", name, d.client.Endpoint()),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Azure DevOps Auth",
			err.Error(),
		)
		return
	}

	mapped := mapViewToDataSourceModel(auth)
	resp.Diagnostics.Append(resp.State.Set(ctx, &mapped)...)
}
