// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package a2a_outgoing_connection

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
)

// A2AOutgoingConnectionResourceModel maps the sreagent_a2a_outgoing_connection resource schema.
type A2AOutgoingConnectionResourceModel struct {
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	AgentCardURL    types.String `tfsdk:"agent_card_url"`
	Enabled         types.Bool   `tfsdk:"enabled"`
	ManagedIdentity types.Object `tfsdk:"managed_identity"`
}

// A2AOutgoingConnectionDataSourceModel maps data.sreagent_a2a_outgoing_connection and list items.
type A2AOutgoingConnectionDataSourceModel struct {
	Name            types.String `tfsdk:"name"`
	Description     types.String `tfsdk:"description"`
	AgentCardURL    types.String `tfsdk:"agent_card_url"`
	Enabled         types.Bool   `tfsdk:"enabled"`
	ManagedIdentity types.Object `tfsdk:"managed_identity"`
}

// A2AOutgoingConnectionsListDataSourceModel maps data.sreagent_a2a_outgoing_connections.
type A2AOutgoingConnectionsListDataSourceModel struct {
	A2AOutgoingConnections types.List `tfsdk:"a2a_outgoing_connections"`
}

// ManagedIdentitySelectorModel maps the nested managed_identity object.
type ManagedIdentitySelectorModel struct {
	Type  types.String `tfsdk:"type"`
	Value types.String `tfsdk:"value"`
}

func managedIdentityAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"type":  types.StringType,
		"value": types.StringType,
	}
}

func a2aOutgoingConnectionDataSourceObjectType() types.ObjectType {
	return types.ObjectType{
		AttrTypes: map[string]attr.Type{
			"name":             types.StringType,
			"description":      types.StringType,
			"agent_card_url":   types.StringType,
			"enabled":          types.BoolType,
			"managed_identity": types.ObjectType{AttrTypes: managedIdentityAttrTypes()},
		},
	}
}

func toAPIProperties(ctx context.Context, model A2AOutgoingConnectionResourceModel) (client.A2AOutgoingConnectionProperties, diag.Diagnostics) {
	var diags diag.Diagnostics

	enabled := true
	if !model.Enabled.IsNull() && !model.Enabled.IsUnknown() {
		enabled = model.Enabled.ValueBool()
	}

	var identity *client.A2AManagedIdentitySelector
	if !model.ManagedIdentity.IsNull() && !model.ManagedIdentity.IsUnknown() {
		var miModel ManagedIdentitySelectorModel
		diags.Append(model.ManagedIdentity.As(ctx, &miModel, basetypes.ObjectAsOptions{})...)
		if diags.HasError() {
			return client.A2AOutgoingConnectionProperties{}, diags
		}
		identity = &client.A2AManagedIdentitySelector{
			Type:  miModel.Type.ValueString(),
			Value: miModel.Value.ValueString(),
		}
	}

	return client.A2AOutgoingConnectionProperties{
		Name:         model.Name.ValueString(),
		Description:  model.Description.ValueString(),
		AgentCardURL: model.AgentCardURL.ValueString(),
		Enabled:      enabled,
		Authentication: &client.A2AOutgoingConnectionAuthentication{
			Kind:     client.A2AOutgoingAuthKindManagedIdentity,
			Identity: identity,
		},
	}, diags
}

func fromAPIEnvelope(ctx context.Context, env *client.A2AOutgoingConnectionEnvelope) (A2AOutgoingConnectionResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics

	name := strings.TrimSpace(env.Name)
	if name == "" {
		name = strings.TrimSpace(env.Properties.Name)
	}

	miObj := types.ObjectNull(managedIdentityAttrTypes())
	if env.Properties.Authentication != nil && env.Properties.Authentication.Identity != nil {
		var d diag.Diagnostics
		miObj, d = types.ObjectValueFrom(ctx, managedIdentityAttrTypes(), ManagedIdentitySelectorModel{
			Type:  types.StringValue(env.Properties.Authentication.Identity.Type),
			Value: types.StringValue(env.Properties.Authentication.Identity.Value),
		})
		diags.Append(d...)
	}

	return A2AOutgoingConnectionResourceModel{
		Name:            types.StringValue(name),
		Description:     types.StringValue(env.Properties.Description),
		AgentCardURL:    types.StringValue(env.Properties.AgentCardURL),
		Enabled:         types.BoolValue(env.Properties.Enabled),
		ManagedIdentity: miObj,
	}, diags
}

func mapToDataSourceModel(ctx context.Context, env *client.A2AOutgoingConnectionEnvelope) (A2AOutgoingConnectionDataSourceModel, diag.Diagnostics) {
	mapped, diags := fromAPIEnvelope(ctx, env)
	return A2AOutgoingConnectionDataSourceModel(mapped), diags
}
