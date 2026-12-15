// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package azure_devops_auth

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
)

var (
	_ datasource.DataSource              = (*AzureDevOpsAuthsListDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AzureDevOpsAuthsListDataSource)(nil)
)

// AzureDevOpsAuthsListDataSource lists all Azure DevOps org auth configurations stored on the SRE Agent data plane.
type AzureDevOpsAuthsListDataSource struct {
	client *client.Client
}

// NewListDataSource constructs the sreagent_azure_devops_auths data source.
func NewListDataSource() datasource.DataSource {
	return &AzureDevOpsAuthsListDataSource{}
}

func (d *AzureDevOpsAuthsListDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_azure_devops_auths"
}

func (d *AzureDevOpsAuthsListDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Lists all Azure DevOps organization authentication configurations stored on the Azure SRE Agent data-plane instance, sorted deterministically by `name`. Never exposes stored tokens.",
		Attributes: map[string]dschema.Attribute{
			"azure_devops_auths": dschema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Azure DevOps organization authentication configurations stored on the SRE Agent instance.",
				NestedObject: dschema.NestedAttributeObject{
					Attributes: azureDevOpsAuthDataSourceAttributes(false),
				},
			},
		},
	}
}

func (d *AzureDevOpsAuthsListDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *AzureDevOpsAuthsListDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	tflog.Debug(ctx, "Listing SRE Agent Azure DevOps auths", map[string]any{
		"endpoint": d.client.Endpoint(),
	})

	auths, err := d.client.ListAzureDevOpsAuths(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to List Azure DevOps Auths",
			err.Error(),
		)
		return
	}

	sort.Slice(auths, func(i, j int) bool {
		return auths[i].Name < auths[j].Name
	})

	items := make([]AzureDevOpsAuthDataSourceModel, 0, len(auths))
	for i := range auths {
		items = append(items, mapViewToDataSourceModel(&auths[i]))
	}

	listVal, diags := types.ListValueFrom(ctx, azureDevOpsAuthDataSourceObjectType(), items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := AzureDevOpsAuthsListDataSourceModel{
		AzureDevOpsAuths: listVal,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
