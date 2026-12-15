// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package subagent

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
	_ datasource.DataSource              = (*SubagentsListDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*SubagentsListDataSource)(nil)
)

// SubagentsListDataSource lists all subagents configured on the SRE Agent data plane.
type SubagentsListDataSource struct {
	client *client.Client
}

// NewListDataSource constructs the sreagent_subagents data source.
func NewListDataSource() datasource.DataSource {
	return &SubagentsListDataSource{}
}

func (d *SubagentsListDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_subagents"
}

func (d *SubagentsListDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Lists all custom subagents configured on the Azure SRE Agent data-plane instance, sorted deterministically by `name`.",
		Attributes: map[string]dschema.Attribute{
			"subagents": dschema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Custom subagents configured on the SRE Agent instance.",
				NestedObject: dschema.NestedAttributeObject{
					Attributes: subagentDataSourceAttributes(false),
				},
			},
		},
	}
}

func (d *SubagentsListDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *SubagentsListDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	tflog.Debug(ctx, "Listing SRE Agent subagents", map[string]any{
		"endpoint": d.client.Endpoint(),
	})

	envelopes, err := d.client.ListSubagents(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to List Subagents",
			err.Error(),
		)
		return
	}

	sort.Slice(envelopes, func(i, j int) bool {
		return envelopes[i].Name < envelopes[j].Name
	})

	items := make([]SubagentDataSourceModel, 0, len(envelopes))
	for i := range envelopes {
		mapped, diags := mapEnvelopeToDataSourceModel(ctx, &envelopes[i])
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		items = append(items, mapped)
	}

	subagentsList, diags := types.ListValueFrom(ctx, subagentDataSourceObjectType(), items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := SubagentsListDataSourceModel{
		Subagents: subagentsList,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
