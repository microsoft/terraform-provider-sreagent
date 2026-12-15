// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package common_prompt

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// CommonPromptResourceModel maps the sreagent_common_prompt resource schema.
type CommonPromptResourceModel struct {
	Name   types.String `tfsdk:"name"`
	Prompt types.String `tfsdk:"prompt"`
}

// CommonPromptDataSourceModel maps both data.sreagent_common_prompt and items in
// data.sreagent_common_prompts.common_prompts.
type CommonPromptDataSourceModel struct {
	Name   types.String `tfsdk:"name"`
	Prompt types.String `tfsdk:"prompt"`
}

// CommonPromptsListDataSourceModel maps the data.sreagent_common_prompts list data source schema.
type CommonPromptsListDataSourceModel struct {
	CommonPrompts types.List `tfsdk:"common_prompts"`
}

func commonPromptDataSourceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":   types.StringType,
		"prompt": types.StringType,
	}
}

func commonPromptDataSourceObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: commonPromptDataSourceAttrTypes()}
}

func toAPIProperties(plan CommonPromptResourceModel) client.CommonPromptProperties {
	return client.CommonPromptProperties{
		Prompt: plan.Prompt.ValueString(),
	}
}

func fromAPIEnvelope(env *client.CommonPromptEnvelope, prior CommonPromptResourceModel) CommonPromptResourceModel {
	return CommonPromptResourceModel{
		Name:   tfconv.PreserveCaseName(env.Name, prior.Name),
		Prompt: types.StringValue(env.Properties.Prompt),
	}
}

func mapEnvelopeToDataSourceModel(env *client.CommonPromptEnvelope) CommonPromptDataSourceModel {
	return CommonPromptDataSourceModel(fromAPIEnvelope(env, CommonPromptResourceModel{}))
}
