// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package link_tool

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

const (
	defaultLinkToolMode      = "Auto"
	defaultLinkParameterType = "string"
)

func linkToolNameValidators() []validator.String {
	return []validator.String{
		validators.ExtensionName("link tool"),
	}
}

func linkToolResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version:             0,
		MarkdownDescription: "Manages a custom URL template tool (`LinkTool`) on an Azure SRE Agent data-plane instance. All tool resources share the `/api/v2/extendedAgent/tools` name namespace, so tool names must be unique across link tools, Python tools, and other extended agent tools.",
		Attributes: map[string]rschema.Attribute{
			"name": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Unique tool identifier used in the `/api/v2/extendedAgent/tools` API path (shared across all tool types). Must start with an alphanumeric character and contain only letters, digits, dots, underscores, or hyphens (no `/`, `\\`, or `..`). Tool names are matched case-insensitively server-side, so use lowercase canonical names to avoid replace diffs after import. Changing this forces a new link tool to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: linkToolNameValidators(),
			},
			"description": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional human-readable description explaining when the agent should use this link tool.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"template": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "URL template with optional `{parameter}` placeholders (for example `https://docs.contoso.com/runbooks/{service}?region={region}`).",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"parameters": rschema.ListNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Ordered list of input parameters substituted into `{parameter}` placeholders in `template`. Parameter `name` values must be unique.",
				NestedObject: rschema.NestedAttributeObject{
					Attributes: map[string]rschema.Attribute{
						"name": rschema.StringAttribute{
							Required:            true,
							MarkdownDescription: "Unique parameter name matching a placeholder in `template`.",
							Validators: []validator.String{
								validators.NonBlankString(),
							},
						},
						"type": rschema.StringAttribute{
							Optional:            true,
							Computed:            true,
							Default:             stringdefault.StaticString(defaultLinkParameterType),
							MarkdownDescription: "JSON Schema parameter type (for example `string`, `integer`, `number`, or `boolean`). Defaults to `string`.",
							Validators: []validator.String{
								validators.NonBlankString(),
							},
						},
						"description": rschema.StringAttribute{
							Optional:            true,
							MarkdownDescription: "Optional human-readable description of the parameter.",
							Validators: []validator.String{
								validators.NonBlankString(),
							},
						},
						"required": rschema.BoolAttribute{
							Optional:            true,
							Computed:            true,
							Default:             booldefault.StaticBool(false),
							MarkdownDescription: "Whether the parameter is required when invoking the tool. Defaults to `false`.",
						},
					},
				},
			},
			"tool_mode": rschema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(defaultLinkToolMode),
				MarkdownDescription: "Invocation approval mode: `Auto` (invoke automatically) or `Manual` (require user approval). Defaults to `Auto`.",
				Validators: []validator.String{
					stringvalidator.OneOf("Auto", "Manual"),
				},
			},
		},
	}
}
