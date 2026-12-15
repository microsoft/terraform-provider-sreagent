// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package repository

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// RepositoryResourceModel maps the sreagent_repository resource schema.
type RepositoryResourceModel struct {
	Name                types.String `tfsdk:"name"`
	URL                 types.String `tfsdk:"url"`
	Description         types.String `tfsdk:"description"`
	Type                types.String `tfsdk:"type"`
	Branch              types.String `tfsdk:"branch"`
	SparseCheckoutPaths types.Set    `tfsdk:"sparse_checkout_paths"`
	AutoRegisterSkills  types.Bool   `tfsdk:"auto_register_skills"`
}

// RepositoryDataSourceModel maps both data.sreagent_repository and items in data.sreagent_repositories.repositories.
type RepositoryDataSourceModel struct {
	Name                types.String `tfsdk:"name"`
	URL                 types.String `tfsdk:"url"`
	Description         types.String `tfsdk:"description"`
	Type                types.String `tfsdk:"type"`
	Branch              types.String `tfsdk:"branch"`
	SparseCheckoutPaths types.Set    `tfsdk:"sparse_checkout_paths"`
	AutoRegisterSkills  types.Bool   `tfsdk:"auto_register_skills"`
	CloneStatus         types.String `tfsdk:"clone_status"`
	LocalPath           types.String `tfsdk:"local_path"`
	LatestCommit        types.String `tfsdk:"latest_commit"`
	LastSuccessfulSync  types.String `tfsdk:"last_successful_sync"`
	ScanStatus          types.String `tfsdk:"scan_status"`
}

// RepositoriesListDataSourceModel maps the data.sreagent_repositories list data source schema.
type RepositoriesListDataSourceModel struct {
	Repositories types.List `tfsdk:"repositories"`
}

func repositoryDataSourceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":                  types.StringType,
		"url":                   types.StringType,
		"description":           types.StringType,
		"type":                  types.StringType,
		"branch":                types.StringType,
		"sparse_checkout_paths": types.SetType{ElemType: types.StringType},
		"auto_register_skills":  types.BoolType,
		"clone_status":          types.StringType,
		"local_path":            types.StringType,
		"latest_commit":         types.StringType,
		"last_successful_sync":  types.StringType,
		"scan_status":           types.StringType,
	}
}

func repositoryDataSourceObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: repositoryDataSourceAttrTypes()}
}

// toAPIProperties converts a Terraform resource plan into a data-plane RepositoryProperties payload.
// Description and branch use ClearableStringPtr and sparseCheckoutPaths is always a non-nil slice
// because the live data plane preserves prior values when those fields are omitted on PUT.
func toAPIProperties(ctx context.Context, plan RepositoryResourceModel) (client.RepositoryProperties, diag.Diagnostics) {
	var diags diag.Diagnostics

	sparsePaths, d := tfconv.StringSetToSorted(ctx, plan.SparseCheckoutPaths)
	diags.Append(d...)
	if diags.HasError() {
		return client.RepositoryProperties{}, diags
	}

	return client.RepositoryProperties{
		URL:                 plan.URL.ValueString(),
		Description:         tfconv.ClearableStringPtr(plan.Description),
		Branch:              tfconv.ClearableStringPtr(plan.Branch),
		SparseCheckoutPaths: sparsePaths,
		AutoRegisterSkills:  tfconv.OptionalBoolPtr(plan.AutoRegisterSkills),
	}, diags
}

// fromAPIEnvelope maps a data-plane RepositoryEnvelope into Terraform resource state while
// preserving null-vs-empty collection normalization and name casing from prior state.
func fromAPIEnvelope(ctx context.Context, env *client.RepositoryEnvelope, prior RepositoryResourceModel) (RepositoryResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	sparsePaths, d := tfconv.StringSetFromAPI(ctx, env.Properties.SparseCheckoutPaths, prior.SparseCheckoutPaths)
	diags.Append(d...)

	autoRegister := types.BoolValue(false)
	if env.Properties.AutoRegisterSkills != nil {
		autoRegister = types.BoolValue(*env.Properties.AutoRegisterSkills)
	}

	return RepositoryResourceModel{
		Name:                tfconv.PreserveCaseName(env.Name, prior.Name),
		URL:                 types.StringValue(env.Properties.URL),
		Description:         tfconv.NormalizeOptionalString(env.Properties.Description),
		Type:                tfconv.NormalizeStringValue(env.Properties.Type),
		Branch:              tfconv.NormalizeOptionalString(env.Properties.Branch),
		SparseCheckoutPaths: sparsePaths,
		AutoRegisterSkills:  autoRegister,
	}, diags
}

func mapEnvelopeToDataSourceModel(ctx context.Context, env *client.RepositoryEnvelope) (RepositoryDataSourceModel, diag.Diagnostics) {
	emptySet := types.SetValueMust(types.StringType, []attr.Value{})
	base, diags := fromAPIEnvelope(ctx, env, RepositoryResourceModel{SparseCheckoutPaths: emptySet})
	return RepositoryDataSourceModel{
		Name:                base.Name,
		URL:                 base.URL,
		Description:         base.Description,
		Type:                base.Type,
		Branch:              base.Branch,
		SparseCheckoutPaths: base.SparseCheckoutPaths,
		AutoRegisterSkills:  base.AutoRegisterSkills,
		CloneStatus:         tfconv.NormalizeStringValue(env.Properties.CloneStatus),
		LocalPath:           tfconv.NormalizeOptionalString(env.Properties.LocalPath),
		LatestCommit:        tfconv.NormalizeOptionalString(env.Properties.LatestCommit),
		LastSuccessfulSync:  tfconv.NormalizeOptionalString(env.Properties.LastSuccessfulSync),
		ScanStatus:          tfconv.NormalizeStringValue(env.Properties.ScanStatus),
	}, diags
}
