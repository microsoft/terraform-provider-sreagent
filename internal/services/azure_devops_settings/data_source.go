// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package azure_devops_settings

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
)

var (
	_ datasource.DataSource              = (*AzureDevOpsSettingsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AzureDevOpsSettingsDataSource)(nil)
)

// AzureDevOpsSettingsDataSource reads the agent-wide Azure DevOps tool settings.
type AzureDevOpsSettingsDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_azure_devops_settings data source.
func NewDataSource() datasource.DataSource {
	return &AzureDevOpsSettingsDataSource{}
}

func (d *AzureDevOpsSettingsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_azure_devops_settings"
}

func (d *AzureDevOpsSettingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = azureDevOpsSettingsDataSourceSchema()
}

func (d *AzureDevOpsSettingsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *AzureDevOpsSettingsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	tflog.Debug(ctx, "Reading SRE Agent Azure DevOps settings data source")

	settings, err := d.client.GetAzureDevOpsSettings(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to Read Azure DevOps Settings", err.Error())
		return
	}
	state := fromAPISettings(settings)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
