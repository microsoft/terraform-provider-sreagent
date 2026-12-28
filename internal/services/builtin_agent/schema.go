// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package builtin_agent

import (
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

const nameRule = "must be the name of a built-in agent: `azsre_` followed by lowercase letters, digits, and underscores, for example `azsre_incident_triage`"

var namePattern = regexp.MustCompile(`^azsre_[a-z0-9]+(_[a-z0-9]+)*$`)

func builtinAgentNameValidators() []validator.String {
	return []validator.String{
		stringvalidator.RegexMatches(namePattern, nameRule),
	}
}

func builtinAgentResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version:             0,
		MarkdownDescription: "Manages a built-in agent such as `azsre_incident_triage`. Import the agent first if it has custom instructions, cannot start directly, or can run as a subagent. Import tracks all three settings. Destroying this resource restores all shipped settings and leaves the agent in place. To create your own agent, use `sreagent_subagent`.",
		Attributes: map[string]rschema.Attribute{
			"name": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the built-in agent, for example `azsre_incident_triage` or `azsre_incident_investigator`. The set of built-in agents depends on the agent version. Changing this restores the shipped settings of the previous agent and adopts the new one.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: builtinAgentNameValidators(),
			},
			"custom_instructions": rschema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Instructions added to the ones that ship with the agent. At most 16,384 bytes, without `{{`, `}}`, or `<user-instruction>` tags. Omit to clear.",
				Validators: []validator.String{
					validators.NonBlankString(),
					validators.CustomInstructions(),
				},
			},
			"allow_as_top_level_agent": rschema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Whether a conversation, trigger, or incoming connection can start this agent directly. Omit to leave the setting unmanaged. Removing a tracked value restores the shipped default.",
			},
			"allow_as_subagent": rschema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Whether other agents can call this agent as a subagent. Omit to leave the setting unmanaged. Removing a tracked value restores the shipped default.",
			},
		},
	}
}
