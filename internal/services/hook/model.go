// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package hook

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// HookResourceModel maps the sreagent_hook resource schema.
type HookResourceModel struct {
	Name           types.String `tfsdk:"name"`
	EventType      types.String `tfsdk:"event_type"`
	ActivationMode types.String `tfsdk:"activation_mode"`
	Description    types.String `tfsdk:"description"`
	Type           types.String `tfsdk:"type"`
	Prompt         types.String `tfsdk:"prompt"`
	Command        types.String `tfsdk:"command"`
	Script         types.String `tfsdk:"script"`
	Matcher        types.String `tfsdk:"matcher"`
	FailMode       types.String `tfsdk:"fail_mode"`
	Timeout        types.Int64  `tfsdk:"timeout"`
	MaxRejections  types.Int64  `tfsdk:"max_rejections"`
	Model          types.String `tfsdk:"model"`
	Sources        types.Set    `tfsdk:"sources"`
}

// HookDataSourceModel maps both sreagent_hook and items in sreagent_hooks.hooks.
type HookDataSourceModel struct {
	Name           types.String `tfsdk:"name"`
	EventType      types.String `tfsdk:"event_type"`
	ActivationMode types.String `tfsdk:"activation_mode"`
	Description    types.String `tfsdk:"description"`
	Type           types.String `tfsdk:"type"`
	Prompt         types.String `tfsdk:"prompt"`
	Command        types.String `tfsdk:"command"`
	Script         types.String `tfsdk:"script"`
	Matcher        types.String `tfsdk:"matcher"`
	FailMode       types.String `tfsdk:"fail_mode"`
	Timeout        types.Int64  `tfsdk:"timeout"`
	MaxRejections  types.Int64  `tfsdk:"max_rejections"`
	Model          types.String `tfsdk:"model"`
	Sources        types.Set    `tfsdk:"sources"`
}

// HooksListDataSourceModel maps the sreagent_hooks list data source schema.
type HooksListDataSourceModel struct {
	Hooks types.List `tfsdk:"hooks"`
}

func hookDataSourceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":            types.StringType,
		"event_type":      types.StringType,
		"activation_mode": types.StringType,
		"description":     types.StringType,
		"type":            types.StringType,
		"prompt":          types.StringType,
		"command":         types.StringType,
		"script":          types.StringType,
		"matcher":         types.StringType,
		"fail_mode":       types.StringType,
		"timeout":         types.Int64Type,
		"max_rejections":  types.Int64Type,
		"model":           types.StringType,
		"sources":         types.SetType{ElemType: types.StringType},
	}
}

func hookDataSourceObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: hookDataSourceAttrTypes()}
}

// toAPIProperties converts a Terraform resource plan into a data-plane HookProperties payload.
func toAPIProperties(ctx context.Context, plan HookResourceModel) (client.HookProperties, diag.Diagnostics) {
	var diags diag.Diagnostics

	sources, d := tfconv.StringSetToSorted(ctx, plan.Sources)
	diags.Append(d...)
	if diags.HasError() {
		return client.HookProperties{}, diags
	}

	activationMode := ""
	if !plan.ActivationMode.IsNull() && !plan.ActivationMode.IsUnknown() {
		activationMode = plan.ActivationMode.ValueString()
	}

	return client.HookProperties{
		EventType:      plan.EventType.ValueString(),
		ActivationMode: activationMode,
		Description:    tfconv.OptionalStringPtr(plan.Description),
		Hook: client.HookDefinition{
			Type:          plan.Type.ValueString(),
			Prompt:        tfconv.OptionalStringPtr(plan.Prompt),
			Command:       tfconv.OptionalStringPtr(plan.Command),
			Script:        tfconv.OptionalStringPtr(plan.Script),
			Matcher:       tfconv.OptionalStringPtr(plan.Matcher),
			FailMode:      tfconv.OptionalStringPtr(plan.FailMode),
			Timeout:       tfconv.OptionalInt64Ptr(plan.Timeout),
			MaxRejections: tfconv.OptionalInt64Ptr(plan.MaxRejections),
			Model:         tfconv.OptionalStringPtr(plan.Model),
			Sources:       tfconv.NilIfEmpty(sources),
		},
	}, diags
}

// fromAPIEnvelope maps a data-plane HookEnvelope into Terraform resource state while
// preserving null-vs-empty collection normalization from prior state.
func fromAPIEnvelope(ctx context.Context, env *client.HookEnvelope, prior HookResourceModel) (HookResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	sources, d := tfconv.StringSetFromAPI(ctx, env.Properties.Hook.Sources, prior.Sources)
	diags.Append(d...)

	return HookResourceModel{
		Name:           tfconv.PreserveCaseName(env.Name, prior.Name),
		EventType:      types.StringValue(env.Properties.EventType),
		ActivationMode: tfconv.NormalizeStringValue(env.Properties.ActivationMode),
		Description:    tfconv.NormalizeOptionalString(env.Properties.Description),
		Type:           types.StringValue(env.Properties.Hook.Type),
		Prompt:         tfconv.NormalizeOptionalString(env.Properties.Hook.Prompt),
		Command:        tfconv.NormalizeOptionalString(env.Properties.Hook.Command),
		Script:         tfconv.NormalizeOptionalString(env.Properties.Hook.Script),
		Matcher:        tfconv.NormalizeOptionalString(env.Properties.Hook.Matcher),
		FailMode:       tfconv.NormalizeOptionalString(env.Properties.Hook.FailMode),
		Timeout:        types.Int64PointerValue(env.Properties.Hook.Timeout),
		MaxRejections:  types.Int64PointerValue(env.Properties.Hook.MaxRejections),
		Model:          tfconv.NormalizeOptionalString(env.Properties.Hook.Model),
		Sources:        sources,
	}, diags
}

func mapEnvelopeToDataSourceModel(ctx context.Context, env *client.HookEnvelope) (HookDataSourceModel, diag.Diagnostics) {
	emptySet := types.SetValueMust(types.StringType, []attr.Value{})
	m, diags := fromAPIEnvelope(ctx, env, HookResourceModel{Sources: emptySet})
	return HookDataSourceModel(m), diags
}
