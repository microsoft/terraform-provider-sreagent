// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package kusto_tool

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// KustoToolParameterModel maps a value in the parameters map for sreagent_kusto_tool resources and data sources.
type KustoToolParameterModel struct {
	Type        types.String `tfsdk:"type"`
	Description types.String `tfsdk:"description"`
	Required    types.Bool   `tfsdk:"required"`
}

// KustoToolResourceModel maps the sreagent_kusto_tool resource schema.
type KustoToolResourceModel struct {
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Connector   types.String `tfsdk:"connector"`
	ClusterURI  types.String `tfsdk:"cluster_uri"`
	Database    types.String `tfsdk:"database"`
	Query       types.String `tfsdk:"query"`
	Parameters  types.Map    `tfsdk:"parameters"`
	ToolMode    types.String `tfsdk:"tool_mode"`
}

// KustoToolDataSourceModel maps the sreagent_kusto_tool data source schema.
type KustoToolDataSourceModel struct {
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Connector   types.String `tfsdk:"connector"`
	ClusterURI  types.String `tfsdk:"cluster_uri"`
	Database    types.String `tfsdk:"database"`
	Query       types.String `tfsdk:"query"`
	Parameters  types.Map    `tfsdk:"parameters"`
	ToolMode    types.String `tfsdk:"tool_mode"`
}

func kustoToolParameterAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"type":        types.StringType,
		"description": types.StringType,
		"required":    types.BoolType,
	}
}

func kustoToolParameterObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: kustoToolParameterAttrTypes()}
}

func toAPIProperties(ctx context.Context, plan KustoToolResourceModel) (client.ToolProperties, diag.Diagnostics) {
	var diags diag.Diagnostics

	var params []client.ToolParameter
	if !plan.Parameters.IsNull() && !plan.Parameters.IsUnknown() {
		var paramModels map[string]KustoToolParameterModel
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
		Type:        client.ToolTypeKusto,
		Description: tfconv.OptionalStringPtr(plan.Description),
		Connector:   tfconv.OptionalStringPtr(plan.Connector),
		ClusterURI:  tfconv.OptionalStringPtr(plan.ClusterURI),
		Database:    tfconv.OptionalStringPtr(plan.Database),
		Query:       tfconv.OptionalStringPtr(plan.Query),
		Parameters:  params,
		ToolMode:    tfconv.OptionalStringPtr(plan.ToolMode),
	}, diags
}

func fromAPIEnvelope(ctx context.Context, env *client.ToolEnvelope, prior KustoToolResourceModel) (KustoToolResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	databaseVal := ""
	if env.Properties.Database != nil {
		databaseVal = *env.Properties.Database
	}

	queryVal := ""
	if env.Properties.Query != nil {
		queryVal = *env.Properties.Query
	}

	toolMode := tfconv.NormalizeOptionalString(env.Properties.ToolMode)
	if toolMode.IsNull() {
		toolMode = types.StringValue(defaultKustoToolMode)
	}

	out := KustoToolResourceModel{
		Name:        tfconv.PreserveCaseName(env.Name, prior.Name),
		Description: tfconv.NormalizeOptionalString(env.Properties.Description),
		Connector:   tfconv.NormalizeOptionalString(env.Properties.Connector),
		ClusterURI:  tfconv.NormalizeOptionalString(env.Properties.ClusterURI),
		Database:    types.StringValue(databaseVal),
		Query:       types.StringValue(queryVal),
		ToolMode:    toolMode,
	}

	if len(env.Properties.Parameters) == 0 {
		if prior.Parameters.IsNull() {
			out.Parameters = types.MapNull(kustoToolParameterObjectType())
		} else {
			out.Parameters = types.MapValueMust(kustoToolParameterObjectType(), map[string]attr.Value{})
		}
	} else {
		paramModels := make(map[string]KustoToolParameterModel, len(env.Properties.Parameters))
		for _, p := range env.Properties.Parameters {
			paramModels[p.Name] = KustoToolParameterModel{
				Type:        tfconv.NormalizeOptionalString(p.Type),
				Description: tfconv.NormalizeOptionalString(p.Description),
				Required:    types.BoolValue(p.Required),
			}
		}
		paramMap, d := types.MapValueFrom(ctx, kustoToolParameterObjectType(), paramModels)
		diags.Append(d...)
		out.Parameters = paramMap
	}

	return out, diags
}

func mapEnvelopeToDataSourceModel(ctx context.Context, env *client.ToolEnvelope) (KustoToolDataSourceModel, diag.Diagnostics) {
	emptyParams := types.MapValueMust(kustoToolParameterObjectType(), map[string]attr.Value{})
	m, diags := fromAPIEnvelope(ctx, env, KustoToolResourceModel{Parameters: emptyParams})
	return KustoToolDataSourceModel(m), diags
}
