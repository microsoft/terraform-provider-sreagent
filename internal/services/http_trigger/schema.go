// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package http_trigger

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

const defaultHTTPTriggerAgentMode = "review"

func httpTriggerNameValidators() []validator.String {
	return []validator.String{
		validators.ExtensionName("HTTP trigger"),
	}
}

func httpTriggerResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version:             0,
		MarkdownDescription: "Manages an inbound HTTP trigger webhook on an Azure SRE Agent data-plane instance.",
		Attributes: map[string]rschema.Attribute{
			"name": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Unique HTTP trigger identifier used in the data-plane API path. Must start with an alphanumeric character and contain only letters, digits, dots, underscores, or hyphens (no `/`, `\\`, or `..`). HTTP trigger names are matched case-sensitively on the data plane. Changing this forces a new HTTP trigger to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: httpTriggerNameValidators(),
			},
			"agent_prompt": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional prompt sent to the agent when an inbound webhook call invokes this trigger.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"description": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional human-readable description of what the HTTP trigger handles.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"agent": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional target subagent name (`sreagent_subagent.name`) that runs the trigger instead of the main agent.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"agent_mode": rschema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(defaultHTTPTriggerAgentMode),
				MarkdownDescription: "Execution mode used for triggered runs: `review` or `autonomous`. Defaults to `review`. Applying `autonomous` requires a role that can approve agent actions, such as `SRE Agent Administrator`.",
				Validators: []validator.String{
					validators.AgentMode(),
				},
			},
			"model_tier": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional model tier override for triggered runs: `ReasoningHeavy`, `ReasoningFast`, `GeneralPurpose`, or `SmallFast` (validated case-insensitively; the server echoes configured casing verbatim).",
				Validators: []validator.String{
					stringvalidator.OneOfCaseInsensitive("ReasoningHeavy", "ReasoningFast", "GeneralPurpose", "SmallFast"),
				},
			},
			"thread_id": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional conversation thread GUID (8-4-4-4-12 hexadecimal format) reused across triggered runs.",
				Validators: []validator.String{
					validators.GUID(),
				},
			},
			"trigger_url": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Server-generated HTTPS webhook URL (`https://<agent-endpoint>/api/v1/httptriggers/trigger/<name>`). Invocations require a Microsoft Entra ID bearer token scoped to the agent data plane (`https://azuresre.dev`).",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"trigger_enabled": rschema.BoolAttribute{
				Computed:            true,
				MarkdownDescription: "Whether the HTTP trigger is enabled on the SRE Agent data plane. Read-only via the extension `PUT` API.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"created_by": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Read-only creator identity recorded by the SRE Agent data plane.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"created_at": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Read-only UTC creation timestamp recorded by the SRE Agent data plane.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}
