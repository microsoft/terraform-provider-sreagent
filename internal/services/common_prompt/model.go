// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package common_prompt

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// CommonPromptResourceModel maps the sreagent_common_prompt resource schema.
type CommonPromptResourceModel struct {
	Name   types.String `tfsdk:"name"`
	Prompt types.String `tfsdk:"prompt"`
}

// CommonPromptDataSourceModel maps data.sreagent_common_prompt.
type CommonPromptDataSourceModel struct {
	Name   types.String `tfsdk:"name"`
	Prompt types.String `tfsdk:"prompt"`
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
