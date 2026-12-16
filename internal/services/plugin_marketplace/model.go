// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package plugin_marketplace

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// PluginMarketplaceOwnerModel maps the nested owner object attribute.
type PluginMarketplaceOwnerModel struct {
	Name  types.String `tfsdk:"name"`
	Email types.String `tfsdk:"email"`
}

// PluginMarketplaceCredentialsModel maps the nested credentials object attribute on the resource.
type PluginMarketplaceCredentialsModel struct {
	AuthMethod   types.String `tfsdk:"auth_method"`
	PatWo        types.String `tfsdk:"pat_wo"`
	PatWoVersion types.Int64  `tfsdk:"pat_wo_version"`
}

// PluginMarketplaceCredentialsDataSourceModel maps the read-only credentials object on data sources.
// Write-only attributes (pat_wo, pat_wo_version) are never exposed on data sources.
type PluginMarketplaceCredentialsDataSourceModel struct {
	AuthMethod types.String `tfsdk:"auth_method"`
}

// PluginMarketplaceResourceModel maps the sreagent_plugin_marketplace resource schema.
type PluginMarketplaceResourceModel struct {
	Name        types.String `tfsdk:"name"`
	SourceType  types.String `tfsdk:"source_type"`
	SourceURL   types.String `tfsdk:"source_url"`
	Description types.String `tfsdk:"description"`
	Owner       types.Object `tfsdk:"owner"`
	Credentials types.Object `tfsdk:"credentials"`
}

// PluginMarketplaceDataSourceModel maps both data.sreagent_plugin_marketplace and items in
// data.sreagent_plugin_marketplaces.plugin_marketplaces.
type PluginMarketplaceDataSourceModel struct {
	Name                   types.String `tfsdk:"name"`
	SourceType             types.String `tfsdk:"source_type"`
	SourceURL              types.String `tfsdk:"source_url"`
	Description            types.String `tfsdk:"description"`
	Owner                  types.Object `tfsdk:"owner"`
	Credentials            types.Object `tfsdk:"credentials"`
	CloneStatus            types.String `tfsdk:"clone_status"`
	CloneOperationID       types.String `tfsdk:"clone_operation_id"`
	AuthenticationMode     types.String `tfsdk:"authentication_mode"`
	AuthenticationProvider types.String `tfsdk:"authentication_provider"`
	AuthenticationHealthy  types.Bool   `tfsdk:"authentication_healthy"`
}

// PluginMarketplacesListDataSourceModel maps the data.sreagent_plugin_marketplaces list data source schema.
type PluginMarketplacesListDataSourceModel struct {
	PluginMarketplaces types.List `tfsdk:"plugin_marketplaces"`
}

func pluginMarketplaceOwnerAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":  types.StringType,
		"email": types.StringType,
	}
}

func pluginMarketplaceCredentialsAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"auth_method":    types.StringType,
		"pat_wo":         types.StringType,
		"pat_wo_version": types.Int64Type,
	}
}

func pluginMarketplaceCredentialsDataSourceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"auth_method": types.StringType,
	}
}

func pluginMarketplaceDataSourceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":                    types.StringType,
		"source_type":             types.StringType,
		"source_url":              types.StringType,
		"description":             types.StringType,
		"owner":                   types.ObjectType{AttrTypes: pluginMarketplaceOwnerAttrTypes()},
		"credentials":             types.ObjectType{AttrTypes: pluginMarketplaceCredentialsDataSourceAttrTypes()},
		"clone_status":            types.StringType,
		"clone_operation_id":      types.StringType,
		"authentication_mode":     types.StringType,
		"authentication_provider": types.StringType,
		"authentication_healthy":  types.BoolType,
	}
}

func pluginMarketplaceDataSourceObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: pluginMarketplaceDataSourceAttrTypes()}
}

// toAPIProperties converts a Terraform resource plan into a data-plane PluginMarketplaceProperties payload.
// Description and owner send explicit empty strings when cleared because the live server preserves
// prior values when description or owner are omitted or sent as null on PUT.
func toAPIProperties(ctx context.Context, plan PluginMarketplaceResourceModel, creds *client.PluginMarketplaceCredentials) (client.PluginMarketplaceProperties, diag.Diagnostics) {
	var diags diag.Diagnostics

	empty := ""
	owner := &client.PluginMarketplaceOwner{
		Name:  "",
		Email: &empty,
	}
	if !plan.Owner.IsNull() && !plan.Owner.IsUnknown() {
		var ownerModel PluginMarketplaceOwnerModel
		diags.Append(plan.Owner.As(ctx, &ownerModel, basetypes.ObjectAsOptions{})...)
		if diags.HasError() {
			return client.PluginMarketplaceProperties{}, diags
		}
		owner = &client.PluginMarketplaceOwner{
			Name:  ownerModel.Name.ValueString(),
			Email: tfconv.ClearableStringPtr(ownerModel.Email),
		}
	}

	return client.PluginMarketplaceProperties{
		SourceType:  plan.SourceType.ValueString(),
		SourceURL:   plan.SourceURL.ValueString(),
		Description: tfconv.ClearableStringPtr(plan.Description),
		Owner:       owner,
		Credentials: creds,
	}, diags
}

func ownerFromAPI(ctx context.Context, owner *client.PluginMarketplaceOwner) (types.Object, diag.Diagnostics) {
	if owner == nil {
		return types.ObjectNull(pluginMarketplaceOwnerAttrTypes()), nil
	}

	nameVal := types.StringNull()
	if strings.TrimSpace(owner.Name) != "" {
		nameVal = types.StringValue(owner.Name)
	}
	emailVal := tfconv.NormalizeOptionalString(owner.Email)
	if nameVal.IsNull() && emailVal.IsNull() {
		return types.ObjectNull(pluginMarketplaceOwnerAttrTypes()), nil
	}

	return types.ObjectValueFrom(ctx, pluginMarketplaceOwnerAttrTypes(), PluginMarketplaceOwnerModel{
		Name:  nameVal,
		Email: emailVal,
	})
}

func credentialsFromAPI(ctx context.Context, apiCreds *client.PluginMarketplaceCredentials, prior types.Object) (types.Object, diag.Diagnostics) {
	if apiCreds == nil || strings.TrimSpace(apiCreds.AuthMethod) == "" {
		return types.ObjectNull(pluginMarketplaceCredentialsAttrTypes()), nil
	}

	if prior.IsNull() {
		// When credentials are omitted in prior state (for example after import, after clearing
		// credentials by removing the block, or when a PAT was configured out of band), keep
		// credentials null so omitting credentials in HCL preserves out-of-band credentials
		// instead of planning a removal that sends host-default and wipes the stored PAT.
		return types.ObjectNull(pluginMarketplaceCredentialsAttrTypes()), nil
	}

	method := apiCreds.AuthMethod
	patVersion := types.Int64Null()
	if method == "pat" && !prior.IsUnknown() {
		var priorCreds PluginMarketplaceCredentialsModel
		if d := prior.As(ctx, &priorCreds, basetypes.ObjectAsOptions{}); !d.HasError() {
			if !priorCreds.PatWoVersion.IsNull() && !priorCreds.PatWoVersion.IsUnknown() {
				patVersion = priorCreds.PatWoVersion
			}
		}
	}

	return types.ObjectValueFrom(ctx, pluginMarketplaceCredentialsAttrTypes(), PluginMarketplaceCredentialsModel{
		AuthMethod:   types.StringValue(method),
		PatWo:        types.StringNull(),
		PatWoVersion: patVersion,
	})
}

func credentialsDataSourceFromAPI(ctx context.Context, apiCreds *client.PluginMarketplaceCredentials) (types.Object, diag.Diagnostics) {
	if apiCreds == nil || strings.TrimSpace(apiCreds.AuthMethod) == "" {
		return types.ObjectNull(pluginMarketplaceCredentialsDataSourceAttrTypes()), nil
	}
	return types.ObjectValueFrom(ctx, pluginMarketplaceCredentialsDataSourceAttrTypes(), PluginMarketplaceCredentialsDataSourceModel{
		AuthMethod: types.StringValue(apiCreds.AuthMethod),
	})
}

// fromAPIEnvelope maps a data-plane PluginMarketplaceEnvelope into Terraform resource state while
// preserving name casing from prior state, normalizing empty server owner objects to null, and
// keeping credentials.pat_wo strictly null in state.
func fromAPIEnvelope(ctx context.Context, env *client.PluginMarketplaceEnvelope, prior PluginMarketplaceResourceModel) (PluginMarketplaceResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	ownerObj, d := ownerFromAPI(ctx, env.Properties.Owner)
	diags.Append(d...)

	credsObj, d := credentialsFromAPI(ctx, env.Properties.Credentials, prior.Credentials)
	diags.Append(d...)

	return PluginMarketplaceResourceModel{
		Name:        tfconv.PreserveCaseName(env.Name, prior.Name),
		SourceType:  tfconv.NormalizeStringValue(env.Properties.SourceType),
		SourceURL:   tfconv.NormalizeStringValue(env.Properties.SourceURL),
		Description: tfconv.NormalizeOptionalString(env.Properties.Description),
		Owner:       ownerObj,
		Credentials: credsObj,
	}, diags
}

func mapEnvelopeToDataSourceModel(ctx context.Context, env *client.PluginMarketplaceEnvelope) (PluginMarketplaceDataSourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	base, d := fromAPIEnvelope(ctx, env, PluginMarketplaceResourceModel{})
	diags.Append(d...)

	credsDS, d := credentialsDataSourceFromAPI(ctx, env.Properties.Credentials)
	diags.Append(d...)

	authMode := types.StringNull()
	authProvider := types.StringNull()
	authHealthy := types.BoolNull()
	if env.Properties.Authentication != nil {
		authMode = tfconv.NormalizeStringValue(env.Properties.Authentication.Mode)
		if env.Properties.Authentication.Connection != nil {
			authProvider = tfconv.NormalizeStringValue(env.Properties.Authentication.Connection.Provider)
			if env.Properties.Authentication.Connection.IsHealthy != nil {
				authHealthy = types.BoolValue(*env.Properties.Authentication.Connection.IsHealthy)
			}
		}
	}

	return PluginMarketplaceDataSourceModel{
		Name:                   base.Name,
		SourceType:             base.SourceType,
		SourceURL:              base.SourceURL,
		Description:            base.Description,
		Owner:                  base.Owner,
		Credentials:            credsDS,
		CloneStatus:            tfconv.NormalizeStringValue(env.Properties.CloneStatus),
		CloneOperationID:       tfconv.NormalizeStringValue(env.Properties.CloneOperationID),
		AuthenticationMode:     authMode,
		AuthenticationProvider: authProvider,
		AuthenticationHealthy:  authHealthy,
	}, diags
}
