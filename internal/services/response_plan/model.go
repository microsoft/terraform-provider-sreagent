// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package response_plan

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// ResponsePlanResourceModel maps the sreagent_response_plan resource schema.
type ResponsePlanResourceModel struct {
	Name                           types.String `tfsdk:"name"`
	DisplayName                    types.String `tfsdk:"display_name"`
	IncidentPlatform               types.String `tfsdk:"incident_platform"`
	HandlingAgent                  types.String `tfsdk:"handling_agent"`
	AgentMode                      types.String `tfsdk:"agent_mode"`
	Enabled                        types.Bool   `tfsdk:"enabled"`
	Priorities                     types.Set    `tfsdk:"priorities"`
	TitleContains                  types.String `tfsdk:"title_contains"`
	TitleContainsAll               types.Set    `tfsdk:"title_contains_all"`
	TitleContainsAny               types.Set    `tfsdk:"title_contains_any"`
	TitleNotContains               types.Set    `tfsdk:"title_not_contains"`
	IncidentTypes                  types.Set    `tfsdk:"incident_types"`
	ImpactedService                types.String `tfsdk:"impacted_service"`
	OwningTeamIDs                  types.Set    `tfsdk:"owning_team_ids"`
	AlertID                        types.String `tfsdk:"alert_id"`
	TargetResourceType             types.String `tfsdk:"target_resource_type"`
	TargetResource                 types.String `tfsdk:"target_resource"`
	MergeEnabled                   types.Bool   `tfsdk:"merge_enabled"`
	MergeWindowHours               types.Int64  `tfsdk:"merge_window_hours"`
	MaxInvestigationAttempts       types.Int64  `tfsdk:"max_investigation_attempts"`
	InvestigationStartDelaySeconds types.Int64  `tfsdk:"investigation_start_delay_seconds"`
	CreatedAt                      types.String `tfsdk:"created_at"`
}

// ResponsePlanDataSourceModel maps both sreagent_response_plan and items in sreagent_response_plans.response_plans.
type ResponsePlanDataSourceModel struct {
	Name                           types.String `tfsdk:"name"`
	DisplayName                    types.String `tfsdk:"display_name"`
	IncidentPlatform               types.String `tfsdk:"incident_platform"`
	HandlingAgent                  types.String `tfsdk:"handling_agent"`
	AgentMode                      types.String `tfsdk:"agent_mode"`
	Enabled                        types.Bool   `tfsdk:"enabled"`
	Priorities                     types.Set    `tfsdk:"priorities"`
	TitleContains                  types.String `tfsdk:"title_contains"`
	TitleContainsAll               types.Set    `tfsdk:"title_contains_all"`
	TitleContainsAny               types.Set    `tfsdk:"title_contains_any"`
	TitleNotContains               types.Set    `tfsdk:"title_not_contains"`
	IncidentTypes                  types.Set    `tfsdk:"incident_types"`
	ImpactedService                types.String `tfsdk:"impacted_service"`
	OwningTeamIDs                  types.Set    `tfsdk:"owning_team_ids"`
	AlertID                        types.String `tfsdk:"alert_id"`
	TargetResourceType             types.String `tfsdk:"target_resource_type"`
	TargetResource                 types.String `tfsdk:"target_resource"`
	MergeEnabled                   types.Bool   `tfsdk:"merge_enabled"`
	MergeWindowHours               types.Int64  `tfsdk:"merge_window_hours"`
	MaxInvestigationAttempts       types.Int64  `tfsdk:"max_investigation_attempts"`
	InvestigationStartDelaySeconds types.Int64  `tfsdk:"investigation_start_delay_seconds"`
	CreatedAt                      types.String `tfsdk:"created_at"`
}

// ResponsePlansListDataSourceModel maps the sreagent_response_plans list data source schema.
type ResponsePlansListDataSourceModel struct {
	ResponsePlans types.List `tfsdk:"response_plans"`
}

func responsePlanDataSourceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":                              types.StringType,
		"display_name":                      types.StringType,
		"incident_platform":                 types.StringType,
		"handling_agent":                    types.StringType,
		"agent_mode":                        types.StringType,
		"enabled":                           types.BoolType,
		"priorities":                        types.SetType{ElemType: types.StringType},
		"title_contains":                    types.StringType,
		"title_contains_all":                types.SetType{ElemType: types.StringType},
		"title_contains_any":                types.SetType{ElemType: types.StringType},
		"title_not_contains":                types.SetType{ElemType: types.StringType},
		"incident_types":                    types.SetType{ElemType: types.StringType},
		"impacted_service":                  types.StringType,
		"owning_team_ids":                   types.SetType{ElemType: types.StringType},
		"alert_id":                          types.StringType,
		"target_resource_type":              types.StringType,
		"target_resource":                   types.StringType,
		"merge_enabled":                     types.BoolType,
		"merge_window_hours":                types.Int64Type,
		"max_investigation_attempts":        types.Int64Type,
		"investigation_start_delay_seconds": types.Int64Type,
		"created_at":                        types.StringType,
	}
}

func responsePlanDataSourceObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: responsePlanDataSourceAttrTypes()}
}

// toAPIProperties converts a Terraform resource plan into a data-plane ResponsePlanProperties payload.
func toAPIProperties(ctx context.Context, plan ResponsePlanResourceModel) (client.ResponsePlanProperties, diag.Diagnostics) {
	var diags diag.Diagnostics

	priorities, d := tfconv.StringSetToSorted(ctx, plan.Priorities)
	diags.Append(d...)
	titleContainsAll, d := tfconv.StringSetToSorted(ctx, plan.TitleContainsAll)
	diags.Append(d...)
	titleContainsAny, d := tfconv.StringSetToSorted(ctx, plan.TitleContainsAny)
	diags.Append(d...)
	titleNotContains, d := tfconv.StringSetToSorted(ctx, plan.TitleNotContains)
	diags.Append(d...)
	incidentTypes, d := tfconv.StringSetToSorted(ctx, plan.IncidentTypes)
	diags.Append(d...)
	owningTeamIDs, d := tfconv.StringSetToSorted(ctx, plan.OwningTeamIDs)
	diags.Append(d...)
	if diags.HasError() {
		return client.ResponsePlanProperties{}, diags
	}

	displayName := ""
	if !plan.DisplayName.IsNull() && !plan.DisplayName.IsUnknown() {
		displayName = plan.DisplayName.ValueString()
	}

	agentMode := ""
	if !plan.AgentMode.IsNull() && !plan.AgentMode.IsUnknown() {
		agentMode = plan.AgentMode.ValueString()
	}

	var legacyIncidentType *string
	if len(incidentTypes) > 0 {
		first := incidentTypes[0]
		legacyIncidentType = &first
	}

	var azMonitorSettings *client.AzMonitorFilterSettings
	targetResourceType := tfconv.OptionalStringPtr(plan.TargetResourceType)
	targetResource := tfconv.OptionalStringPtr(plan.TargetResource)
	if targetResourceType != nil || targetResource != nil {
		azMonitorSettings = &client.AzMonitorFilterSettings{
			TargetResourceType: targetResourceType,
			TargetResource:     targetResource,
		}
	}

	return client.ResponsePlanProperties{
		Name:                              displayName,
		IncidentPlatform:                  plan.IncidentPlatform.ValueString(),
		HandlingAgent:                     plan.HandlingAgent.ValueString(),
		AgentMode:                         agentMode,
		IsEnabled:                         tfconv.OptionalBoolPtr(plan.Enabled),
		Priorities:                        tfconv.NilIfEmpty(priorities),
		TitleContains:                     tfconv.OptionalStringPtr(plan.TitleContains),
		TitleContainsAll:                  tfconv.NilIfEmpty(titleContainsAll),
		TitleContainsAny:                  tfconv.NilIfEmpty(titleContainsAny),
		TitleNotContains:                  tfconv.NilIfEmpty(titleNotContains),
		IncidentType:                      legacyIncidentType,
		IncidentTypes:                     tfconv.NilIfEmpty(incidentTypes),
		ImpactedService:                   tfconv.OptionalStringPtr(plan.ImpactedService),
		OwningTeamIDs:                     client.StringOrIntSlice(tfconv.NilIfEmpty(owningTeamIDs)),
		AlertID:                           tfconv.OptionalStringPtr(plan.AlertID),
		AzMonitorFilterSettings:           azMonitorSettings,
		MergeEnabled:                      tfconv.OptionalBoolPtr(plan.MergeEnabled),
		MergeWindowHours:                  tfconv.OptionalInt64Ptr(plan.MergeWindowHours),
		MaxAutomatedInvestigationAttempts: tfconv.OptionalInt64Ptr(plan.MaxInvestigationAttempts),
		InvestigationStartDelaySeconds:    tfconv.OptionalInt64Ptr(plan.InvestigationStartDelaySeconds),
	}, diags
}

func resolveIncidentTypes(props client.ResponsePlanProperties) []string {
	if len(props.IncidentTypes) > 0 {
		return props.IncidentTypes
	}
	if props.IncidentType != nil && *props.IncidentType != "" {
		return []string{*props.IncidentType}
	}
	return nil
}

func resolveOwningTeamIDs(props client.ResponsePlanProperties) []string {
	if len(props.OwningTeamIDs) > 0 {
		return []string(props.OwningTeamIDs)
	}
	if props.OwningTeamID != nil && *props.OwningTeamID != "" {
		return []string{*props.OwningTeamID}
	}
	return nil
}

func resolveHandlingAgent(props client.ResponsePlanProperties) string {
	if props.HandlingAgent != "" {
		return props.HandlingAgent
	}
	if len(props.HandlingAgents) > 0 {
		return props.HandlingAgents[0]
	}
	return ""
}

// fromAPIEnvelope maps a data-plane ResponsePlanEnvelope into Terraform resource state while
// preserving null-vs-empty set normalization from prior state.
func fromAPIEnvelope(ctx context.Context, env *client.ResponsePlanEnvelope, prior ResponsePlanResourceModel) (ResponsePlanResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	priorities, d := tfconv.StringSetFromAPI(ctx, env.Properties.Priorities, prior.Priorities)
	diags.Append(d...)
	titleContainsAll, d := tfconv.StringSetFromAPI(ctx, env.Properties.TitleContainsAll, prior.TitleContainsAll)
	diags.Append(d...)
	titleContainsAny, d := tfconv.StringSetFromAPI(ctx, env.Properties.TitleContainsAny, prior.TitleContainsAny)
	diags.Append(d...)
	titleNotContains, d := tfconv.StringSetFromAPI(ctx, env.Properties.TitleNotContains, prior.TitleNotContains)
	diags.Append(d...)
	incidentTypes, d := tfconv.StringSetFromAPI(ctx, resolveIncidentTypes(env.Properties), prior.IncidentTypes)
	diags.Append(d...)
	owningTeamIDs, d := tfconv.StringSetFromAPI(ctx, resolveOwningTeamIDs(env.Properties), prior.OwningTeamIDs)
	diags.Append(d...)

	targetResourceType := types.StringNull()
	targetResource := types.StringNull()
	if env.Properties.AzMonitorFilterSettings != nil {
		targetResourceType = tfconv.NormalizeOptionalString(env.Properties.AzMonitorFilterSettings.TargetResourceType)
		targetResource = tfconv.NormalizeOptionalString(env.Properties.AzMonitorFilterSettings.TargetResource)
	}

	return ResponsePlanResourceModel{
		Name:                           types.StringValue(env.Name),
		DisplayName:                    tfconv.NormalizeStringValue(env.Properties.Name),
		IncidentPlatform:               types.StringValue(env.Properties.IncidentPlatform),
		HandlingAgent:                  types.StringValue(resolveHandlingAgent(env.Properties)),
		AgentMode:                      tfconv.NormalizeStringValue(env.Properties.AgentMode),
		Enabled:                        types.BoolPointerValue(env.Properties.IsEnabled),
		Priorities:                     priorities,
		TitleContains:                  tfconv.NormalizeOptionalString(env.Properties.TitleContains),
		TitleContainsAll:               titleContainsAll,
		TitleContainsAny:               titleContainsAny,
		TitleNotContains:               titleNotContains,
		IncidentTypes:                  incidentTypes,
		ImpactedService:                tfconv.NormalizeOptionalString(env.Properties.ImpactedService),
		OwningTeamIDs:                  owningTeamIDs,
		AlertID:                        tfconv.NormalizeOptionalString(env.Properties.AlertID),
		TargetResourceType:             targetResourceType,
		TargetResource:                 targetResource,
		MergeEnabled:                   types.BoolPointerValue(env.Properties.MergeEnabled),
		MergeWindowHours:               types.Int64PointerValue(env.Properties.MergeWindowHours),
		MaxInvestigationAttempts:       types.Int64PointerValue(env.Properties.MaxAutomatedInvestigationAttempts),
		InvestigationStartDelaySeconds: types.Int64PointerValue(env.Properties.InvestigationStartDelaySeconds),
		CreatedAt:                      tfconv.NormalizeStringValue(env.Properties.CreatedAt),
	}, diags
}

func mapEnvelopeToDataSourceModel(ctx context.Context, env *client.ResponsePlanEnvelope) (ResponsePlanDataSourceModel, diag.Diagnostics) {
	emptySet := types.SetValueMust(types.StringType, []attr.Value{})
	prior := ResponsePlanResourceModel{
		Priorities:       emptySet,
		TitleContainsAll: emptySet,
		TitleContainsAny: emptySet,
		TitleNotContains: emptySet,
		IncidentTypes:    emptySet,
		OwningTeamIDs:    emptySet,
	}
	m, diags := fromAPIEnvelope(ctx, env, prior)
	return ResponsePlanDataSourceModel(m), diags
}
