// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package python_tool

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// PythonToolParameterModel maps an element of parameters in sreagent_python_tool resources and data sources.
type PythonToolParameterModel struct {
	Name        types.String `tfsdk:"name"`
	Type        types.String `tfsdk:"type"`
	Description types.String `tfsdk:"description"`
	Required    types.Bool   `tfsdk:"required"`
}

// PythonToolResourceModel maps the sreagent_python_tool resource schema.
type PythonToolResourceModel struct {
	Name           types.String `tfsdk:"name"`
	Description    types.String `tfsdk:"description"`
	FunctionCode   types.String `tfsdk:"function_code"`
	Parameters     types.List   `tfsdk:"parameters"`
	TimeoutSeconds types.Int64  `tfsdk:"timeout_seconds"`
	Dependencies   types.Set    `tfsdk:"dependencies"`
	AuthEnabled    types.Bool   `tfsdk:"auth_enabled"`
	AuthScopes     types.Set    `tfsdk:"auth_scopes"`
	ToolMode       types.String `tfsdk:"tool_mode"`
}

// PythonToolDataSourceModel maps both sreagent_python_tool and items in sreagent_python_tools.python_tools.
type PythonToolDataSourceModel struct {
	Name           types.String `tfsdk:"name"`
	Description    types.String `tfsdk:"description"`
	FunctionCode   types.String `tfsdk:"function_code"`
	Parameters     types.List   `tfsdk:"parameters"`
	TimeoutSeconds types.Int64  `tfsdk:"timeout_seconds"`
	Dependencies   types.Set    `tfsdk:"dependencies"`
	AuthEnabled    types.Bool   `tfsdk:"auth_enabled"`
	AuthScopes     types.Set    `tfsdk:"auth_scopes"`
	ToolMode       types.String `tfsdk:"tool_mode"`
}

// PythonToolsListDataSourceModel maps the sreagent_python_tools list data source schema.
type PythonToolsListDataSourceModel struct {
	PythonTools types.List `tfsdk:"python_tools"`
}

func pythonToolParameterAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":        types.StringType,
		"type":        types.StringType,
		"description": types.StringType,
		"required":    types.BoolType,
	}
}

func pythonToolParameterObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: pythonToolParameterAttrTypes()}
}

func pythonToolDataSourceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":            types.StringType,
		"description":     types.StringType,
		"function_code":   types.StringType,
		"parameters":      types.ListType{ElemType: pythonToolParameterObjectType()},
		"timeout_seconds": types.Int64Type,
		"dependencies":    types.SetType{ElemType: types.StringType},
		"auth_enabled":    types.BoolType,
		"auth_scopes":     types.SetType{ElemType: types.StringType},
		"tool_mode":       types.StringType,
	}
}

func pythonToolDataSourceObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: pythonToolDataSourceAttrTypes()}
}

func toAPIProperties(ctx context.Context, plan PythonToolResourceModel) (client.ToolProperties, diag.Diagnostics) {
	var diags diag.Diagnostics

	deps, d := tfconv.StringSetToSorted(ctx, plan.Dependencies)
	diags.Append(d...)
	if diags.HasError() {
		return client.ToolProperties{}, diags
	}

	scopes, d := tfconv.StringSetToSorted(ctx, plan.AuthScopes)
	diags.Append(d...)
	if diags.HasError() {
		return client.ToolProperties{}, diags
	}

	var params []client.ToolParameter
	if !plan.Parameters.IsNull() && !plan.Parameters.IsUnknown() {
		var paramModels []PythonToolParameterModel
		diags.Append(plan.Parameters.ElementsAs(ctx, &paramModels, false)...)
		if diags.HasError() {
			return client.ToolProperties{}, diags
		}

		params = make([]client.ToolParameter, 0, len(paramModels))
		for _, pm := range paramModels {
			params = append(params, client.ToolParameter{
				Name:        pm.Name.ValueString(),
				Type:        tfconv.OptionalStringPtr(pm.Type),
				Description: tfconv.OptionalStringPtr(pm.Description),
				Required:    pm.Required.ValueBool(),
			})
		}
	}

	return client.ToolProperties{
		Type:           client.ToolTypePythonFunction,
		Description:    tfconv.OptionalStringPtr(plan.Description),
		FunctionCode:   tfconv.OptionalStringPtr(plan.FunctionCode),
		Parameters:     params,
		TimeoutSeconds: tfconv.OptionalInt64Ptr(plan.TimeoutSeconds),
		Dependencies:   tfconv.NilIfEmpty(deps),
		AuthEnabled:    tfconv.OptionalBoolPtr(plan.AuthEnabled),
		AuthScopes:     tfconv.NilIfEmpty(scopes),
		ToolMode:       tfconv.OptionalStringPtr(plan.ToolMode),
	}, diags
}

func fromAPIEnvelope(ctx context.Context, env *client.ToolEnvelope, prior PythonToolResourceModel) (PythonToolResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	functionCode := ""
	if env.Properties.FunctionCode != nil {
		functionCode = *env.Properties.FunctionCode
	}

	timeout := types.Int64Value(defaultPythonTimeoutSeconds)
	if env.Properties.TimeoutSeconds != nil {
		timeout = types.Int64Value(*env.Properties.TimeoutSeconds)
	}

	authEnabled := types.BoolValue(false)
	if env.Properties.AuthEnabled != nil {
		authEnabled = types.BoolValue(*env.Properties.AuthEnabled)
	}

	toolMode := tfconv.NormalizeOptionalString(env.Properties.ToolMode)
	if toolMode.IsNull() {
		toolMode = types.StringValue(defaultPythonToolMode)
	}

	deps, d := tfconv.StringSetFromAPI(ctx, env.Properties.Dependencies, prior.Dependencies)
	diags.Append(d...)

	scopes, d := tfconv.StringSetFromAPI(ctx, env.Properties.AuthScopes, prior.AuthScopes)
	diags.Append(d...)

	out := PythonToolResourceModel{
		Name:           tfconv.PreserveCaseName(env.Name, prior.Name),
		Description:    tfconv.NormalizeOptionalString(env.Properties.Description),
		FunctionCode:   types.StringValue(functionCode),
		TimeoutSeconds: timeout,
		Dependencies:   deps,
		AuthEnabled:    authEnabled,
		AuthScopes:     scopes,
		ToolMode:       toolMode,
	}

	if len(env.Properties.Parameters) == 0 {
		if prior.Parameters.IsNull() {
			out.Parameters = types.ListNull(pythonToolParameterObjectType())
		} else {
			out.Parameters = types.ListValueMust(pythonToolParameterObjectType(), []attr.Value{})
		}
	} else {
		paramModels := make([]PythonToolParameterModel, 0, len(env.Properties.Parameters))
		for _, p := range env.Properties.Parameters {
			paramModels = append(paramModels, PythonToolParameterModel{
				Name:        types.StringValue(p.Name),
				Type:        tfconv.NormalizeOptionalString(p.Type),
				Description: tfconv.NormalizeOptionalString(p.Description),
				Required:    types.BoolValue(p.Required),
			})
		}
		paramList, d := types.ListValueFrom(ctx, pythonToolParameterObjectType(), paramModels)
		diags.Append(d...)
		out.Parameters = paramList
	}

	return out, diags
}

func mapEnvelopeToDataSourceModel(ctx context.Context, env *client.ToolEnvelope) (PythonToolDataSourceModel, diag.Diagnostics) {
	emptySet := types.SetValueMust(types.StringType, []attr.Value{})
	emptyParams := types.ListValueMust(pythonToolParameterObjectType(), []attr.Value{})
	m, diags := fromAPIEnvelope(ctx, env, PythonToolResourceModel{
		Parameters:   emptyParams,
		Dependencies: emptySet,
		AuthScopes:   emptySet,
	})
	return PythonToolDataSourceModel(m), diags
}
