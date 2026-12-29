// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package mcp_server implements the sreagent_mcp_server resource and MCP server data source.
package mcp_server

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
)

var (
	_ datasource.DataSource              = (*MCPServerDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*MCPServerDataSource)(nil)
)

// MCPServerDataSource reads a single MCP server by name from the SRE Agent data plane.
type MCPServerDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_mcp_server data source.
func NewDataSource() datasource.DataSource {
	return &MCPServerDataSource{}
}

func (d *MCPServerDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mcp_server"
}

func mcpServerDataSourceAttributes() map[string]dschema.Attribute {
	return map[string]dschema.Attribute{
		"name": dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Unique name of the MCP server to look up.",
			Validators:          nameValidators(),
		},
		"transport": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "How the agent reaches the MCP server: `http` or `stdio`.",
		},
		"auth_type": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Authentication method: `None`, `AzureARM`, `CustomHeaders`, `BearerToken`, `SpecOAuth`, or `StaticOAuth`. Null if the remote server has no stored method.",
		},
		"identity": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Managed identity for `AzureARM`: `system` or a user-assigned identity's resource ID.",
		},
		"scopes": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "OAuth scopes to request when `auth_type` is `SpecOAuth` or `StaticOAuth`.",
		},
		"header_names": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Names of the HTTP headers stored on the server. The server never returns their values.",
		},
		"require_approval_tools": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Tools of this MCP server that need approval before the agent runs them. `*` means all of its tools.",
		},
		"tools_visible_to_meta_agent": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Tools of this MCP server that the main agent can use. `*` means all of its tools.",
		},
	}
}

func (d *MCPServerDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Reads an Azure SRE Agent Model Context Protocol (MCP) connection by name. The API hides the endpoint, local process settings, and credentials.",
		Attributes:          mcpServerDataSourceAttributes(),
	}
}

func (d *MCPServerDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *MCPServerDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data MCPServerDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent MCP server data source", map[string]any{"name": name})

	env, err := d.client.GetMCPServer(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"MCP Server Not Found",
				fmt.Sprintf("MCP server %q was not found on this agent.", name),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read MCP Server",
			err.Error(),
		)
		return
	}

	state, diags := fromAPIEnvelope(ctx, env, MCPServerResourceModel{})
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	mapped := toDataSourceModel(state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &mapped)...)
}
