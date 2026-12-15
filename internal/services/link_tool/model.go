// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package link_tool

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// LinkToolParameterModel maps an element of parameters in sreagent_link_tool resources and data sources.
type LinkToolParameterModel struct {
	Name        types.String `tfsdk:"name"`
	Type        types.String `tfsdk:"type"`
	Description types.String `tfsdk:"description"`
	Required    types.Bool   `tfsdk:"required"`
}

// LinkToolResourceModel maps the sreagent_link_tool resource schema.
type LinkToolResourceModel struct {
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Template    types.String `tfsdk:"template"`
	Parameters  types.List   `tfsdk:"parameters"`
	ToolMode    types.String `tfsdk:"tool_mode"`
}

// LinkToolDataSourceModel maps both sreagent_link_tool and items in sreagent_link_tools.link_tools.
type LinkToolDataSourceModel struct {
	Name        types.String `tfsdk:"name"`
	Description types.String `tfsdk:"description"`
	Template    types.String `tfsdk:"template"`
	Parameters  types.List   `tfsdk:"parameters"`
	ToolMode    types.String `tfsdk:"tool_mode"`
}

// LinkToolsListDataSourceModel maps the sreagent_link_tools list data source schema.
type LinkToolsListDataSourceModel struct {
	LinkTools types.List `tfsdk:"link_tools"`
}

func linkToolParameterAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":        types.StringType,
		"type":        types.StringType,
		"description": types.StringType,
		"required":    types.BoolType,
	}
}

func linkToolParameterObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: linkToolParameterAttrTypes()}
}

func linkToolDataSourceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":        types.StringType,
		"description": types.StringType,
		"template":    types.StringType,
		"parameters":  types.ListType{ElemType: linkToolParameterObjectType()},
		"tool_mode":   types.StringType,
	}
}

func linkToolDataSourceObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: linkToolDataSourceAttrTypes()}
}

func toAPIProperties(ctx context.Context, plan LinkToolResourceModel) (client.ToolProperties, diag.Diagnostics) {
	var diags diag.Diagnostics

	var params []client.ToolParameter
	if !plan.Parameters.IsNull() && !plan.Parameters.IsUnknown() {
		var paramModels []LinkToolParameterModel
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
			out.Parameters = types.ListNull(linkToolParameterObjectType())
		} else {
			out.Parameters = types.ListValueMust(linkToolParameterObjectType(), []attr.Value{})
		}
	} else {
		paramModels := make([]LinkToolParameterModel, 0, len(env.Properties.Parameters))
		for _, p := range env.Properties.Parameters {
			paramModels = append(paramModels, LinkToolParameterModel{
				Name:        types.StringValue(p.Name),
				Type:        tfconv.NormalizeOptionalString(p.Type),
				Description: tfconv.NormalizeOptionalString(p.Description),
				Required:    types.BoolValue(p.Required),
			})
		}
		paramList, d := types.ListValueFrom(ctx, linkToolParameterObjectType(), paramModels)
		diags.Append(d...)
		out.Parameters = paramList
	}

	return out, diags
}

func mapEnvelopeToDataSourceModel(ctx context.Context, env *client.ToolEnvelope) (LinkToolDataSourceModel, diag.Diagnostics) {
	emptyParams := types.ListValueMust(linkToolParameterObjectType(), []attr.Value{})
	m, diags := fromAPIEnvelope(ctx, env, LinkToolResourceModel{Parameters: emptyParams})
	return LinkToolDataSourceModel(m), diags
}
