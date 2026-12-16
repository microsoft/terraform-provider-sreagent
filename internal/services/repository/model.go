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

// RepositoryFeedCredentialModel maps an element of sreagent_repository.feed_credentials.
type RepositoryFeedCredentialModel struct {
	OrgName      types.String `tfsdk:"org_name"`
	FeedURL      types.String `tfsdk:"feed_url"`
	FeedType     types.String `tfsdk:"feed_type"`
	SourceName   types.String `tfsdk:"source_name"`
	PatWo        types.String `tfsdk:"pat_wo"`
	PatWoVersion types.Int64  `tfsdk:"pat_wo_version"`
}

// RepositoryResourceModel maps the sreagent_repository resource schema.
type RepositoryResourceModel struct {
	Name                types.String `tfsdk:"name"`
	URL                 types.String `tfsdk:"url"`
	Description         types.String `tfsdk:"description"`
	Type                types.String `tfsdk:"type"`
	Branch              types.String `tfsdk:"branch"`
	SparseCheckoutPaths types.Set    `tfsdk:"sparse_checkout_paths"`
	AutoRegisterSkills  types.Bool   `tfsdk:"auto_register_skills"`
	FeedCredentials     types.List   `tfsdk:"feed_credentials"`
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

func feedCredentialAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"org_name":       types.StringType,
		"feed_url":       types.StringType,
		"feed_type":      types.StringType,
		"source_name":    types.StringType,
		"pat_wo":         types.StringType,
		"pat_wo_version": types.Int64Type,
	}
}

func feedCredentialObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: feedCredentialAttrTypes()}
}

func sanitizeFeedCredentialsForState(ctx context.Context, src types.List) (types.List, diag.Diagnostics) {
	if src.IsNull() || src.IsUnknown() {
		return types.ListNull(feedCredentialObjectType()), nil
	}
	var items []RepositoryFeedCredentialModel
	diags := src.ElementsAs(ctx, &items, false)
	if diags.HasError() {
		return types.ListNull(feedCredentialObjectType()), diags
	}
	for i := range items {
		items[i].PatWo = types.StringNull()
	}
	listVal, d := types.ListValueFrom(ctx, feedCredentialObjectType(), items)
	diags.Append(d...)
	return listVal, diags
}

// toAPIProperties converts a Terraform resource plan into a data-plane RepositoryProperties payload.
// Description and branch use ClearableStringPtr and sparseCheckoutPaths is always a non-nil slice
// because the live data plane preserves prior values when those fields are omitted on PUT.
func toAPIProperties(ctx context.Context, plan RepositoryResourceModel, feedCreds *[]client.RepositoryFeedCredential) (client.RepositoryProperties, diag.Diagnostics) {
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
		FeedCredentials:     feedCreds,
	}, diags
}

// fromAPIEnvelope maps a data-plane RepositoryEnvelope into Terraform resource state while
// preserving null-vs-empty collection normalization, name casing, and non-secret feed_credentials
// metadata from prior state (because GET /api/v2/repos/{name} always omits feedCredentials).
func fromAPIEnvelope(ctx context.Context, env *client.RepositoryEnvelope, prior RepositoryResourceModel) (RepositoryResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	sparsePaths, d := tfconv.StringSetFromAPI(ctx, env.Properties.SparseCheckoutPaths, prior.SparseCheckoutPaths)
	diags.Append(d...)

	feedCreds, d := sanitizeFeedCredentialsForState(ctx, prior.FeedCredentials)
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
		FeedCredentials:     feedCreds,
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
