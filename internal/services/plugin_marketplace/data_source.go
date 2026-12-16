// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package plugin_marketplace implements the sreagent_plugin_marketplace resource and plugin marketplace data sources.
package plugin_marketplace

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
	_ datasource.DataSource              = (*PluginMarketplaceDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*PluginMarketplaceDataSource)(nil)
)

// PluginMarketplaceDataSource reads a single connected plugin marketplace by name from the SRE Agent data plane.
type PluginMarketplaceDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_plugin_marketplace data source.
func NewDataSource() datasource.DataSource {
	return &PluginMarketplaceDataSource{}
}

func (d *PluginMarketplaceDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_plugin_marketplace"
}

func pluginMarketplaceDataSourceAttributes(nameRequired bool) map[string]dschema.Attribute {
	nameAttr := dschema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Unique name of the plugin marketplace.",
	}
	if nameRequired {
		nameAttr = dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Unique name of the plugin marketplace to look up.",
			Validators:          pluginMarketplaceNameValidators(),
		}
	}

	return map[string]dschema.Attribute{
		"name": nameAttr,
		"source_type": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Plugin marketplace source type (`github` or `git-url`).",
		},
		"source_url": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Git repository location (`owner/repo` shorthand or `https://` clone URL).",
		},
		"description": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional human-readable description of the plugin marketplace.",
		},
		"owner": dschema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Optional owner metadata for the plugin marketplace, or null when unset.",
			Attributes: map[string]dschema.Attribute{
				"name": dschema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "Display name of the marketplace owner or maintaining team.",
				},
				"email": dschema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "Optional contact email address for the marketplace owner.",
				},
			},
		},
		"credentials": dschema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Read-only per-marketplace credential metadata reported by the agent, or null when unset. Never exposes stored tokens.",
			Attributes: map[string]dschema.Attribute{
				"auth_method": dschema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "Configured per-marketplace credential mode (`host-default` or `pat`).",
				},
			},
		},
		"clone_status": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Point-in-time Git clone status reported by the agent (for example `Cloning`, `Ready`, or `Failed`).",
		},
		"clone_operation_id": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Identifier of the latest background Git clone operation reported by the agent.",
		},
		"authentication_mode": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Host authentication mode reported by the agent (for example `shared`), or null when unset.",
		},
		"authentication_provider": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Connected host authentication provider reported by the agent (for example `gitHub` or `azureDevOps`), or null when unset.",
		},
		"authentication_healthy": dschema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether the connected host authentication was reported healthy on the last check, or null when unset.",
		},
	}
}

func (d *PluginMarketplaceDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Reads a single connected Git plugin marketplace by name from the configured Azure SRE Agent data-plane instance.",
		Attributes:          pluginMarketplaceDataSourceAttributes(true),
	}
}

func (d *PluginMarketplaceDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *PluginMarketplaceDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data PluginMarketplaceDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent plugin marketplace data source", map[string]any{"name": name})

	env, err := d.client.GetPluginMarketplace(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"Plugin Marketplace Not Found",
				fmt.Sprintf("Plugin marketplace %q was not found on endpoint %q.", name, d.client.Endpoint()),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Plugin Marketplace",
			err.Error(),
		)
		return
	}

	mapped, diags := mapEnvelopeToDataSourceModel(ctx, env)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &mapped)...)
}
