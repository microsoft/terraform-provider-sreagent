// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package http_trigger

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// HTTPTriggerResourceModel maps the sreagent_http_trigger resource schema.
type HTTPTriggerResourceModel struct {
	Name           types.String `tfsdk:"name"`
	AgentPrompt    types.String `tfsdk:"agent_prompt"`
	Description    types.String `tfsdk:"description"`
	Agent          types.String `tfsdk:"agent"`
	AgentMode      types.String `tfsdk:"agent_mode"`
	ModelTier      types.String `tfsdk:"model_tier"`
	ThreadID       types.String `tfsdk:"thread_id"`
	TriggerURL     types.String `tfsdk:"trigger_url"`
	TriggerEnabled types.Bool   `tfsdk:"trigger_enabled"`
	CreatedBy      types.String `tfsdk:"created_by"`
	CreatedAt      types.String `tfsdk:"created_at"`
}

// HTTPTriggerDataSourceModel maps sreagent_http_trigger.
type HTTPTriggerDataSourceModel struct {
	Name           types.String `tfsdk:"name"`
	AgentPrompt    types.String `tfsdk:"agent_prompt"`
	Description    types.String `tfsdk:"description"`
	Agent          types.String `tfsdk:"agent"`
	AgentMode      types.String `tfsdk:"agent_mode"`
	ModelTier      types.String `tfsdk:"model_tier"`
	ThreadID       types.String `tfsdk:"thread_id"`
	TriggerURL     types.String `tfsdk:"trigger_url"`
	TriggerEnabled types.Bool   `tfsdk:"trigger_enabled"`
	CreatedBy      types.String `tfsdk:"created_by"`
	CreatedAt      types.String `tfsdk:"created_at"`
}

// toAPIProperties converts a Terraform resource plan into a data-plane HTTPTriggerProperties payload.
func toAPIProperties(plan HTTPTriggerResourceModel) client.HTTPTriggerProperties {
	agentMode := ""
	if !plan.AgentMode.IsNull() && !plan.AgentMode.IsUnknown() {
		agentMode = plan.AgentMode.ValueString()
	}

	return client.HTTPTriggerProperties{
		Description: tfconv.ClearableStringPtr(plan.Description),
		AgentPrompt: tfconv.ClearableStringPtr(plan.AgentPrompt),
		Agent:       tfconv.ClearableStringPtr(plan.Agent),
		AgentMode:   agentMode,
		ModelTier:   tfconv.ClearableStringPtr(plan.ModelTier),
		ThreadID:    tfconv.OptionalStringPtr(plan.ThreadID),
	}
}

// fromAPIEnvelope maps a data-plane HTTPTriggerEnvelope into Terraform resource state.
func fromAPIEnvelope(env *client.HTTPTriggerEnvelope) HTTPTriggerResourceModel {
	return HTTPTriggerResourceModel{
		Name:           types.StringValue(env.Name),
		AgentPrompt:    tfconv.NormalizeOptionalString(env.Properties.AgentPrompt),
		Description:    tfconv.NormalizeOptionalString(env.Properties.Description),
		Agent:          tfconv.NormalizeOptionalString(env.Properties.Agent),
		AgentMode:      tfconv.NormalizeStringValue(env.Properties.AgentMode),
		ModelTier:      tfconv.NormalizeOptionalString(env.Properties.ModelTier),
		ThreadID:       tfconv.NormalizeOptionalString(env.Properties.ThreadID),
		TriggerURL:     tfconv.NormalizeStringValue(env.Properties.TriggerURL),
		TriggerEnabled: types.BoolPointerValue(env.Properties.TriggerEnabled),
		CreatedBy:      tfconv.NormalizeStringValue(env.Properties.CreatedBy),
		CreatedAt:      tfconv.NormalizeStringValue(env.Properties.CreatedAt),
	}
}

func mapEnvelopeToDataSourceModel(env *client.HTTPTriggerEnvelope) HTTPTriggerDataSourceModel {
	m := fromAPIEnvelope(env)
	return HTTPTriggerDataSourceModel(m)
}
