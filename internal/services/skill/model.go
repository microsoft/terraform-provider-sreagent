// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package skill

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// SkillResourceModel maps the sreagent_skill resource schema.
type SkillResourceModel struct {
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	SkillContent    types.String `tfsdk:"skill_content"`
	Tools           types.Set    `tfsdk:"tools"`
	AdditionalFiles types.Set    `tfsdk:"additional_files"`
}

// SkillAdditionalFileModel maps an element of additional_files in skill resources and data sources.
type SkillAdditionalFileModel struct {
	FilePath types.String `tfsdk:"file_path"`
	Content  types.String `tfsdk:"content"`
}

// SkillDataSourceModel maps both sreagent_skill and items in sreagent_skills.skills.
type SkillDataSourceModel struct {
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	SkillContent    types.String `tfsdk:"skill_content"`
	Tools           types.Set    `tfsdk:"tools"`
	AdditionalFiles types.Set    `tfsdk:"additional_files"`
}

// SkillsListDataSourceModel maps the sreagent_skills list data source schema.
type SkillsListDataSourceModel struct {
	Skills types.List `tfsdk:"skills"`
}

func additionalFileAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"file_path": types.StringType,
		"content":   types.StringType,
	}
}

func additionalFileObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: additionalFileAttrTypes()}
}

func skillDataSourceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":             types.StringType,
		"description":      types.StringType,
		"skill_content":    types.StringType,
		"tools":            types.SetType{ElemType: types.StringType},
		"additional_files": types.SetType{ElemType: additionalFileObjectType()},
	}
}

func skillDataSourceObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: skillDataSourceAttrTypes()}
}

// toAPIProperties converts a Terraform resource plan into a data-plane SkillProperties payload.
func toAPIProperties(ctx context.Context, plan SkillResourceModel) (client.SkillProperties, diag.Diagnostics) {
	var diags diag.Diagnostics

	tools, d := tfconv.StringSetToSorted(ctx, plan.Tools)
	diags.Append(d...)
	if diags.HasError() {
		return client.SkillProperties{}, diags
	}

	files := []client.SkillAdditionalFile{}
	if !plan.AdditionalFiles.IsNull() && !plan.AdditionalFiles.IsUnknown() {
		var fileModels []SkillAdditionalFileModel
		diags.Append(plan.AdditionalFiles.ElementsAs(ctx, &fileModels, false)...)
		if diags.HasError() {
			return client.SkillProperties{}, diags
		}

		for _, fm := range fileModels {
			files = append(files, client.SkillAdditionalFile{
				FilePath: fm.FilePath.ValueString(),
				Content:  fm.Content.ValueString(),
			})
		}

		sort.Slice(files, func(i, j int) bool {
			return files[i].FilePath < files[j].FilePath
		})
	}

	return client.SkillProperties{
		Description:     plan.Description.ValueString(),
		Tools:           tools,
		SkillContent:    plan.SkillContent.ValueString(),
		AdditionalFiles: files,
	}, diags
}

// fromAPIEnvelope maps a data-plane SkillEnvelope into Terraform resource state while
// preserving null-vs-empty collection normalization from prior state.
func fromAPIEnvelope(ctx context.Context, env *client.SkillEnvelope, prior SkillResourceModel) (SkillResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	toolsSet, d := tfconv.StringSetFromAPI(ctx, env.Properties.Tools, prior.Tools)
	diags.Append(d...)

	out := SkillResourceModel{
		Name:         tfconv.PreserveCaseName(env.Name, prior.Name),
		Description:  types.StringValue(env.Properties.Description),
		SkillContent: types.StringValue(env.Properties.SkillContent),
		Tools:        toolsSet,
	}

	if len(env.Properties.AdditionalFiles) == 0 {
		if prior.AdditionalFiles.IsNull() {
			out.AdditionalFiles = types.SetNull(additionalFileObjectType())
		} else {
			out.AdditionalFiles = types.SetValueMust(additionalFileObjectType(), []attr.Value{})
		}
	} else {
		fileModels := make([]SkillAdditionalFileModel, 0, len(env.Properties.AdditionalFiles))
		for _, f := range env.Properties.AdditionalFiles {
			fileModels = append(fileModels, SkillAdditionalFileModel{
				FilePath: types.StringValue(f.FilePath),
				Content:  types.StringValue(f.Content),
			})
		}
		filesSet, d := types.SetValueFrom(ctx, additionalFileObjectType(), fileModels)
		diags.Append(d...)
		out.AdditionalFiles = filesSet
	}

	return out, diags
}

func mapEnvelopeToDataSourceModel(ctx context.Context, env *client.SkillEnvelope) (SkillDataSourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	emptySet := types.SetValueMust(types.StringType, []attr.Value{})
	toolsSet, d := tfconv.StringSetFromAPI(ctx, env.Properties.Tools, emptySet)
	diags.Append(d...)

	fileModels := make([]SkillAdditionalFileModel, 0, len(env.Properties.AdditionalFiles))
	for _, f := range env.Properties.AdditionalFiles {
		fileModels = append(fileModels, SkillAdditionalFileModel{
			FilePath: types.StringValue(f.FilePath),
			Content:  types.StringValue(f.Content),
		})
	}
	filesSet, d := types.SetValueFrom(ctx, additionalFileObjectType(), fileModels)
	diags.Append(d...)

	return SkillDataSourceModel{
		Name:            types.StringValue(env.Name),
		Description:     types.StringValue(env.Properties.Description),
		SkillContent:    types.StringValue(env.Properties.SkillContent),
		Tools:           toolsSet,
		AdditionalFiles: filesSet,
	}, diags
}
