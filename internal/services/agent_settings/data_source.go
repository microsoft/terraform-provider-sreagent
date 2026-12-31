// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package agent_settings implements the singleton sreagent_agent_settings resource
// and data.sreagent_agent_settings data source.
package agent_settings

import (
	"context"
	"errors"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
)

var (
	_ datasource.DataSource              = (*AgentSettingsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*AgentSettingsDataSource)(nil)
)

// AgentSettingsDataSource reads the singleton globalSettings/default object from the SRE Agent data plane.
type AgentSettingsDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_agent_settings data source.
func NewDataSource() datasource.DataSource {
	return &AgentSettingsDataSource{}
}

func (d *AgentSettingsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agent_settings"
}

func (d *AgentSettingsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = agentSettingsDataSourceSchema()
}

func (d *AgentSettingsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *AgentSettingsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	tflog.Debug(ctx, "Reading singleton SRE Agent settings data source", map[string]any{"name": client.AgentSettingsSingletonName})

	env, err := d.client.GetAgentSettings(ctx)
	if err != nil {
		if client.IsNotFound(err) {
			env = &client.AgentSettingsEnvelope{
				Name: client.AgentSettingsSingletonName,
			}
		} else {
			resp.Diagnostics.AddError(
				"Unable to Read Agent Settings",
				err.Error(),
			)
			return
		}
	}

	mcpEntries, err := d.client.GetToolSettingsOverrides(ctx, client.ToolSettingsScopeMCP)
	if err != nil && !client.IsNotFound(err) && !errors.Is(err, client.ErrRouteUnavailable) {
		resp.Diagnostics.AddError("Unable to Read MCP Tool Statuses", err.Error())
		return
	}
	customEntries, err := d.client.GetToolSettingsOverrides(ctx, client.ToolSettingsScopeCustom)
	if err != nil && !client.IsNotFound(err) && !errors.Is(err, client.ErrRouteUnavailable) {
		resp.Diagnostics.AddError("Unable to Read Custom Tool Statuses", err.Error())
		return
	}

	mapped, diags := mapEnvelopeToDataSourceModel(ctx, env, mcpEntries, customEntries)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &mapped)...)
}
