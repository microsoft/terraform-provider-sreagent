// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package plugin_installation

import (
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

func pluginInstallationNameValidators() []validator.String {
	return []validator.String{
		validators.ExtensionName("plugin installation"),
	}
}

func pluginMarketplaceNameValidators() []validator.String {
	return []validator.String{
		validators.ExtensionName("plugin marketplace"),
	}
}

func pluginNameValidators() []validator.String {
	return []validator.String{
		validators.ExtensionName("plugin"),
	}
}

func pluginInstallationResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version:             0,
		MarkdownDescription: "Installs and manages a plugin from a connected `sreagent_plugin_marketplace` on an Azure SRE Agent data-plane instance. Creation runs the server plugin install pipeline to materialize imported skills and pin `source_commit`. Deletion removes the installation and its imported skills while leaving manually configured connectors intact.",
		Attributes: map[string]rschema.Attribute{
			"name": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Server-generated installation identifier (`<marketplace_name>_<plugin_name>`), used in the data-plane API path and as the `terraform import` ID.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"marketplace_name": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the connected `sreagent_plugin_marketplace` providing the plugin. Must start with an alphanumeric character and contain only letters, digits, dots, underscores, or hyphens. Changing this forces a new plugin installation to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: pluginMarketplaceNameValidators(),
			},
			"plugin_name": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the plugin declared in the marketplace manifest. Must start with an alphanumeric character and contain only letters, digits, dots, underscores, or hyphens. Changing this forces a new plugin installation to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: pluginNameValidators(),
			},
			"auto_update": rschema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Whether the background auto-update job keeps this plugin installation updated from its upstream source. Defaults to `false`. Updated in place without reinstalling.",
			},
			"description": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Plugin description resolved from the marketplace manifest at install time, or null when unset.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"version": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Plugin version resolved from the marketplace manifest at install time, or null when unset.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"source_type": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Resolved plugin source type recorded at install time (for example `relative`, `github`, or `git-url`).",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"source_repo": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Resolved source repository identity recorded at install time (for example `owner/repo`), or null when unset.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"source_url": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Resolved source URL or relative plugin path recorded at install time, or null when unset.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"source_commit": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Git commit SHA captured by the server install pipeline to pin the installed plugin snapshot.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"imported_skills": rschema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Skills materialized on the SRE Agent by the plugin install pipeline, sorted deterministically by `skill_name`.",
				PlanModifiers: []planmodifier.List{
					listplanmodifier.UseStateForUnknown(),
				},
				NestedObject: rschema.NestedAttributeObject{
					Attributes: map[string]rschema.Attribute{
						"skill_name": rschema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "Name of the imported skill created on the SRE Agent.",
						},
						"source_skill_name": rschema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "Original skill name declared in the plugin source.",
						},
						"source_skill_sub_dir": rschema.StringAttribute{
							Computed:            true,
							MarkdownDescription: "Subdirectory within the plugin source containing the skill files.",
						},
					},
				},
			},
		},
	}
}
