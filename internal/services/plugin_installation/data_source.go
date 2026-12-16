// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package plugin_installation implements the sreagent_plugin_installation resource and plugin installation data sources.
package plugin_installation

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
	_ datasource.DataSource              = (*PluginInstallationDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*PluginInstallationDataSource)(nil)
)

// PluginInstallationDataSource reads a single plugin installation by name from the SRE Agent data plane.
type PluginInstallationDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_plugin_installation data source.
func NewDataSource() datasource.DataSource {
	return &PluginInstallationDataSource{}
}

func (d *PluginInstallationDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_plugin_installation"
}

func pluginInstallationDataSourceAttributes(nameRequired bool) map[string]dschema.Attribute {
	nameAttr := dschema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Server-generated unique name of the plugin installation.",
	}
	if nameRequired {
		nameAttr = dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Unique name of the plugin installation to look up (for marketplace installs, `<marketplace_name>_<plugin_name>`).",
			Validators:          pluginInstallationNameValidators(),
		}
	}

	return map[string]dschema.Attribute{
		"name": nameAttr,
		"marketplace_name": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Name of the connected plugin marketplace that provided this plugin, or null for standalone installations.",
		},
		"plugin_name": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Name of the installed plugin.",
		},
		"auto_update": dschema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether the background auto-update job keeps this plugin installation updated.",
		},
		"description": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Plugin description resolved at install time, or null when unset.",
		},
		"version": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Plugin version resolved at install time, or null when unset.",
		},
		"source_type": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Resolved plugin source type recorded at install time (`relative`, `github`, or `git-url`).",
		},
		"source_repo": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Resolved source repository identity recorded at install time, or null when unset.",
		},
		"source_url": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Resolved plugin source URL or relative path recorded at install time, or null when unset.",
		},
		"source_commit": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Git commit SHA pinned at install time, or null for legacy unpinned installations.",
		},
		"imported_skills": dschema.ListNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Skills materialized on the SRE Agent by this plugin installation, sorted deterministically by `skill_name`.",
			NestedObject: dschema.NestedAttributeObject{
				Attributes: map[string]dschema.Attribute{
					"skill_name": dschema.StringAttribute{
						Computed:            true,
						MarkdownDescription: "Name of the imported skill created on the SRE Agent.",
					},
					"source_skill_name": dschema.StringAttribute{
						Computed:            true,
						MarkdownDescription: "Original skill name declared in the plugin source.",
					},
					"source_skill_sub_dir": dschema.StringAttribute{
						Computed:            true,
						MarkdownDescription: "Subdirectory within the plugin source containing the skill files.",
					},
				},
			},
		},
		"last_auto_update_at": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Point-in-time UTC timestamp of the last successful background auto-update, or null if none has run.",
		},
		"auto_update_error": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Error message from the last failed background auto-update attempt, or null after a successful run.",
		},
		"auto_update_ref": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Git ref tracked by the background auto-update job, or null when unset.",
		},
		"mcp_connector_status": dschema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Point-in-time MCP connector association summary computed by the agent, or null when unavailable.",
			Attributes: map[string]dschema.Attribute{
				"known_status": dschema.BoolAttribute{
					Computed:            true,
					MarkdownDescription: "Whether the agent has a recorded MCP server snapshot for this installation.",
				},
				"configured": dschema.ListAttribute{
					Computed:            true,
					ElementType:         types.StringType,
					MarkdownDescription: "Sorted names of existing agent connectors matching MCP servers declared by the plugin.",
				},
				"missing": dschema.ListAttribute{
					Computed:            true,
					ElementType:         types.StringType,
					MarkdownDescription: "Sorted names of plugin MCP servers that have no matching connector configured on the agent.",
				},
				"setup_required": dschema.BoolAttribute{
					Computed:            true,
					MarkdownDescription: "Whether one or more plugin MCP servers require manual connector setup.",
				},
			},
		},
	}
}

func (d *PluginInstallationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Reads a single plugin installation by name from the configured Azure SRE Agent data-plane instance.",
		Attributes:          pluginInstallationDataSourceAttributes(true),
	}
}

func (d *PluginInstallationDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *PluginInstallationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data PluginInstallationDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent plugin installation data source", map[string]any{"name": name})

	inst, err := d.client.GetPluginInstallation(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"Plugin Installation Not Found",
				fmt.Sprintf("Plugin installation %q was not found on endpoint %q.", name, d.client.Endpoint()),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Plugin Installation",
			err.Error(),
		)
		return
	}

	mapped, diags := mapToDataSourceModel(ctx, inst)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &mapped)...)
}
