// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package scheduled_task

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

const (
	statusActive = "Active"
	statusPaused = "Paused"
)

// ScheduledTaskResourceModel maps the sreagent_scheduled_task resource schema.
type ScheduledTaskResourceModel struct {
	Name                types.String `tfsdk:"name"`
	CronExpression      types.String `tfsdk:"cron_expression"`
	AgentPrompt         types.String `tfsdk:"agent_prompt"`
	Description         types.String `tfsdk:"description"`
	Enabled             types.Bool   `tfsdk:"enabled"`
	Status              types.String `tfsdk:"status"`
	AgentMode           types.String `tfsdk:"agent_mode"`
	Agent               types.String `tfsdk:"agent"`
	StartTime           types.String `tfsdk:"start_time"`
	EndTime             types.String `tfsdk:"end_time"`
	MaxExecutions       types.Int64  `tfsdk:"max_executions"`
	ThreadID            types.String `tfsdk:"thread_id"`
	NotificationChannel types.String `tfsdk:"notification_channel"`
	ModelTier           types.String `tfsdk:"model_tier"`
	CreatedBy           types.String `tfsdk:"created_by"`
}

// ScheduledTaskDataSourceModel maps both sreagent_scheduled_task and items in sreagent_scheduled_tasks.scheduled_tasks.
type ScheduledTaskDataSourceModel struct {
	Name                types.String `tfsdk:"name"`
	CronExpression      types.String `tfsdk:"cron_expression"`
	AgentPrompt         types.String `tfsdk:"agent_prompt"`
	Description         types.String `tfsdk:"description"`
	Enabled             types.Bool   `tfsdk:"enabled"`
	Status              types.String `tfsdk:"status"`
	AgentMode           types.String `tfsdk:"agent_mode"`
	Agent               types.String `tfsdk:"agent"`
	StartTime           types.String `tfsdk:"start_time"`
	EndTime             types.String `tfsdk:"end_time"`
	MaxExecutions       types.Int64  `tfsdk:"max_executions"`
	ThreadID            types.String `tfsdk:"thread_id"`
	NotificationChannel types.String `tfsdk:"notification_channel"`
	ModelTier           types.String `tfsdk:"model_tier"`
	CreatedBy           types.String `tfsdk:"created_by"`
}

// ScheduledTasksListDataSourceModel maps the sreagent_scheduled_tasks list data source schema.
type ScheduledTasksListDataSourceModel struct {
	ScheduledTasks types.List `tfsdk:"scheduled_tasks"`
}

func scheduledTaskDataSourceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":                 types.StringType,
		"cron_expression":      types.StringType,
		"agent_prompt":         types.StringType,
		"description":          types.StringType,
		"enabled":              types.BoolType,
		"status":               types.StringType,
		"agent_mode":           types.StringType,
		"agent":                types.StringType,
		"start_time":           types.StringType,
		"end_time":             types.StringType,
		"max_executions":       types.Int64Type,
		"thread_id":            types.StringType,
		"notification_channel": types.StringType,
		"model_tier":           types.StringType,
		"created_by":           types.StringType,
	}
}

func scheduledTaskDataSourceObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: scheduledTaskDataSourceAttrTypes()}
}

func statusFromEnabled(enabled types.Bool) string {
	if enabled.IsNull() || enabled.IsUnknown() || enabled.ValueBool() {
		return statusActive
	}
	return statusPaused
}

// toAPIProperties converts a Terraform resource plan into a data-plane ScheduledTaskProperties payload.
// On Update, sendStatus is true only when enabled changed so terminal tasks (Completed, Failed, Expired)
// are not silently reactivated when other fields are updated.
func toAPIProperties(plan ScheduledTaskResourceModel, sendStatus bool) client.ScheduledTaskProperties {
	agentMode := ""
	if !plan.AgentMode.IsNull() && !plan.AgentMode.IsUnknown() {
		agentMode = plan.AgentMode.ValueString()
	}

	status := ""
	if sendStatus {
		status = statusFromEnabled(plan.Enabled)
	}

	return client.ScheduledTaskProperties{
		Description:         tfconv.ClearableStringPtr(plan.Description),
		CronExpression:      plan.CronExpression.ValueString(),
		StartTime:           tfconv.OptionalStringPtr(plan.StartTime),
		EndTime:             tfconv.OptionalStringPtr(plan.EndTime),
		AgentPrompt:         plan.AgentPrompt.ValueString(),
		Agent:               tfconv.OptionalStringPtr(plan.Agent),
		ThreadID:            tfconv.OptionalStringPtr(plan.ThreadID),
		Status:              status,
		MaxExecutions:       tfconv.OptionalInt64Ptr(plan.MaxExecutions),
		NotificationChannel: tfconv.ClearableStringPtr(plan.NotificationChannel),
		AgentMode:           agentMode,
		ModelTier:           tfconv.ClearableStringPtr(plan.ModelTier),
	}
}

// fromAPIEnvelope maps a data-plane ScheduledTaskEnvelope into Terraform resource state.
// Enabled is true unless status is Paused so terminal statuses (Completed, Failed, Expired)
// do not cause perpetual plan diffs.
func fromAPIEnvelope(env *client.ScheduledTaskEnvelope, prior ScheduledTaskResourceModel) ScheduledTaskResourceModel {
	return ScheduledTaskResourceModel{
		Name:                tfconv.PreserveCaseName(env.Name, prior.Name),
		CronExpression:      types.StringValue(env.Properties.CronExpression),
		AgentPrompt:         types.StringValue(env.Properties.AgentPrompt),
		Description:         tfconv.NormalizeOptionalString(env.Properties.Description),
		Enabled:             types.BoolValue(env.Properties.Status != statusPaused),
		Status:              tfconv.NormalizeStringValue(env.Properties.Status),
		AgentMode:           tfconv.NormalizeStringValue(env.Properties.AgentMode),
		Agent:               tfconv.NormalizeOptionalString(env.Properties.Agent),
		StartTime:           tfconv.NormalizeOptionalString(env.Properties.StartTime),
		EndTime:             tfconv.NormalizeOptionalString(env.Properties.EndTime),
		MaxExecutions:       types.Int64PointerValue(env.Properties.MaxExecutions),
		ThreadID:            tfconv.NormalizeOptionalString(env.Properties.ThreadID),
		NotificationChannel: tfconv.NormalizeOptionalString(env.Properties.NotificationChannel),
		ModelTier:           tfconv.NormalizeOptionalString(env.Properties.ModelTier),
		CreatedBy:           tfconv.NormalizeStringValue(env.Properties.CreatedBy),
	}
}

func mapEnvelopeToDataSourceModel(env *client.ScheduledTaskEnvelope) ScheduledTaskDataSourceModel {
	m := fromAPIEnvelope(env, ScheduledTaskResourceModel{})
	return ScheduledTaskDataSourceModel(m)
}
