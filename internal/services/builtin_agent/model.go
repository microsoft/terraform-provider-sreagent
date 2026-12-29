// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package builtin_agent

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// BuiltinAgentResourceModel maps the sreagent_builtin_agent resource schema.
type BuiltinAgentResourceModel struct {
	Name                 types.String `tfsdk:"name"`
	CustomInstructions   types.String `tfsdk:"custom_instructions"`
	AllowAsTopLevelAgent types.Bool   `tfsdk:"allow_as_top_level_agent"`
	AllowAsSubagent      types.Bool   `tfsdk:"allow_as_subagent"`
}

// BuiltinAgentDataSourceModel maps data.sreagent_builtin_agent.
type BuiltinAgentDataSourceModel struct {
	Name                 types.String `tfsdk:"name"`
	DisplayName          types.String `tfsdk:"display_name"`
	Description          types.String `tfsdk:"description"`
	Instructions         types.String `tfsdk:"instructions"`
	CustomInstructions   types.String `tfsdk:"custom_instructions"`
	AllowAsTopLevelAgent types.Bool   `tfsdk:"allow_as_top_level_agent"`
	AllowAsSubagent      types.Bool   `tfsdk:"allow_as_subagent"`
}

func toAPISettings(plan, prior BuiltinAgentResourceModel) client.BuiltinAgentSettings {
	var patch client.BuiltinAgentSettings
	if !plan.CustomInstructions.Equal(prior.CustomInstructions) {
		patch.CustomInstructions = new(tfconv.OptionalStringPtr(plan.CustomInstructions))
	}
	if !plan.AllowAsTopLevelAgent.Equal(prior.AllowAsTopLevelAgent) {
		patch.AllowAsTopLevelAgent = new(tfconv.OptionalBoolPtr(plan.AllowAsTopLevelAgent))
	}
	if !plan.AllowAsSubagent.Equal(prior.AllowAsSubagent) {
		patch.AllowAsSubagent = new(tfconv.OptionalBoolPtr(plan.AllowAsSubagent))
	}
	return patch
}

// Omitted allow_as_* values stay untracked. Import records every current value.
func fromAPIEnvelope(env *client.BuiltinAgentEnvelope, prior BuiltinAgentResourceModel, importing bool) BuiltinAgentResourceModel {
	state := BuiltinAgentResourceModel{
		Name:               prior.Name,
		CustomInstructions: tfconv.NormalizeOptionalString(env.Properties.CustomInstructions),
	}
	if importing || !prior.AllowAsTopLevelAgent.IsNull() {
		state.AllowAsTopLevelAgent = types.BoolValue(env.Properties.AllowAsTopLevelAgent)
	}
	if importing || !prior.AllowAsSubagent.IsNull() {
		state.AllowAsSubagent = types.BoolValue(env.Properties.AllowAsSubagent)
	}
	return state
}

func mapEnvelopeToDataSourceModel(env *client.BuiltinAgentEnvelope) BuiltinAgentDataSourceModel {
	return BuiltinAgentDataSourceModel{
		Name:                 types.StringValue(env.Name),
		DisplayName:          types.StringValue(env.Properties.DisplayName),
		Description:          types.StringValue(env.Properties.Description),
		Instructions:         types.StringValue(env.Properties.Instructions),
		CustomInstructions:   tfconv.NormalizeOptionalString(env.Properties.CustomInstructions),
		AllowAsTopLevelAgent: types.BoolValue(env.Properties.AllowAsTopLevelAgent),
		AllowAsSubagent:      types.BoolValue(env.Properties.AllowAsSubagent),
	}
}
