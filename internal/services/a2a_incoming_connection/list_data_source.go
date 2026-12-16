// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package a2a_incoming_connection

import (
	"context"
	"fmt"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
)

var (
	_ datasource.DataSource              = (*A2AIncomingConnectionsListDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*A2AIncomingConnectionsListDataSource)(nil)
)

// A2AIncomingConnectionsListDataSource lists all incoming A2A connections on the data plane.
type A2AIncomingConnectionsListDataSource struct {
	client *client.Client
}

// NewListDataSource constructs the sreagent_a2a_incoming_connections data source.
func NewListDataSource() datasource.DataSource {
	return &A2AIncomingConnectionsListDataSource{}
}

func (d *A2AIncomingConnectionsListDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_a2a_incoming_connections"
}

func (d *A2AIncomingConnectionsListDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "> **Preview:** This data source reads a preview Azure SRE Agent capability and requires `preview = true` in the provider block. Its schema may change before general availability.\n\nLists all incoming Agent-to-Agent (A2A) connections configured on the Azure SRE Agent data-plane instance, sorted deterministically by `name`.",
		Attributes: map[string]dschema.Attribute{
			"a2a_incoming_connections": dschema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Incoming A2A connections configured on the SRE Agent instance.",
				NestedObject: dschema.NestedAttributeObject{
					Attributes: a2aIncomingConnectionDataSourceAttributes(false),
				},
			},
		},
	}
}

func (d *A2AIncomingConnectionsListDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *A2AIncomingConnectionsListDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !providerdata.RequirePreviewDataSource(d.client, "sreagent_a2a_incoming_connections", &resp.Diagnostics) {
		return
	}

	tflog.Debug(ctx, "Listing SRE Agent A2A incoming connections", map[string]any{"endpoint": d.client.Endpoint()})

	envelopes, err := d.client.ListA2AIncomingConnections(ctx)
	if err != nil {
		if client.IsEmptyNotFound(err) {
			resp.Diagnostics.AddError(
				"Unable to List A2A Incoming Connections",
				fmt.Sprintf("%s. The A2A route returned HTTP 404 with an empty body; verify that Agent-to-Agent (A2A) is enabled on the target SRE Agent instance.", err.Error()),
			)
			return
		}
		resp.Diagnostics.AddError("Unable to List A2A Incoming Connections", err.Error())
		return
	}

	sort.Slice(envelopes, func(i, j int) bool {
		return envelopes[i].Name < envelopes[j].Name
	})

	items := make([]A2AIncomingConnectionDataSourceModel, 0, len(envelopes))
	for i := range envelopes {
		mapped, diags := mapToDataSourceModel(ctx, &envelopes[i])
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		items = append(items, mapped)
	}

	listVal, diags := types.ListValueFrom(ctx, a2aIncomingConnectionDataSourceObjectType(), items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := A2AIncomingConnectionsListDataSourceModel{
		A2AIncomingConnections: listVal,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
