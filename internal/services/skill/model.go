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
	AdditionalFiles types.Map    `tfsdk:"additional_files"`
}

// SkillDataSourceModel maps the sreagent_skill data source schema.
type SkillDataSourceModel struct {
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	SkillContent    types.String `tfsdk:"skill_content"`
	Tools           types.Set    `tfsdk:"tools"`
	AdditionalFiles types.Map    `tfsdk:"additional_files"`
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
		var fileMap map[string]string
		diags.Append(plan.AdditionalFiles.ElementsAs(ctx, &fileMap, false)...)
		if diags.HasError() {
			return client.SkillProperties{}, diags
		}

		keys := make([]string, 0, len(fileMap))
		for k := range fileMap {
			keys = append(keys, k)
		}
		sort.Strings(keys)

		files = make([]client.SkillAdditionalFile, 0, len(keys))
		for _, k := range keys {
			files = append(files, client.SkillAdditionalFile{
				FilePath: k,
				Content:  fileMap[k],
			})
		}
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
			out.AdditionalFiles = types.MapNull(types.StringType)
		} else {
			out.AdditionalFiles = types.MapValueMust(types.StringType, map[string]attr.Value{})
		}
	} else {
		fileMap := make(map[string]string, len(env.Properties.AdditionalFiles))
		for _, f := range env.Properties.AdditionalFiles {
			fileMap[f.FilePath] = f.Content
		}
		filesMap, d := types.MapValueFrom(ctx, types.StringType, fileMap)
		diags.Append(d...)
		out.AdditionalFiles = filesMap
	}

	return out, diags
}

func mapEnvelopeToDataSourceModel(ctx context.Context, env *client.SkillEnvelope) (SkillDataSourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	emptySet := types.SetValueMust(types.StringType, []attr.Value{})
	toolsSet, d := tfconv.StringSetFromAPI(ctx, env.Properties.Tools, emptySet)
	diags.Append(d...)

	var filesMap types.Map
	if len(env.Properties.AdditionalFiles) == 0 {
		filesMap = types.MapValueMust(types.StringType, map[string]attr.Value{})
	} else {
		fileMap := make(map[string]string, len(env.Properties.AdditionalFiles))
		for _, f := range env.Properties.AdditionalFiles {
			fileMap[f.FilePath] = f.Content
		}
		filesMap, d = types.MapValueFrom(ctx, types.StringType, fileMap)
		diags.Append(d...)
	}

	return SkillDataSourceModel{
		Name:            types.StringValue(env.Name),
		Description:     types.StringValue(env.Properties.Description),
		SkillContent:    types.StringValue(env.Properties.SkillContent),
		Tools:           toolsSet,
		AdditionalFiles: filesMap,
	}, diags
}
