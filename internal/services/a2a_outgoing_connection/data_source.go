// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package a2a_outgoing_connection implements the sreagent_a2a_outgoing_connection resource
// and companion outgoing A2A connection data sources.
package a2a_outgoing_connection

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

var (
	_ datasource.DataSource              = (*A2AOutgoingConnectionDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*A2AOutgoingConnectionDataSource)(nil)
)

// A2AOutgoingConnectionDataSource reads a single outgoing A2A connection by name.
type A2AOutgoingConnectionDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_a2a_outgoing_connection data source.
func NewDataSource() datasource.DataSource {
	return &A2AOutgoingConnectionDataSource{}
}

func (d *A2AOutgoingConnectionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_a2a_outgoing_connection"
}

func a2aOutgoingConnectionDataSourceAttributes(nameRequired bool) map[string]dschema.Attribute {
	nameAttr := dschema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Unique name of the outgoing A2A connection.",
	}
	if nameRequired {
		nameAttr = dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Unique name of the outgoing A2A connection to look up.",
			Validators: []validator.String{
				validators.A2AOutgoingName(),
			},
		}
	}

	return map[string]dschema.Attribute{
		"name": nameAttr,
		"description": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Human-readable description explaining when to delegate work to this remote A2A peer.",
		},
		"agent_card_url": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Absolute HTTPS DNS URL pointing to the remote peer's A2A Agent Card.",
		},
		"enabled": dschema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether this outgoing A2A connection is enabled for delegation.",
		},
		"managed_identity": dschema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Optional managed identity selector used to acquire Microsoft Entra tokens for this peer, or null when using the agent's default managed identity.",
			Attributes: map[string]dschema.Attribute{
				"type": dschema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "Managed identity selector type (`client_id`, `mi_res_id`, `principal_id`, or `object_id`).",
				},
				"value": dschema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "Identifier value matching `type`.",
				},
			},
		},
	}
}

func (d *A2AOutgoingConnectionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "> **Preview:** This data source reads a preview Azure SRE Agent capability and requires `preview = true` in the provider block. Its schema may change before general availability.\n\nReads a single outgoing Agent-to-Agent (A2A) connection by name from the configured Azure SRE Agent data-plane instance.",
		Attributes:          a2aOutgoingConnectionDataSourceAttributes(true),
	}
}

func (d *A2AOutgoingConnectionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *A2AOutgoingConnectionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !providerdata.RequirePreviewDataSource(d.client, "sreagent_a2a_outgoing_connection", &resp.Diagnostics) {
		return
	}

	var data A2AOutgoingConnectionDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent A2A outgoing connection data source", map[string]any{"name": name})

	env, err := d.client.GetA2AOutgoingConnection(ctx, name)
	if err != nil {
		if client.IsEmptyNotFound(err) {
			resp.Diagnostics.AddError(
				"A2A Outgoing Connection Not Found",
				fmt.Sprintf("A2A outgoing connection %q returned HTTP 404 with an empty body on endpoint %q. Verify that Agent-to-Agent (A2A) is enabled on the target SRE Agent instance.", name, d.client.Endpoint()),
			)
			return
		}
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"A2A Outgoing Connection Not Found",
				fmt.Sprintf("A2A outgoing connection %q was not found on endpoint %q.", name, d.client.Endpoint()),
			)
			return
		}
		resp.Diagnostics.AddError("Unable to Read A2A Outgoing Connection", err.Error())
		return
	}

	mapped, diags := mapToDataSourceModel(ctx, env)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &mapped)...)
}
