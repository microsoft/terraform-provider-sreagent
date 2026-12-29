// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package builtin_agent implements the sreagent_builtin_agent resource and companion built-in agent data source.
package builtin_agent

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
	_ datasource.DataSource              = (*BuiltinAgentDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*BuiltinAgentDataSource)(nil)
)

// BuiltinAgentDataSource reads a single builtin agent by name from the SRE Agent data plane.
type BuiltinAgentDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_builtin_agent data source.
func NewDataSource() datasource.DataSource {
	return &BuiltinAgentDataSource{}
}

func (d *BuiltinAgentDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_builtin_agent"
}

func builtinAgentDataSourceAttributes() map[string]dschema.Attribute {
	return map[string]dschema.Attribute{
		"name": dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Name of the built-in agent to look up, for example `azsre_incident_triage`.",
			Validators:          builtinAgentNameValidators(),
		},
		"display_name": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Name shown in the portal.",
		},
		"description": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Short summary of what the agent does.",
		},
		"instructions": dschema.StringAttribute{
			Computed:            true,
			Sensitive:           true,
			MarkdownDescription: "Instructions that ship with the agent. They change with product updates.",
		},
		"custom_instructions": dschema.StringAttribute{
			Computed:            true,
			Sensitive:           true,
			MarkdownDescription: "Instructions added to the ones that ship with the agent.",
		},
		"allow_as_top_level_agent": dschema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether a conversation, trigger, or incoming connection can start this agent directly.",
		},
		"allow_as_subagent": dschema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether other agents can call this agent as a subagent.",
		},
	}
}

func (d *BuiltinAgentDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Reads an agent that ships with Azure SRE Agent, including its shipped instructions and current settings.",
		Attributes:          builtinAgentDataSourceAttributes(),
	}
}

func (d *BuiltinAgentDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *BuiltinAgentDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data BuiltinAgentDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent built-in agent data source", map[string]any{"name": name})

	env, err := d.client.GetBuiltinAgent(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"Built-in Agent Not Found",
				fmt.Sprintf("Built-in agent %q was not found on endpoint %q.", name, d.client.Endpoint()),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Built-in Agent",
			err.Error(),
		)
		return
	}

	mapped := mapEnvelopeToDataSourceModel(env)
	resp.Diagnostics.Append(resp.State.Set(ctx, &mapped)...)
}
