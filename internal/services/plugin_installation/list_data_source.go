// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package plugin_installation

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
	_ datasource.DataSource              = (*PluginInstallationsListDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*PluginInstallationsListDataSource)(nil)
)

// PluginInstallationsListDataSource lists all plugin installations on the SRE Agent data plane.
type PluginInstallationsListDataSource struct {
	client *client.Client
}

// NewListDataSource constructs the sreagent_plugin_installations data source.
func NewListDataSource() datasource.DataSource {
	return &PluginInstallationsListDataSource{}
}

func (d *PluginInstallationsListDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_plugin_installations"
}

func (d *PluginInstallationsListDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Lists all plugin installations configured on the Azure SRE Agent data-plane instance, sorted deterministically by `name`.",
		Attributes: map[string]dschema.Attribute{
			"plugin_installations": dschema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Plugin installations present on the SRE Agent instance.",
				NestedObject: dschema.NestedAttributeObject{
					Attributes: pluginInstallationDataSourceAttributes(false),
				},
			},
		},
	}
}

func (d *PluginInstallationsListDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *PluginInstallationsListDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	tflog.Debug(ctx, "Listing SRE Agent plugin installations", map[string]any{
		"endpoint": d.client.Endpoint(),
	})

	installations, err := d.client.ListPluginInstallations(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to List Plugin Installations",
			err.Error(),
		)
		return
	}

	sort.Slice(installations, func(i, j int) bool {
		return installations[i].Metadata.Name < installations[j].Metadata.Name
	})

	items := make([]PluginInstallationDataSourceModel, 0, len(installations))
	for i := range installations {
		mapped, diags := mapToDataSourceModel(ctx, &installations[i])
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		items = append(items, mapped)
	}

	listVal, diags := types.ListValueFrom(ctx, pluginInstallationDataSourceObjectType(), items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := PluginInstallationsListDataSourceModel{
		PluginInstallations: listVal,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
