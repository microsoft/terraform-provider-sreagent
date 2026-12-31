// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package kusto_tool

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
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
	defaultKustoToolMode      = "Auto"
	defaultKustoParameterType = "string"
)

func kustoToolNameValidators() []validator.String {
	return []validator.String{
		validators.StrictName("kusto tool"),
	}
}

func kustoToolResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version:             0,
		MarkdownDescription: "Manages a custom Azure Data Explorer (Kusto) query tool (`KustoTool`) on an Azure SRE Agent data-plane instance. All tool resources share the `/api/v2/extendedAgent/tools` name namespace, so tool names must be unique across Kusto tools, link tools, Python tools, and other extended agent tools.\n\nSet `connector` or `cluster_uri` so the tool has a cluster to query. Changes require a role that can write agent configuration and approve agent actions, such as `SRE Agent Administrator`.",
		Attributes: map[string]rschema.Attribute{
			"name": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Unique tool identifier used in the `/api/v2/extendedAgent/tools` API path (shared across all tool types). Must contain 1 to 128 letters, digits, underscores, or hyphens. Tool names are matched case-insensitively server-side, so use lowercase canonical names to avoid replace diffs after import. Changing this forces a new Kusto tool to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: kustoToolNameValidators(),
			},
			"description": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional human-readable description explaining when the agent should use this Kusto tool.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"connector": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional name of a Kusto data connector configured on the SRE Agent instance.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"cluster_uri": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional direct Azure Data Explorer cluster URI (for example `https://help.kusto.windows.net`).",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"database": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Target Azure Data Explorer database name against which `query` executes.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"query": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "KQL query string with optional `{parameter}` placeholders. Use Terraform's `file(\"${path.module}/...\")` function to load queries from disk.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"parameters": rschema.MapNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Map of input parameters keyed by parameter name, substituted into `{parameter}` placeholders in `query`.",
				Validators: []validator.Map{
					mapvalidator.KeysAre(validators.NonBlankString()),
					validators.NonNullMapValues(),
				},
				NestedObject: rschema.NestedAttributeObject{
					Attributes: map[string]rschema.Attribute{
						"type": rschema.StringAttribute{
							Optional:            true,
							Computed:            true,
							Default:             stringdefault.StaticString(defaultKustoParameterType),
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
				Default:             stringdefault.StaticString(defaultKustoToolMode),
				MarkdownDescription: "Invocation approval mode: `Auto` (invoke automatically) or `Manual` (require user approval). Defaults to `Auto`.",
				Validators: []validator.String{
					stringvalidator.OneOf("Auto", "Manual"),
				},
			},
		},
	}
}
