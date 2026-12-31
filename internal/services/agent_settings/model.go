// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package agent_settings

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// AgentSettingsResourceModel maps the sreagent_agent_settings resource schema.
type AgentSettingsResourceModel struct {
	ID                 types.String `tfsdk:"id"`
	CustomInstructions types.String `tfsdk:"custom_instructions"`
	ToolPermissions    types.Object `tfsdk:"tool_permissions"`
	ApprovalExpiration types.Object `tfsdk:"approval_expiration"`
	ToolStatuses       types.Map    `tfsdk:"tool_statuses"`
	MCPToolStatuses    types.Map    `tfsdk:"mcp_tool_statuses"`
	CustomToolStatuses types.Map    `tfsdk:"custom_tool_statuses"`
	SkillStatuses      types.Map    `tfsdk:"skill_statuses"`
}

// AgentSettingsDataSourceModel maps the data.sreagent_agent_settings schema.
type AgentSettingsDataSourceModel struct {
	ID                 types.String `tfsdk:"id"`
	CustomInstructions types.String `tfsdk:"custom_instructions"`
	ToolPermissions    types.Object `tfsdk:"tool_permissions"`
	ApprovalExpiration types.Object `tfsdk:"approval_expiration"`
	ToolStatuses       types.Map    `tfsdk:"tool_statuses"`
	MCPToolStatuses    types.Map    `tfsdk:"mcp_tool_statuses"`
	CustomToolStatuses types.Map    `tfsdk:"custom_tool_statuses"`
	SkillStatuses      types.Map    `tfsdk:"skill_statuses"`
}

// ToolPermissionsModel maps the nested tool_permissions object.
type ToolPermissionsModel struct {
	Allow types.Set `tfsdk:"allow"`
	Ask   types.Set `tfsdk:"ask"`
	Deny  types.Set `tfsdk:"deny"`
}

// ApprovalExpirationModel maps the nested approval_expiration object.
type ApprovalExpirationModel struct {
	Enabled             types.Bool  `tfsdk:"enabled"`
	ExpirationInMinutes types.Int64 `tfsdk:"expiration_in_minutes"`
}

func toolPermissionsAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"allow": types.SetType{ElemType: types.StringType},
		"ask":   types.SetType{ElemType: types.StringType},
		"deny":  types.SetType{ElemType: types.StringType},
	}
}

func approvalExpirationAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"enabled":               types.BoolType,
		"expiration_in_minutes": types.Int64Type,
	}
}

func toAPIUpdate(ctx context.Context, plan AgentSettingsResourceModel) (client.AgentSettingsUpdate, diag.Diagnostics) {
	var diags diag.Diagnostics

	customInstructions := ""
	if !plan.CustomInstructions.IsNull() && !plan.CustomInstructions.IsUnknown() {
		customInstructions = plan.CustomInstructions.ValueString()
	}

	tp := client.ToolPermissions{
		Allow: []string{},
		Ask:   []string{},
		Deny:  []string{},
	}
	if !plan.ToolPermissions.IsNull() && !plan.ToolPermissions.IsUnknown() {
		var tpModel ToolPermissionsModel
		diags.Append(plan.ToolPermissions.As(ctx, &tpModel, basetypes.ObjectAsOptions{})...)
		if !diags.HasError() {
			allow, d := tfconv.StringSetToSorted(ctx, tpModel.Allow)
			diags.Append(d...)
			ask, d := tfconv.StringSetToSorted(ctx, tpModel.Ask)
			diags.Append(d...)
			deny, d := tfconv.StringSetToSorted(ctx, tpModel.Deny)
			diags.Append(d...)
			tp = client.ToolPermissions{
				Allow: allow,
				Ask:   ask,
				Deny:  deny,
			}
		}
	}

	aes := client.ApprovalExpirationSetting{
		Enabled:                     false,
		ApprovalExpirationInMinutes: nil,
	}
	if !plan.ApprovalExpiration.IsNull() && !plan.ApprovalExpiration.IsUnknown() {
		var aesModel ApprovalExpirationModel
		diags.Append(plan.ApprovalExpiration.As(ctx, &aesModel, basetypes.ObjectAsOptions{})...)
		if !diags.HasError() {
			aes = client.ApprovalExpirationSetting{
				Enabled:                     aesModel.Enabled.ValueBool(),
				ApprovalExpirationInMinutes: tfconv.OptionalInt64Ptr(aesModel.ExpirationInMinutes),
			}
		}
	}

	toolOverrides, d := boolMapToGo(ctx, plan.ToolStatuses)
	diags.Append(d...)
	skillOverrides, d := boolMapToGo(ctx, plan.SkillStatuses)
	diags.Append(d...)

	if diags.HasError() {
		return client.AgentSettingsUpdate{}, diags
	}

	return client.AgentSettingsUpdate{
		CustomInstructions:        customInstructions,
		ToolPermissions:           tp,
		ApprovalExpirationSetting: aes,
		ToolStatusOverrides:       toolOverrides,
		SkillStatusOverrides:      skillOverrides,
	}, diags
}

func boolMapToGo(ctx context.Context, m types.Map) (map[string]bool, diag.Diagnostics) {
	if m.IsNull() || m.IsUnknown() {
		return nil, nil
	}
	out := make(map[string]bool, len(m.Elements()))
	diags := m.ElementsAs(ctx, &out, false)
	if diags.HasError() {
		return nil, diags
	}
	seen := make(map[string]bool, len(out))
	for name := range out {
		key := strings.ToLower(name)
		if seen[key] {
			diags.AddError("Duplicate Status Name", "Tool and skill names within each status map must be unique ignoring case.")
			return nil, diags
		}
		seen[key] = true
	}
	return out, diags
}

type scopedToolReadData struct {
	mcpEntries     []client.StatusEntry
	mcpDefaults    map[string]bool
	customEntries  []client.StatusEntry
	customDefaults map[string]bool
}

func fromAPIEnvelope(
	ctx context.Context,
	env *client.AgentSettingsEnvelope,
	prior AgentSettingsResourceModel,
	includeAllStatuses bool,
	toolDefaults map[string]bool,
	scoped scopedToolReadData,
) (AgentSettingsResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	id := env.Name
	if id == "" {
		id = client.AgentSettingsSingletonName
	}

	tpObj, d := toolPermissionsFromAPI(ctx, env.Properties.ToolPermissions, prior.ToolPermissions)
	diags.Append(d...)

	aesObj, d := approvalExpirationFromAPI(ctx, env.Properties.ApprovalExpirationSetting, prior.ApprovalExpiration)
	diags.Append(d...)

	toolStatuses, d := statusMapFromAPI(ctx, env.Properties.ToolStatuses, prior.ToolStatuses, includeAllStatuses, toolDefaults)
	diags.Append(d...)

	mcpToolStatuses, d := statusMapFromAPI(ctx, scoped.mcpEntries, prior.MCPToolStatuses, includeAllStatuses, scoped.mcpDefaults)
	diags.Append(d...)

	customToolStatuses, d := statusMapFromAPI(ctx, scoped.customEntries, prior.CustomToolStatuses, includeAllStatuses, scoped.customDefaults)
	diags.Append(d...)

	skillStatuses, d := statusMapFromAPI(ctx, env.Properties.SkillStatuses, prior.SkillStatuses, includeAllStatuses, nil)
	diags.Append(d...)

	return AgentSettingsResourceModel{
		ID:                 types.StringValue(id),
		CustomInstructions: tfconv.NormalizeStringValue(env.Properties.CustomInstructions),
		ToolPermissions:    tpObj,
		ApprovalExpiration: aesObj,
		ToolStatuses:       toolStatuses,
		MCPToolStatuses:    mcpToolStatuses,
		CustomToolStatuses: customToolStatuses,
		SkillStatuses:      skillStatuses,
	}, diags
}

func toolPermissionsFromAPI(ctx context.Context, api *client.ToolPermissions, prior types.Object) (types.Object, diag.Diagnostics) {
	var allowVals, askVals, denyVals []string
	if api != nil {
		allowVals = api.Allow
		askVals = api.Ask
		denyVals = api.Deny
	}

	isEmpty := len(allowVals) == 0 && len(askVals) == 0 && len(denyVals) == 0
	if isEmpty && (prior.IsNull() || prior.IsUnknown()) {
		return types.ObjectNull(toolPermissionsAttrTypes()), nil
	}

	var diags diag.Diagnostics
	priorModel := ToolPermissionsModel{
		Allow: types.SetNull(types.StringType),
		Ask:   types.SetNull(types.StringType),
		Deny:  types.SetNull(types.StringType),
	}
	if !prior.IsNull() && !prior.IsUnknown() {
		diags.Append(prior.As(ctx, &priorModel, basetypes.ObjectAsOptions{})...)
		if diags.HasError() {
			return types.ObjectNull(toolPermissionsAttrTypes()), diags
		}
	}

	allow, d := tfconv.StringSetFromAPI(ctx, allowVals, priorModel.Allow)
	diags.Append(d...)
	ask, d := tfconv.StringSetFromAPI(ctx, askVals, priorModel.Ask)
	diags.Append(d...)
	deny, d := tfconv.StringSetFromAPI(ctx, denyVals, priorModel.Deny)
	diags.Append(d...)
	if diags.HasError() {
		return types.ObjectNull(toolPermissionsAttrTypes()), diags
	}

	obj, d := types.ObjectValueFrom(ctx, toolPermissionsAttrTypes(), ToolPermissionsModel{
		Allow: allow,
		Ask:   ask,
		Deny:  deny,
	})
	diags.Append(d...)
	return obj, diags
}

func approvalExpirationFromAPI(ctx context.Context, api *client.ApprovalExpirationSetting, prior types.Object) (types.Object, diag.Diagnostics) {
	var enabled bool
	var minutes *int64
	if api != nil {
		enabled = api.Enabled
		minutes = api.ApprovalExpirationInMinutes
	}

	isDefault := !enabled && minutes == nil
	if isDefault && (prior.IsNull() || prior.IsUnknown()) {
		return types.ObjectNull(approvalExpirationAttrTypes()), nil
	}

	return types.ObjectValueFrom(ctx, approvalExpirationAttrTypes(), ApprovalExpirationModel{
		Enabled:             types.BoolValue(enabled),
		ExpirationInMinutes: types.Int64PointerValue(minutes),
	})
}

// Missing overrides mean "use the default". Keep the prior value when the API
// does not expose a default, as with skills.
func statusMapFromAPI(ctx context.Context, entries []client.StatusEntry, prior types.Map, includeAll bool, defaults map[string]bool) (types.Map, diag.Diagnostics) {
	apiMap := make(map[string]bool, len(entries))
	for _, entry := range entries {
		name := entry.Name
		if !includeAll {
			name = strings.ToLower(name)
		}
		if name != "" {
			apiMap[name] = entry.Enabled
		}
	}

	if includeAll {
		if len(apiMap) == 0 {
			if prior.IsNull() || prior.IsUnknown() {
				return types.MapNull(types.BoolType), nil
			}
			return types.MapValueMust(types.BoolType, map[string]attr.Value{}), nil
		}
		return types.MapValueFrom(ctx, types.BoolType, apiMap)
	}

	if prior.IsNull() || prior.IsUnknown() {
		return types.MapNull(types.BoolType), nil
	}

	priorMap := make(map[string]bool, len(prior.Elements()))
	diags := prior.ElementsAs(ctx, &priorMap, false)
	if diags.HasError() {
		return types.MapNull(types.BoolType), diags
	}

	projected := make(map[string]bool, len(priorMap))
	for name, priorValue := range priorMap {
		key := strings.ToLower(name)
		if enabled, ok := apiMap[key]; ok {
			projected[name] = enabled
		} else if enabled, ok := defaults[key]; ok {
			projected[name] = enabled
		} else {
			projected[name] = priorValue
		}
	}

	return types.MapValueFrom(ctx, types.BoolType, projected)
}

func mapEnvelopeToDataSourceModel(ctx context.Context, env *client.AgentSettingsEnvelope, mcpEntries, customEntries []client.StatusEntry) (AgentSettingsDataSourceModel, diag.Diagnostics) {
	emptySet := types.SetValueMust(types.StringType, []attr.Value{})
	emptyMap := types.MapValueMust(types.BoolType, map[string]attr.Value{})

	nonNullTP := types.ObjectValueMust(toolPermissionsAttrTypes(), map[string]attr.Value{
		"allow": emptySet,
		"ask":   emptySet,
		"deny":  emptySet,
	})
	nonNullAES := types.ObjectValueMust(approvalExpirationAttrTypes(), map[string]attr.Value{
		"enabled":               types.BoolValue(false),
		"expiration_in_minutes": types.Int64Null(),
	})

	prior := AgentSettingsResourceModel{
		ToolPermissions:    nonNullTP,
		ApprovalExpiration: nonNullAES,
		ToolStatuses:       emptyMap,
		MCPToolStatuses:    emptyMap,
		CustomToolStatuses: emptyMap,
		SkillStatuses:      emptyMap,
	}

	mapped, diags := fromAPIEnvelope(ctx, env, prior, true, nil, scopedToolReadData{
		mcpEntries:    mcpEntries,
		customEntries: customEntries,
	})
	return AgentSettingsDataSourceModel(mapped), diags
}
