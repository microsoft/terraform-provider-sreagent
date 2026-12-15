// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package common_prompt

import (
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

func commonPromptNameValidators() []validator.String {
	return []validator.String{
		validators.ExtensionName("common prompt"),
	}
}

func commonPromptResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version: 0,
		MarkdownDescription: "Manages a named, reusable prompt snippet (`CommonPrompt`) on an Azure SRE Agent data-plane instance (`/api/v2/extendedAgent/commonprompts`). Subagents can reference these snippets by name through `commonPrompts`, and the Azure CLI manages them under `az sre instructions`.\n\n" +
			"This resource does not configure the agent-wide Custom instructions box in the portal. Use `sreagent_agent_settings.custom_instructions` for agent-wide custom instructions.",
		Attributes: map[string]rschema.Attribute{
			"name": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Unique common prompt identifier used in the data-plane API path. Must start with an alphanumeric character and contain only letters, digits, dots, underscores, or hyphens (no `/`, `\\`, or `..`). Common prompt names are matched case-insensitively server-side, so use lowercase canonical names to avoid replace diffs after import. Changing this forces a new common prompt to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: commonPromptNameValidators(),
			},
			"prompt": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Reusable prompt text stored in `properties.prompt`. Must be non-blank. Use `file(\"${path.module}/...\")` to load longer prompt fragments from disk.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
		},
	}
}
