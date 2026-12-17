// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package link_tool

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// LinkToolParameterModel maps a value in the parameters map for sreagent_link_tool resources and data sources.
type LinkToolParameterModel struct {
	Type        types.String `tfsdk:"type"`
	Description types.String `tfsdk:"description"`
	Required    types.Bool   `tfsdk:"required"`
}

// LinkToolResourceModel maps the sreagent_link_tool resource schema.
type LinkToolResourceModel struct {
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Template    types.String `tfsdk:"template"`
	Parameters  types.Map    `tfsdk:"parameters"`
	ToolMode    types.String `tfsdk:"tool_mode"`
}

// LinkToolDataSourceModel maps the sreagent_link_tool data source schema.
type LinkToolDataSourceModel struct {
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Template    types.String `tfsdk:"template"`
	Parameters  types.Map    `tfsdk:"parameters"`
	ToolMode    types.String `tfsdk:"tool_mode"`
}

func linkToolParameterAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"type":        types.StringType,
		"description": types.StringType,
		"required":    types.BoolType,
	}
}

func linkToolParameterObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: linkToolParameterAttrTypes()}
}

func toAPIProperties(ctx context.Context, plan LinkToolResourceModel) (client.ToolProperties, diag.Diagnostics) {
	var diags diag.Diagnostics

	var params []client.ToolParameter
	if !plan.Parameters.IsNull() && !plan.Parameters.IsUnknown() {
		var paramModels map[string]LinkToolParameterModel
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
		Type:        client.ToolTypeLink,
		Description: tfconv.OptionalStringPtr(plan.Description),
		Template:    tfconv.OptionalStringPtr(plan.Template),
		Parameters:  params,
		ToolMode:    tfconv.OptionalStringPtr(plan.ToolMode),
	}, diags
}

func fromAPIEnvelope(ctx context.Context, env *client.ToolEnvelope, prior LinkToolResourceModel) (LinkToolResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	templateVal := ""
	if env.Properties.Template != nil {
		templateVal = *env.Properties.Template
	}

	toolMode := tfconv.NormalizeOptionalString(env.Properties.ToolMode)
	if toolMode.IsNull() {
		toolMode = types.StringValue(defaultLinkToolMode)
	}

	out := LinkToolResourceModel{
		Name:        tfconv.PreserveCaseName(env.Name, prior.Name),
		Description: tfconv.NormalizeOptionalString(env.Properties.Description),
		Template:    types.StringValue(templateVal),
		ToolMode:    toolMode,
	}

	if len(env.Properties.Parameters) == 0 {
		if prior.Parameters.IsNull() {
			out.Parameters = types.MapNull(linkToolParameterObjectType())
		} else {
			out.Parameters = types.MapValueMust(linkToolParameterObjectType(), map[string]attr.Value{})
		}
	} else {
		paramModels := make(map[string]LinkToolParameterModel, len(env.Properties.Parameters))
		for _, p := range env.Properties.Parameters {
			paramModels[p.Name] = LinkToolParameterModel{
				Type:        tfconv.NormalizeOptionalString(p.Type),
				Description: tfconv.NormalizeOptionalString(p.Description),
				Required:    types.BoolValue(p.Required),
			}
		}
		paramMap, d := types.MapValueFrom(ctx, linkToolParameterObjectType(), paramModels)
		diags.Append(d...)
		out.Parameters = paramMap
	}

	return out, diags
}

func mapEnvelopeToDataSourceModel(ctx context.Context, env *client.ToolEnvelope) (LinkToolDataSourceModel, diag.Diagnostics) {
	emptyParams := types.MapValueMust(linkToolParameterObjectType(), map[string]attr.Value{})
	m, diags := fromAPIEnvelope(ctx, env, LinkToolResourceModel{Parameters: emptyParams})
	return LinkToolDataSourceModel(m), diags
}
