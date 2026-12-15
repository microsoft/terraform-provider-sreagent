// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package http_trigger

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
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

// HTTPTriggerDataSourceModel maps both sreagent_http_trigger and items in sreagent_http_triggers.http_triggers.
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

// HTTPTriggersListDataSourceModel maps the sreagent_http_triggers list data source schema.
type HTTPTriggersListDataSourceModel struct {
	HTTPTriggers types.List `tfsdk:"http_triggers"`
}

func httpTriggerDataSourceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":            types.StringType,
		"agent_prompt":    types.StringType,
		"description":     types.StringType,
		"agent":           types.StringType,
		"agent_mode":      types.StringType,
		"model_tier":      types.StringType,
		"thread_id":       types.StringType,
		"trigger_url":     types.StringType,
		"trigger_enabled": types.BoolType,
		"created_by":      types.StringType,
		"created_at":      types.StringType,
	}
}

func httpTriggerDataSourceObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: httpTriggerDataSourceAttrTypes()}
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
