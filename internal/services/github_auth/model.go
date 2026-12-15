// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package github_auth

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// GitHubAuthScopeModel maps the nested scope object attribute.
type GitHubAuthScopeModel struct {
	GitHubDomain       types.String `tfsdk:"github_domain"`
	OrganizationOrUser types.String `tfsdk:"organization_or_user"`
	RepositoryName     types.String `tfsdk:"repository_name"`
}

// GitHubAuthResourceModel maps the sreagent_github_auth resource schema.
type GitHubAuthResourceModel struct {
	Name                      types.String `tfsdk:"name"`
	AuthType                  types.String `tfsdk:"auth_type"`
	PatWo                     types.String `tfsdk:"pat_wo"`
	PatWoVersion              types.Int64  `tfsdk:"pat_wo_version"`
	ClientID                  types.String `tfsdk:"client_id"`
	PrivateKeySecretURI       types.String `tfsdk:"private_key_secret_uri"`
	KeyVaultManagedIdentityID types.String `tfsdk:"key_vault_managed_identity_id"`
	Scope                     types.Object `tfsdk:"scope"`
	ExpiresOn                 types.String `tfsdk:"expires_on"`
}

// GitHubAuthDataSourceModel maps both data.sreagent_github_auth and items in
// data.sreagent_github_auths.github_auths. Write-only attributes are never exposed on data sources.
type GitHubAuthDataSourceModel struct {
	Name                      types.String `tfsdk:"name"`
	AuthType                  types.String `tfsdk:"auth_type"`
	ClientID                  types.String `tfsdk:"client_id"`
	PrivateKeySecretURI       types.String `tfsdk:"private_key_secret_uri"`
	KeyVaultManagedIdentityID types.String `tfsdk:"key_vault_managed_identity_id"`
	Scope                     types.Object `tfsdk:"scope"`
	ExpiresOn                 types.String `tfsdk:"expires_on"`
	IsHealthy                 types.Bool   `tfsdk:"is_healthy"`
	LastError                 types.String `tfsdk:"last_error"`
	LastCheckedAt             types.String `tfsdk:"last_checked_at"`
}

// GitHubAuthsListDataSourceModel maps the data.sreagent_github_auths list data source schema.
type GitHubAuthsListDataSourceModel struct {
	GitHubAuths types.List `tfsdk:"github_auths"`
}

func githubAuthScopeAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"github_domain":        types.StringType,
		"organization_or_user": types.StringType,
		"repository_name":      types.StringType,
	}
}

func githubAuthDataSourceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":                          types.StringType,
		"auth_type":                     types.StringType,
		"client_id":                     types.StringType,
		"private_key_secret_uri":        types.StringType,
		"key_vault_managed_identity_id": types.StringType,
		"scope":                         types.ObjectType{AttrTypes: githubAuthScopeAttrTypes()},
		"expires_on":                    types.StringType,
		"is_healthy":                    types.BoolType,
		"last_error":                    types.StringType,
		"last_checked_at":               types.StringType,
	}
}

func githubAuthDataSourceObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: githubAuthDataSourceAttrTypes()}
}

// toAPIProperties converts a Terraform resource plan and write-only config secret into a
// data-plane GitHubAuthProperties payload. patWo must come from req.Config, never req.Plan or req.State.
func toAPIProperties(ctx context.Context, plan GitHubAuthResourceModel, patWo string) (client.GitHubAuthProperties, diag.Diagnostics) {
	var diags diag.Diagnostics

	var scope *client.GitHubAuthScope
	if !plan.Scope.IsNull() && !plan.Scope.IsUnknown() {
		var scopeModel GitHubAuthScopeModel
		diags.Append(plan.Scope.As(ctx, &scopeModel, basetypes.ObjectAsOptions{})...)
		if diags.HasError() {
			return client.GitHubAuthProperties{}, diags
		}
		scope = &client.GitHubAuthScope{
			GitHubDomain:       scopeModel.GitHubDomain.ValueString(),
			OrganizationOrUser: tfconv.OptionalStringPtr(scopeModel.OrganizationOrUser),
			RepositoryName:     tfconv.OptionalStringPtr(scopeModel.RepositoryName),
		}
	} else {
		domain, owner, repo := decodeScopeFromName(plan.Name.ValueString())
		scope = &client.GitHubAuthScope{
			GitHubDomain:       domain,
			OrganizationOrUser: owner,
			RepositoryName:     repo,
		}
	}

	props := client.GitHubAuthProperties{
		AuthType: plan.AuthType.ValueString(),
		Scope:    scope,
	}

	switch plan.AuthType.ValueString() {
	case "Pat":
		props.PAT = patWo
	case "GitHubApp":
		props.ClientID = tfconv.OptionalStringPtr(plan.ClientID)
		props.PrivateKeySecretURI = tfconv.OptionalStringPtr(plan.PrivateKeySecretURI)
		props.KeyVaultManagedIdentityID = tfconv.OptionalStringPtr(plan.KeyVaultManagedIdentityID)
	}

	return props, diags
}

func scopeFromAPI(ctx context.Context, apiScope *client.GitHubAuthScope, fallbackName string) (types.Object, diag.Diagnostics) {
	if apiScope == nil {
		domain, owner, repo := decodeScopeFromName(fallbackName)
		apiScope = &client.GitHubAuthScope{
			GitHubDomain:       domain,
			OrganizationOrUser: owner,
			RepositoryName:     repo,
		}
	}
	return types.ObjectValueFrom(ctx, githubAuthScopeAttrTypes(), GitHubAuthScopeModel{
		GitHubDomain:       tfconv.NormalizeStringValue(apiScope.GitHubDomain),
		OrganizationOrUser: tfconv.NormalizeOptionalString(apiScope.OrganizationOrUser),
		RepositoryName:     tfconv.NormalizeOptionalString(apiScope.RepositoryName),
	})
}

// fromAPIEnvelope maps a data-plane GitHubAuthEnvelope into Terraform resource state.
// PatWo is always set to types.StringNull() so secrets are never persisted in state.
func fromAPIEnvelope(ctx context.Context, env *client.GitHubAuthEnvelope, prior GitHubAuthResourceModel) (GitHubAuthResourceModel, diag.Diagnostics) {
	scopeObj, diags := scopeFromAPI(ctx, env.Properties.Scope, env.Name)

	patVersion := types.Int64Null()
	if env.Properties.AuthType == "Pat" && !prior.PatWoVersion.IsNull() && !prior.PatWoVersion.IsUnknown() {
		patVersion = prior.PatWoVersion
	}

	return GitHubAuthResourceModel{
		Name:                      tfconv.PreserveCaseName(env.Name, prior.Name),
		AuthType:                  tfconv.NormalizeStringValue(env.Properties.AuthType),
		PatWo:                     types.StringNull(),
		PatWoVersion:              patVersion,
		ClientID:                  tfconv.NormalizeOptionalString(env.Properties.ClientID),
		PrivateKeySecretURI:       tfconv.NormalizeOptionalString(env.Properties.PrivateKeySecretURI),
		KeyVaultManagedIdentityID: tfconv.NormalizeOptionalString(env.Properties.KeyVaultManagedIdentityID),
		Scope:                     scopeObj,
		ExpiresOn:                 tfconv.NormalizeOptionalString(env.Properties.ExpiresOn),
	}, diags
}

func mapEnvelopeToDataSourceModel(ctx context.Context, env *client.GitHubAuthEnvelope) (GitHubAuthDataSourceModel, diag.Diagnostics) {
	scopeObj, diags := scopeFromAPI(ctx, env.Properties.Scope, env.Name)

	isHealthy := types.BoolNull()
	if env.Properties.IsHealthy != nil {
		isHealthy = types.BoolValue(*env.Properties.IsHealthy)
	}

	return GitHubAuthDataSourceModel{
		Name:                      types.StringValue(env.Name),
		AuthType:                  tfconv.NormalizeStringValue(env.Properties.AuthType),
		ClientID:                  tfconv.NormalizeOptionalString(env.Properties.ClientID),
		PrivateKeySecretURI:       tfconv.NormalizeOptionalString(env.Properties.PrivateKeySecretURI),
		KeyVaultManagedIdentityID: tfconv.NormalizeOptionalString(env.Properties.KeyVaultManagedIdentityID),
		Scope:                     scopeObj,
		ExpiresOn:                 tfconv.NormalizeOptionalString(env.Properties.ExpiresOn),
		IsHealthy:                 isHealthy,
		LastError:                 tfconv.NormalizeOptionalString(env.Properties.LastError),
		LastCheckedAt:             tfconv.NormalizeOptionalString(env.Properties.LastCheckedAt),
	}, diags
}
