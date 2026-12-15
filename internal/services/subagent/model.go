// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package subagent

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// SubagentHookEntryModel maps a single hook definition inside a subagent lifecycle event list.
type SubagentHookEntryModel struct {
	Type          types.String `tfsdk:"type"`
	Prompt        types.String `tfsdk:"prompt"`
	Command       types.String `tfsdk:"command"`
	Script        types.String `tfsdk:"script"`
	Matcher       types.String `tfsdk:"matcher"`
	FailMode      types.String `tfsdk:"fail_mode"`
	Timeout       types.Int64  `tfsdk:"timeout"`
	MaxRejections types.Int64  `tfsdk:"max_rejections"`
	Model         types.String `tfsdk:"model"`
	Sources       types.Set    `tfsdk:"sources"`
}

// SubagentHooksModel maps the nested hooks object on sreagent_subagent.
type SubagentHooksModel struct {
	Start       types.List `tfsdk:"start"`
	PreToolUse  types.List `tfsdk:"pre_tool_use"`
	PostToolUse types.List `tfsdk:"post_tool_use"`
	Stop        types.List `tfsdk:"stop"`
}

// SubagentResourceModel maps the sreagent_subagent resource schema.
type SubagentResourceModel struct {
	Name                   types.String  `tfsdk:"name"`
	Instructions           types.String  `tfsdk:"instructions"`
	HandoffDescription     types.String  `tfsdk:"handoff_description"`
	Tools                  types.Set     `tfsdk:"tools"`
	MCPTools               types.Set     `tfsdk:"mcp_tools"`
	CommonTools            types.Set     `tfsdk:"common_tools"`
	CommonPrompts          types.Set     `tfsdk:"common_prompts"`
	Connectors             types.Set     `tfsdk:"connectors"`
	AllowedSkills          types.Set     `tfsdk:"allowed_skills"`
	AllowParallelToolCalls types.Bool    `tfsdk:"allow_parallel_tool_calls"`
	AllowAsSubagent        types.Bool    `tfsdk:"allow_as_subagent"`
	AllowAsTopLevelAgent   types.Bool    `tfsdk:"allow_as_top_level_agent"`
	EnableSkills           types.Bool    `tfsdk:"enable_skills"`
	LLMModelName           types.String  `tfsdk:"llm_model_name"`
	Temperature            types.Float64 `tfsdk:"temperature"`
	Hooks                  types.Object  `tfsdk:"hooks"`
}

// SubagentDataSourceModel maps both sreagent_subagent and items in sreagent_subagents.subagents.
type SubagentDataSourceModel struct {
	Name                   types.String  `tfsdk:"name"`
	Instructions           types.String  `tfsdk:"instructions"`
	HandoffDescription     types.String  `tfsdk:"handoff_description"`
	Tools                  types.Set     `tfsdk:"tools"`
	MCPTools               types.Set     `tfsdk:"mcp_tools"`
	CommonTools            types.Set     `tfsdk:"common_tools"`
	CommonPrompts          types.Set     `tfsdk:"common_prompts"`
	Connectors             types.Set     `tfsdk:"connectors"`
	AllowedSkills          types.Set     `tfsdk:"allowed_skills"`
	AllowParallelToolCalls types.Bool    `tfsdk:"allow_parallel_tool_calls"`
	AllowAsSubagent        types.Bool    `tfsdk:"allow_as_subagent"`
	AllowAsTopLevelAgent   types.Bool    `tfsdk:"allow_as_top_level_agent"`
	EnableSkills           types.Bool    `tfsdk:"enable_skills"`
	LLMModelName           types.String  `tfsdk:"llm_model_name"`
	Temperature            types.Float64 `tfsdk:"temperature"`
	Hooks                  types.Object  `tfsdk:"hooks"`
}

// SubagentsListDataSourceModel maps the sreagent_subagents list data source schema.
type SubagentsListDataSourceModel struct {
	Subagents types.List `tfsdk:"subagents"`
}

func subagentHookEntryAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"type":           types.StringType,
		"prompt":         types.StringType,
		"command":        types.StringType,
		"script":         types.StringType,
		"matcher":        types.StringType,
		"fail_mode":      types.StringType,
		"timeout":        types.Int64Type,
		"max_rejections": types.Int64Type,
		"model":          types.StringType,
		"sources":        types.SetType{ElemType: types.StringType},
	}
}

func subagentHookEntryObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: subagentHookEntryAttrTypes()}
}

func subagentHooksAttrTypes() map[string]attr.Type {
	entryListType := types.ListType{ElemType: subagentHookEntryObjectType()}
	return map[string]attr.Type{
		"start":         entryListType,
		"pre_tool_use":  entryListType,
		"post_tool_use": entryListType,
		"stop":          entryListType,
	}
}

func subagentHooksObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: subagentHooksAttrTypes()}
}

func subagentDataSourceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":                      types.StringType,
		"instructions":              types.StringType,
		"handoff_description":       types.StringType,
		"tools":                     types.SetType{ElemType: types.StringType},
		"mcp_tools":                 types.SetType{ElemType: types.StringType},
		"common_tools":              types.SetType{ElemType: types.StringType},
		"common_prompts":            types.SetType{ElemType: types.StringType},
		"connectors":                types.SetType{ElemType: types.StringType},
		"allowed_skills":            types.SetType{ElemType: types.StringType},
		"allow_parallel_tool_calls": types.BoolType,
		"allow_as_subagent":         types.BoolType,
		"allow_as_top_level_agent":  types.BoolType,
		"enable_skills":             types.BoolType,
		"llm_model_name":            types.StringType,
		"temperature":               types.Float64Type,
		"hooks":                     subagentHooksObjectType(),
	}
}

func subagentDataSourceObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: subagentDataSourceAttrTypes()}
}

func hookEntriesToAPI(ctx context.Context, list types.List) ([]client.HookDefinition, diag.Diagnostics) {
	if list.IsNull() || list.IsUnknown() {
		return nil, nil
	}
	var models []SubagentHookEntryModel
	diags := list.ElementsAs(ctx, &models, false)
	if diags.HasError() || len(models) == 0 {
		return nil, diags
	}

	out := make([]client.HookDefinition, 0, len(models))
	for _, m := range models {
		sources, d := tfconv.StringSetToSorted(ctx, m.Sources)
		diags.Append(d...)
		if diags.HasError() {
			return nil, diags
		}
		out = append(out, client.HookDefinition{
			Type:          m.Type.ValueString(),
			Prompt:        tfconv.OptionalStringPtr(m.Prompt),
			Command:       tfconv.OptionalStringPtr(m.Command),
			Script:        tfconv.OptionalStringPtr(m.Script),
			Matcher:       tfconv.OptionalStringPtr(m.Matcher),
			FailMode:      tfconv.OptionalStringPtr(m.FailMode),
			Timeout:       tfconv.OptionalInt64Ptr(m.Timeout),
			MaxRejections: tfconv.OptionalInt64Ptr(m.MaxRejections),
			Model:         tfconv.OptionalStringPtr(m.Model),
			Sources:       tfconv.NilIfEmpty(sources),
		})
	}
	return out, diags
}

func hooksToAPI(ctx context.Context, obj types.Object) (*client.SubagentHooks, diag.Diagnostics) {
	if obj.IsNull() || obj.IsUnknown() {
		return nil, nil
	}
	var diags diag.Diagnostics
	var model SubagentHooksModel
	diags.Append(obj.As(ctx, &model, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return nil, diags
	}

	start, d := hookEntriesToAPI(ctx, model.Start)
	diags.Append(d...)
	preToolUse, d := hookEntriesToAPI(ctx, model.PreToolUse)
	diags.Append(d...)
	postToolUse, d := hookEntriesToAPI(ctx, model.PostToolUse)
	diags.Append(d...)
	stop, d := hookEntriesToAPI(ctx, model.Stop)
	diags.Append(d...)
	if diags.HasError() {
		return nil, diags
	}

	hooks := &client.SubagentHooks{
		Start:       start,
		PreToolUse:  preToolUse,
		PostToolUse: postToolUse,
		Stop:        stop,
	}
	if hooks.IsEmpty() {
		return nil, diags
	}
	return hooks, diags
}

func hookEntriesFromAPI(ctx context.Context, entries []client.HookDefinition, prior types.List) (types.List, diag.Diagnostics) {
	if len(entries) == 0 {
		if prior.IsNull() || prior.IsUnknown() {
			return types.ListNull(subagentHookEntryObjectType()), nil
		}
		return types.ListValueMust(subagentHookEntryObjectType(), []attr.Value{}), nil
	}

	var diags diag.Diagnostics
	var priorEntries []SubagentHookEntryModel
	if !prior.IsNull() && !prior.IsUnknown() {
		diags.Append(prior.ElementsAs(ctx, &priorEntries, false)...)
		if diags.HasError() {
			return types.ListNull(subagentHookEntryObjectType()), diags
		}
	}

	models := make([]SubagentHookEntryModel, 0, len(entries))
	for i, e := range entries {
		priorSources := types.SetNull(types.StringType)
		if i < len(priorEntries) {
			priorSources = priorEntries[i].Sources
		}
		sources, d := tfconv.StringSetFromAPI(ctx, e.Sources, priorSources)
		diags.Append(d...)
		if diags.HasError() {
			return types.ListNull(subagentHookEntryObjectType()), diags
		}

		timeout := types.Int64Value(defaultHookTimeout)
		if e.Timeout != nil {
			timeout = types.Int64Value(*e.Timeout)
		}

		models = append(models, SubagentHookEntryModel{
			Type:          types.StringValue(e.Type),
			Prompt:        tfconv.NormalizeOptionalString(e.Prompt),
			Command:       tfconv.NormalizeOptionalString(e.Command),
			Script:        tfconv.NormalizeOptionalString(e.Script),
			Matcher:       tfconv.NormalizeOptionalString(e.Matcher),
			FailMode:      tfconv.NormalizeOptionalString(e.FailMode),
			Timeout:       timeout,
			MaxRejections: types.Int64PointerValue(e.MaxRejections),
			Model:         tfconv.NormalizeOptionalString(e.Model),
			Sources:       sources,
		})
	}

	list, d := types.ListValueFrom(ctx, subagentHookEntryObjectType(), models)
	diags.Append(d...)
	return list, diags
}

func hooksFromAPI(ctx context.Context, api *client.SubagentHooks, prior types.Object) (types.Object, diag.Diagnostics) {
	if api.IsEmpty() && (prior.IsNull() || prior.IsUnknown()) {
		return types.ObjectNull(subagentHooksAttrTypes()), nil
	}

	var diags diag.Diagnostics
	nullList := types.ListNull(subagentHookEntryObjectType())
	priorModel := SubagentHooksModel{
		Start:       nullList,
		PreToolUse:  nullList,
		PostToolUse: nullList,
		Stop:        nullList,
	}
	if !prior.IsNull() && !prior.IsUnknown() {
		diags.Append(prior.As(ctx, &priorModel, basetypes.ObjectAsOptions{})...)
		if diags.HasError() {
			return types.ObjectNull(subagentHooksAttrTypes()), diags
		}
	}

	var startAPI, preAPI, postAPI, stopAPI []client.HookDefinition
	if api != nil {
		startAPI = api.Start
		preAPI = api.PreToolUse
		postAPI = api.PostToolUse
		stopAPI = api.Stop
	}

	start, d := hookEntriesFromAPI(ctx, startAPI, priorModel.Start)
	diags.Append(d...)
	pre, d := hookEntriesFromAPI(ctx, preAPI, priorModel.PreToolUse)
	diags.Append(d...)
	post, d := hookEntriesFromAPI(ctx, postAPI, priorModel.PostToolUse)
	diags.Append(d...)
	stop, d := hookEntriesFromAPI(ctx, stopAPI, priorModel.Stop)
	diags.Append(d...)
	if diags.HasError() {
		return types.ObjectNull(subagentHooksAttrTypes()), diags
	}

	obj, d := types.ObjectValueFrom(ctx, subagentHooksAttrTypes(), SubagentHooksModel{
		Start:       start,
		PreToolUse:  pre,
		PostToolUse: post,
		Stop:        stop,
	})
	diags.Append(d...)
	return obj, diags
}

// toAPIProperties converts a Terraform resource plan into a data-plane SubagentProperties payload.
func toAPIProperties(ctx context.Context, plan SubagentResourceModel) (client.SubagentProperties, diag.Diagnostics) {
	var diags diag.Diagnostics

	tools, d := tfconv.StringSetToSorted(ctx, plan.Tools)
	diags.Append(d...)
	mcpTools, d := tfconv.StringSetToSorted(ctx, plan.MCPTools)
	diags.Append(d...)
	commonTools, d := tfconv.StringSetToSorted(ctx, plan.CommonTools)
	diags.Append(d...)
	commonPrompts, d := tfconv.StringSetToSorted(ctx, plan.CommonPrompts)
	diags.Append(d...)
	connectors, d := tfconv.StringSetToSorted(ctx, plan.Connectors)
	diags.Append(d...)
	allowedSkills, d := tfconv.StringSetToSorted(ctx, plan.AllowedSkills)
	diags.Append(d...)
	hooks, d := hooksToAPI(ctx, plan.Hooks)
	diags.Append(d...)
	if diags.HasError() {
		return client.SubagentProperties{}, diags
	}

	return client.SubagentProperties{
		Instructions:           plan.Instructions.ValueString(),
		HandoffDescription:     plan.HandoffDescription.ValueString(),
		Tools:                  tools,
		MCPTools:               mcpTools,
		CommonTools:            commonTools,
		CommonPrompts:          commonPrompts,
		Connectors:             connectors,
		AllowedSkills:          allowedSkills,
		AllowParallelToolCalls: tfconv.OptionalBoolPtr(plan.AllowParallelToolCalls),
		AllowAsSubagent:        tfconv.OptionalBoolPtr(plan.AllowAsSubagent),
		AllowAsTopLevelAgent:   tfconv.OptionalBoolPtr(plan.AllowAsTopLevelAgent),
		EnableSkills:           tfconv.OptionalBoolPtr(plan.EnableSkills),
		LLMModelName:           tfconv.OptionalStringPtr(plan.LLMModelName),
		Temperature:            tfconv.OptionalFloat64Ptr(plan.Temperature),
		Hooks:                  hooks,
	}, diags
}

// fromAPIEnvelope maps a data-plane SubagentEnvelope into Terraform resource state while
// preserving null-vs-empty collection normalization from prior state.
func fromAPIEnvelope(ctx context.Context, env *client.SubagentEnvelope, prior SubagentResourceModel) (SubagentResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	tools, d := tfconv.StringSetFromAPI(ctx, env.Properties.Tools, prior.Tools)
	diags.Append(d...)
	mcpTools, d := tfconv.StringSetFromAPI(ctx, env.Properties.MCPTools, prior.MCPTools)
	diags.Append(d...)
	commonTools, d := tfconv.StringSetFromAPI(ctx, env.Properties.CommonTools, prior.CommonTools)
	diags.Append(d...)
	commonPrompts, d := tfconv.StringSetFromAPI(ctx, env.Properties.CommonPrompts, prior.CommonPrompts)
	diags.Append(d...)
	connectors, d := tfconv.StringSetFromAPI(ctx, env.Properties.Connectors, prior.Connectors)
	diags.Append(d...)
	allowedSkills, d := tfconv.StringSetFromAPI(ctx, env.Properties.AllowedSkills, prior.AllowedSkills)
	diags.Append(d...)
	hooks, d := hooksFromAPI(ctx, env.Properties.Hooks, prior.Hooks)
	diags.Append(d...)

	return SubagentResourceModel{
		Name:                   tfconv.PreserveCaseName(env.Name, prior.Name),
		Instructions:           types.StringValue(env.Properties.Instructions),
		HandoffDescription:     types.StringValue(env.Properties.HandoffDescription),
		Tools:                  tools,
		MCPTools:               mcpTools,
		CommonTools:            commonTools,
		CommonPrompts:          commonPrompts,
		Connectors:             connectors,
		AllowedSkills:          allowedSkills,
		AllowParallelToolCalls: types.BoolPointerValue(env.Properties.AllowParallelToolCalls),
		AllowAsSubagent:        types.BoolPointerValue(env.Properties.AllowAsSubagent),
		AllowAsTopLevelAgent:   types.BoolPointerValue(env.Properties.AllowAsTopLevelAgent),
		EnableSkills:           types.BoolPointerValue(env.Properties.EnableSkills),
		LLMModelName:           tfconv.NormalizeOptionalString(env.Properties.LLMModelName),
		Temperature:            types.Float64PointerValue(env.Properties.Temperature),
		Hooks:                  hooks,
	}, diags
}

func mapEnvelopeToDataSourceModel(ctx context.Context, env *client.SubagentEnvelope) (SubagentDataSourceModel, diag.Diagnostics) {
	emptySet := types.SetValueMust(types.StringType, []attr.Value{})
	prior := SubagentResourceModel{
		Tools:         emptySet,
		MCPTools:      emptySet,
		CommonTools:   emptySet,
		CommonPrompts: emptySet,
		Connectors:    emptySet,
		AllowedSkills: emptySet,
		Hooks:         types.ObjectNull(subagentHooksAttrTypes()),
	}
	m, diags := fromAPIEnvelope(ctx, env, prior)
	return SubagentDataSourceModel(m), diags
}
