// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package plugin_marketplace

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
	_ datasource.DataSource              = (*PluginMarketplacesListDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*PluginMarketplacesListDataSource)(nil)
)

// PluginMarketplacesListDataSource lists all connected plugin marketplaces configured on the SRE Agent data plane.
type PluginMarketplacesListDataSource struct {
	client *client.Client
}

// NewListDataSource constructs the sreagent_plugin_marketplaces data source.
func NewListDataSource() datasource.DataSource {
	return &PluginMarketplacesListDataSource{}
}

func (d *PluginMarketplacesListDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_plugin_marketplaces"
}

func (d *PluginMarketplacesListDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Lists all connected Git plugin marketplaces configured on the Azure SRE Agent data-plane instance, sorted deterministically by `name`.",
		Attributes: map[string]dschema.Attribute{
			"plugin_marketplaces": dschema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Connected Git plugin marketplaces configured on the SRE Agent instance.",
				NestedObject: dschema.NestedAttributeObject{
					Attributes: pluginMarketplaceDataSourceAttributes(false),
				},
			},
		},
	}
}

func (d *PluginMarketplacesListDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *PluginMarketplacesListDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	tflog.Debug(ctx, "Listing SRE Agent plugin marketplaces", map[string]any{
		"endpoint": d.client.Endpoint(),
	})

	envelopes, err := d.client.ListPluginMarketplaces(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to List Plugin Marketplaces",
			err.Error(),
		)
		return
	}

	sort.Slice(envelopes, func(i, j int) bool {
		return envelopes[i].Name < envelopes[j].Name
	})

	items := make([]PluginMarketplaceDataSourceModel, 0, len(envelopes))
	for i := range envelopes {
		mapped, diags := mapEnvelopeToDataSourceModel(ctx, &envelopes[i])
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		items = append(items, mapped)
	}

	listVal, diags := types.ListValueFrom(ctx, pluginMarketplaceDataSourceObjectType(), items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := PluginMarketplacesListDataSourceModel{
		PluginMarketplaces: listVal,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
