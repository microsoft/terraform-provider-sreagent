// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package python_tool

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// PythonToolParameterModel maps a value in the parameters map for sreagent_python_tool resources and data sources.
type PythonToolParameterModel struct {
	Type        types.String `tfsdk:"type"`
	Description types.String `tfsdk:"description"`
	Required    types.Bool   `tfsdk:"required"`
}

// PythonToolResourceModel maps the sreagent_python_tool resource schema.
type PythonToolResourceModel struct {
	Name           types.String `tfsdk:"name"`
	Description    types.String `tfsdk:"description"`
	FunctionCode   types.String `tfsdk:"function_code"`
	Parameters     types.Map    `tfsdk:"parameters"`
	TimeoutSeconds types.Int64  `tfsdk:"timeout_seconds"`
	Dependencies   types.Set    `tfsdk:"dependencies"`
	AuthEnabled    types.Bool   `tfsdk:"auth_enabled"`
	AuthScopes     types.Set    `tfsdk:"auth_scopes"`
	ToolMode       types.String `tfsdk:"tool_mode"`
}

// PythonToolDataSourceModel maps the sreagent_python_tool data source schema.
type PythonToolDataSourceModel struct {
	Name           types.String `tfsdk:"name"`
	Description    types.String `tfsdk:"description"`
	FunctionCode   types.String `tfsdk:"function_code"`
	Parameters     types.Map    `tfsdk:"parameters"`
	TimeoutSeconds types.Int64  `tfsdk:"timeout_seconds"`
	Dependencies   types.Set    `tfsdk:"dependencies"`
	AuthEnabled    types.Bool   `tfsdk:"auth_enabled"`
	AuthScopes     types.Set    `tfsdk:"auth_scopes"`
	ToolMode       types.String `tfsdk:"tool_mode"`
}

func pythonToolParameterAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"type":        types.StringType,
		"description": types.StringType,
		"required":    types.BoolType,
	}
}

func pythonToolParameterObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: pythonToolParameterAttrTypes()}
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
		var paramModels map[string]PythonToolParameterModel
		diags.Append(plan.Parameters.ElementsAs(ctx, &paramModels, false)...)
		if diags.HasError() {
			return client.ToolProperties{}, diags
		}

		keys := make([]string, 0, len(paramModels))
		for k := range paramModels {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		params = make([]client.ToolParameter, 0, len(keys))
		for _, k := range keys {
			pm := paramModels[k]
			params = append(params, client.ToolParameter{
				Name:        k,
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
			out.Parameters = types.MapNull(pythonToolParameterObjectType())
		} else {
			out.Parameters = types.MapValueMust(pythonToolParameterObjectType(), map[string]attr.Value{})
		}
	} else {
		paramModels := make(map[string]PythonToolParameterModel, len(env.Properties.Parameters))
		for _, p := range env.Properties.Parameters {
			paramModels[p.Name] = PythonToolParameterModel{
				Type:        tfconv.NormalizeOptionalString(p.Type),
				Description: tfconv.NormalizeOptionalString(p.Description),
				Required:    types.BoolValue(p.Required),
			}
		}
		paramMap, d := types.MapValueFrom(ctx, pythonToolParameterObjectType(), paramModels)
		diags.Append(d...)
		out.Parameters = paramMap
	}

	return out, diags
}

func mapEnvelopeToDataSourceModel(ctx context.Context, env *client.ToolEnvelope) (PythonToolDataSourceModel, diag.Diagnostics) {
	emptySet := types.SetValueMust(types.StringType, []attr.Value{})
	emptyParams := types.MapValueMust(pythonToolParameterObjectType(), map[string]attr.Value{})
	m, diags := fromAPIEnvelope(ctx, env, PythonToolResourceModel{
		Parameters:   emptyParams,
		Dependencies: emptySet,
		AuthScopes:   emptySet,
	})
	return PythonToolDataSourceModel(m), diags
}
