// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package repository

import (
	"context"
	"net/url"
	"strings"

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

// RepositoryDataSourceModel maps data.sreagent_repository.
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
	ErrorMessage        types.String `tfsdk:"error_message"`
	ScanPullRequestURL  types.String `tfsdk:"scan_pull_request_url"`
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

// The service lowercases the host and removes the Azure DevOps organization prefix.
// Compare the escaped path exactly so a change of repository still shows up as drift.
func repositoryURLFromAPI(stored string, prior types.String) types.String {
	if prior.IsNull() || prior.IsUnknown() || prior.ValueString() == stored {
		return types.StringValue(stored)
	}
	u, err := url.Parse(prior.ValueString())
	if err != nil || u.Scheme != "https" || (u.User != nil && !isAllowedAzureDevOpsOrgUserinfo(u)) {
		return types.StringValue(stored)
	}
	u.User = nil
	u.Host = strings.TrimSuffix(strings.ToLower(u.Host), ":443")
	if u.String() == stored {
		return prior
	}
	return types.StringValue(stored)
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
		URL:                 repositoryURLFromAPI(env.Properties.URL, prior.URL),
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
		ErrorMessage:        tfconv.NormalizeOptionalString(env.Properties.ErrorMessage),
		ScanPullRequestURL:  tfconv.NormalizeOptionalString(env.Properties.ScanPullRequestURL),
	}, diags
}
