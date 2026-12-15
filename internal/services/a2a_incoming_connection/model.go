// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package a2a_incoming_connection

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

// A2AIncomingConnectionResourceModel maps the sreagent_a2a_incoming_connection resource schema.
type A2AIncomingConnectionResourceModel struct {
	Name                     types.String `tfsdk:"name"`
	TenantID                 types.String `tfsdk:"tenant_id"`
	ObjectID                 types.String `tfsdk:"object_id"`
	Handler                  types.String `tfsdk:"handler"`
	CallerDisplayName        types.String `tfsdk:"caller_display_name"`
	Enabled                  types.Bool   `tfsdk:"enabled"`
	ManagedIdentityReference types.Object `tfsdk:"managed_identity_reference"`
}

// A2AIncomingConnectionDataSourceModel maps data.sreagent_a2a_incoming_connection and list items.
type A2AIncomingConnectionDataSourceModel struct {
	Name                     types.String `tfsdk:"name"`
	TenantID                 types.String `tfsdk:"tenant_id"`
	ObjectID                 types.String `tfsdk:"object_id"`
	Handler                  types.String `tfsdk:"handler"`
	CallerDisplayName        types.String `tfsdk:"caller_display_name"`
	Enabled                  types.Bool   `tfsdk:"enabled"`
	ManagedIdentityReference types.Object `tfsdk:"managed_identity_reference"`
}

// A2AIncomingConnectionsListDataSourceModel maps data.sreagent_a2a_incoming_connections.
type A2AIncomingConnectionsListDataSourceModel struct {
	A2AIncomingConnections types.List `tfsdk:"a2a_incoming_connections"`
}

// ManagedIdentityReferenceModel maps the nested managed_identity_reference object.
type ManagedIdentityReferenceModel struct {
	Type       types.String `tfsdk:"type"`
	ResourceID types.String `tfsdk:"resource_id"`
}

func managedIdentityReferenceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"type":        types.StringType,
		"resource_id": types.StringType,
	}
}

func a2aIncomingConnectionDataSourceObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"name":                       types.StringType,
			"tenant_id":                  types.StringType,
			"object_id":                  types.StringType,
			"handler":                    types.StringType,
			"caller_display_name":        types.StringType,
			"enabled":                    types.BoolType,
			"managed_identity_reference": types.ObjectType{AttrTypes: managedIdentityReferenceAttrTypes()},
		},
	}
}

func toAPIProperties(ctx context.Context, model A2AIncomingConnectionResourceModel) (string, client.A2AIncomingConnectionProperties, diag.Diagnostics) {
	var diags diag.Diagnostics

	tenantID := strings.ToLower(strings.TrimSpace(model.TenantID.ValueString()))
	objectID := strings.ToLower(strings.TrimSpace(model.ObjectID.ValueString()))
	callerKey := client.A2ACallerKey(tenantID, objectID)

	handler := defaultA2AHandler
	if !model.Handler.IsNull() && !model.Handler.IsUnknown() && strings.TrimSpace(model.Handler.ValueString()) != "" {
		handler = model.Handler.ValueString()
	}

	enabled := true
	if !model.Enabled.IsNull() && !model.Enabled.IsUnknown() {
		enabled = model.Enabled.ValueBool()
	}

	var miRef *client.A2AManagedIdentityReference
	if !model.ManagedIdentityReference.IsNull() && !model.ManagedIdentityReference.IsUnknown() {
		var miModel ManagedIdentityReferenceModel
		diags.Append(model.ManagedIdentityReference.As(ctx, &miModel, basetypes.ObjectAsOptions{})...)
		if diags.HasError() {
			return "", client.A2AIncomingConnectionProperties{}, diags
		}
		miRef = &client.A2AManagedIdentityReference{
			Type:       miModel.Type.ValueString(),
			ResourceID: miModel.ResourceID.ValueString(),
		}
	}

	props := client.A2AIncomingConnectionProperties{
		Caller: client.A2ACaller{
			TenantID:                 tenantID,
			ObjectID:                 objectID,
			ManagedIdentityReference: miRef,
		},
		Handler:           handler,
		CallerDisplayName: tfconv.OptionalStringPtr(model.CallerDisplayName),
		Enabled:           enabled,
	}

	return callerKey, props, diags
}

func fromAPIEnvelope(ctx context.Context, env *client.A2AIncomingConnectionEnvelope) (A2AIncomingConnectionResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	tenantID := strings.ToLower(strings.TrimSpace(env.Properties.Caller.TenantID))
	objectID := strings.ToLower(strings.TrimSpace(env.Properties.Caller.ObjectID))
	name := strings.TrimSpace(env.Name)
	if name == "" && tenantID != "" && objectID != "" {
		name = client.A2ACallerKey(tenantID, objectID)
	}

	handler := env.Properties.Handler
	if strings.TrimSpace(handler) == "" {
		handler = defaultA2AHandler
	}

	miObj := types.ObjectNull(managedIdentityReferenceAttrTypes())
	if env.Properties.Caller.ManagedIdentityReference != nil {
		var d diag.Diagnostics
		miObj, d = types.ObjectValueFrom(ctx, managedIdentityReferenceAttrTypes(), ManagedIdentityReferenceModel{
			Type:       types.StringValue(env.Properties.Caller.ManagedIdentityReference.Type),
			ResourceID: types.StringValue(env.Properties.Caller.ManagedIdentityReference.ResourceID),
		})
		diags.Append(d...)
	}

	var displayName types.String
	if env.Properties.CallerDisplayName != nil {
		displayName = tfconv.NormalizeStringValue(*env.Properties.CallerDisplayName)
	} else {
		displayName = types.StringNull()
	}

	return A2AIncomingConnectionResourceModel{
		Name:                     types.StringValue(name),
		TenantID:                 types.StringValue(tenantID),
		ObjectID:                 types.StringValue(objectID),
		Handler:                  types.StringValue(handler),
		CallerDisplayName:        displayName,
		Enabled:                  types.BoolValue(env.Properties.Enabled),
		ManagedIdentityReference: miObj,
	}, diags
}

func mapToDataSourceModel(ctx context.Context, env *client.A2AIncomingConnectionEnvelope) (A2AIncomingConnectionDataSourceModel, diag.Diagnostics) {
	mapped, diags := fromAPIEnvelope(ctx, env)
	return A2AIncomingConnectionDataSourceModel(mapped), diags
}
