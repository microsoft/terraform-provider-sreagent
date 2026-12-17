// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package client_config implements the sreagent_client_config data source,
// exposing resolved non-secret provider configuration metadata.
package client_config

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
)

var (
	_ datasource.DataSource              = (*ClientConfigDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ClientConfigDataSource)(nil)
)

// ClientConfigDataSource exposes resolved non-secret configuration of the active sreagent provider.
type ClientConfigDataSource struct {
	client *client.Client
}

// ClientConfigDataSourceModel maps data.sreagent_client_config attributes.
type ClientConfigDataSourceModel struct {
	Endpoint          types.String `tfsdk:"endpoint"`
	AgentResourceID   types.String `tfsdk:"agent_resource_id"`
	SubscriptionID    types.String `tfsdk:"subscription_id"`
	ResourceGroupName types.String `tfsdk:"resource_group_name"`
	AgentName         types.String `tfsdk:"agent_name"`
	TenantID          types.String `tfsdk:"tenant_id"`
	TokenScope        types.String `tfsdk:"token_scope"`
	Preview           types.Bool   `tfsdk:"preview"`
}

// NewDataSource constructs the sreagent_client_config data source.
func NewDataSource() datasource.DataSource {
	return &ClientConfigDataSource{}
}

func (d *ClientConfigDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_client_config"
}

func (d *ClientConfigDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Reads the resolved non-secret configuration of the active `sreagent` provider block, including the effective data-plane `endpoint` (whether configured directly or discovered through ARM).",
		Attributes: map[string]dschema.Attribute{
			"endpoint": dschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Normalized HTTPS base URL of the configured Azure SRE Agent data-plane endpoint.",
			},
			"agent_resource_id": dschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Canonical Azure Resource Manager ID of the SRE Agent when ARM coordinates or `agent_resource_id` were configured, or null when only `endpoint` was provided.",
			},
			"subscription_id": dschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Configured Azure subscription ID when provided via `agent_resource_id`, `subscription_id`, or environment variables, or null when unset.",
			},
			"resource_group_name": dschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Configured Azure resource group name when provided via `agent_resource_id`, `resource_group_name`, or `SREAGENT_RESOURCE_GROUP_NAME`, or null when unset.",
			},
			"agent_name": dschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Configured Azure SRE Agent resource name when provided via `agent_resource_id`, `agent_name`, or `SREAGENT_AGENT_NAME`, or null when unset.",
			},
			"tenant_id": dschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Configured Microsoft Entra tenant ID when provided via `tenant_id` or environment variables, or null when unset.",
			},
			"token_scope": dschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Effective Microsoft Entra OAuth2 scope requested for data-plane API tokens.",
			},
			"preview": dschema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether provider-level `preview` opt-in is enabled.",
			},
		},
	}
}

func (d *ClientConfigDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *ClientConfigDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	cfg := d.client.ClientConfig()
	state := ClientConfigDataSourceModel{
		Endpoint:          types.StringValue(cfg.Endpoint),
		AgentResourceID:   nullableString(cfg.AgentResourceID),
		SubscriptionID:    nullableString(cfg.SubscriptionID),
		ResourceGroupName: nullableString(cfg.ResourceGroupName),
		AgentName:         nullableString(cfg.AgentName),
		TenantID:          nullableString(cfg.TenantID),
		TokenScope:        types.StringValue(cfg.TokenScope),
		Preview:           types.BoolValue(cfg.Preview),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func nullableString(v string) types.String {
	if v == "" {
		return types.StringNull()
	}
	return types.StringValue(v)
}
