// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package a2a_incoming_connection implements the sreagent_a2a_incoming_connection resource
// and companion incoming A2A connection data sources.
package a2a_incoming_connection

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
	_ datasource.DataSource              = (*A2AIncomingConnectionDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*A2AIncomingConnectionDataSource)(nil)
)

// A2AIncomingConnectionDataSource reads a single incoming A2A connection by canonical caller key.
type A2AIncomingConnectionDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_a2a_incoming_connection data source.
func NewDataSource() datasource.DataSource {
	return &A2AIncomingConnectionDataSource{}
}

func (d *A2AIncomingConnectionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_a2a_incoming_connection"
}

func a2aIncomingConnectionDataSourceAttributes(nameRequired bool) map[string]dschema.Attribute {
	nameAttr := dschema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Canonical incoming A2A connection caller key (`<tenant_id>_<object_id>`).",
	}
	if nameRequired {
		nameAttr = dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Canonical incoming A2A connection caller key (`<lowercase_tenant_id>_<lowercase_object_id>`) to look up.",
			Validators: []validator.String{
				validators.A2ACallerKey(),
			},
		}
	}

	return map[string]dschema.Attribute{
		"name": nameAttr,
		"tenant_id": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Lowercase Microsoft Entra tenant ID (UUID) of the approved calling principal.",
		},
		"object_id": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Lowercase Microsoft Entra object ID (UUID) of the approved calling principal.",
		},
		"handler": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Name of the agent that handles incoming A2A requests from this caller.",
		},
		"caller_display_name": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional human-readable display name for the calling principal, or null when unset.",
		},
		"enabled": dschema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether incoming A2A requests from this caller are currently permitted.",
		},
		"managed_identity_reference": dschema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Optional Azure managed identity resource reference associated with the calling principal, or null when unset.",
			Attributes: map[string]dschema.Attribute{
				"type": dschema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "Managed identity type (`systemAssigned` or `userAssigned`).",
				},
				"resource_id": dschema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "Full Azure resource ID of the calling managed identity.",
				},
			},
		},
	}
}

func (d *A2AIncomingConnectionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "> **Preview:** This data source reads a preview Azure SRE Agent capability and requires `preview = true` in the provider block. Its schema may change before general availability.\n\nReads a single incoming Agent-to-Agent (A2A) connection by canonical caller key from the configured Azure SRE Agent data-plane instance.",
		Attributes:          a2aIncomingConnectionDataSourceAttributes(true),
	}
}

func (d *A2AIncomingConnectionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *A2AIncomingConnectionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	if !providerdata.RequirePreviewDataSource(d.client, "sreagent_a2a_incoming_connection", &resp.Diagnostics) {
		return
	}

	var data A2AIncomingConnectionDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent A2A incoming connection data source", map[string]any{"name": name})

	env, err := d.client.GetA2AIncomingConnection(ctx, name)
	if err != nil {
		if client.IsEmptyNotFound(err) {
			resp.Diagnostics.AddError(
				"A2A Incoming Connection Not Found",
				fmt.Sprintf("A2A incoming connection %q returned HTTP 404 with an empty body on endpoint %q. Verify that Agent-to-Agent (A2A) is enabled on the target SRE Agent instance.", name, d.client.Endpoint()),
			)
			return
		}
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"A2A Incoming Connection Not Found",
				fmt.Sprintf("A2A incoming connection %q was not found on endpoint %q.", name, d.client.Endpoint()),
			)
			return
		}
		resp.Diagnostics.AddError("Unable to Read A2A Incoming Connection", err.Error())
		return
	}

	mapped, diags := mapToDataSourceModel(ctx, env)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &mapped)...)
}
