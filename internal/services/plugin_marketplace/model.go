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

// PluginMarketplaceResourceModel maps the sreagent_plugin_marketplace resource schema.
type PluginMarketplaceResourceModel struct {
	Name        types.String `tfsdk:"name"`
	SourceType  types.String `tfsdk:"source_type"`
	SourceURL   types.String `tfsdk:"source_url"`
	Description types.String `tfsdk:"description"`
	Owner       types.Object `tfsdk:"owner"`
}

// PluginMarketplaceDataSourceModel maps both data.sreagent_plugin_marketplace and items in
// data.sreagent_plugin_marketplaces.plugin_marketplaces.
type PluginMarketplaceDataSourceModel struct {
	Name                   types.String `tfsdk:"name"`
	SourceType             types.String `tfsdk:"source_type"`
	SourceURL              types.String `tfsdk:"source_url"`
	Description            types.String `tfsdk:"description"`
	Owner                  types.Object `tfsdk:"owner"`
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

func pluginMarketplaceDataSourceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":                    types.StringType,
		"source_type":             types.StringType,
		"source_url":              types.StringType,
		"description":             types.StringType,
		"owner":                   types.ObjectType{AttrTypes: pluginMarketplaceOwnerAttrTypes()},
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
func toAPIProperties(ctx context.Context, plan PluginMarketplaceResourceModel) (client.PluginMarketplaceProperties, diag.Diagnostics) {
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

// fromAPIEnvelope maps a data-plane PluginMarketplaceEnvelope into Terraform resource state while
// preserving name casing from prior state and normalizing empty server owner objects to null.
func fromAPIEnvelope(ctx context.Context, env *client.PluginMarketplaceEnvelope, prior PluginMarketplaceResourceModel) (PluginMarketplaceResourceModel, diag.Diagnostics) {
	ownerObj, diags := ownerFromAPI(ctx, env.Properties.Owner)

	return PluginMarketplaceResourceModel{
		Name:        tfconv.PreserveCaseName(env.Name, prior.Name),
		SourceType:  tfconv.NormalizeStringValue(env.Properties.SourceType),
		SourceURL:   tfconv.NormalizeStringValue(env.Properties.SourceURL),
		Description: tfconv.NormalizeOptionalString(env.Properties.Description),
		Owner:       ownerObj,
	}, diags
}

func mapEnvelopeToDataSourceModel(ctx context.Context, env *client.PluginMarketplaceEnvelope) (PluginMarketplaceDataSourceModel, diag.Diagnostics) {
	base, diags := fromAPIEnvelope(ctx, env, PluginMarketplaceResourceModel{})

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
		CloneStatus:            tfconv.NormalizeStringValue(env.Properties.CloneStatus),
		CloneOperationID:       tfconv.NormalizeStringValue(env.Properties.CloneOperationID),
		AuthenticationMode:     authMode,
		AuthenticationProvider: authProvider,
		AuthenticationHealthy:  authHealthy,
	}, diags
}
