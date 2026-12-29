// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package mcp_server

import (
	"context"
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

const (
	transportHTTP  = "http"
	transportStdio = "stdio"

	identitySystem = "system"

	authNone          = "None"
	authBearerToken   = "BearerToken"
	authCustomHeaders = "CustomHeaders"
	authAzureARM      = "AzureARM"
	authSpecOAuth     = "SpecOAuth"
	authStaticOAuth   = "StaticOAuth"
)

var authTypes = []string{authNone, authBearerToken, authCustomHeaders, authAzureARM, authSpecOAuth, authStaticOAuth}

// MCPServerResourceModel maps the sreagent_mcp_server resource schema.
type MCPServerResourceModel struct {
	Name                    types.String `tfsdk:"name"`
	Transport               types.String `tfsdk:"transport"`
	Endpoint                types.String `tfsdk:"endpoint"`
	Command                 types.String `tfsdk:"command"`
	Args                    types.List   `tfsdk:"args"`
	Env                     types.Map    `tfsdk:"env"`
	EnvWo                   types.Map    `tfsdk:"env_wo"`
	AuthType                types.String `tfsdk:"auth_type"`
	BearerTokenWo           types.String `tfsdk:"bearer_token_wo"`
	Identity                types.String `tfsdk:"identity"`
	TokenScope              types.String `tfsdk:"token_scope"`
	Scopes                  types.Set    `tfsdk:"scopes"`
	DCRClientName           types.String `tfsdk:"dcr_client_name"`
	OAuthClientID           types.String `tfsdk:"oauth_client_id"`
	OAuthClientSecretWo     types.String `tfsdk:"oauth_client_secret_wo"`
	HeadersWo               types.Map    `tfsdk:"headers_wo"`
	HeaderNames             types.Set    `tfsdk:"header_names"`
	CredentialsWoVersion    types.Int64  `tfsdk:"credentials_wo_version"`
	RequireApprovalTools    types.Set    `tfsdk:"require_approval_tools"`
	ToolsVisibleToMetaAgent types.Set    `tfsdk:"tools_visible_to_meta_agent"`
}

// MCPServerDataSourceModel maps data.sreagent_mcp_server. It has only the settings that the server returns.
type MCPServerDataSourceModel struct {
	Name                    types.String `tfsdk:"name"`
	Transport               types.String `tfsdk:"transport"`
	AuthType                types.String `tfsdk:"auth_type"`
	Identity                types.String `tfsdk:"identity"`
	Scopes                  types.Set    `tfsdk:"scopes"`
	HeaderNames             types.Set    `tfsdk:"header_names"`
	RequireApprovalTools    types.Set    `tfsdk:"require_approval_tools"`
	ToolsVisibleToMetaAgent types.Set    `tfsdk:"tools_visible_to_meta_agent"`
}

type propertyBuilder struct {
	values map[string]json.RawMessage
	diags  diag.Diagnostics
}

func (b *propertyBuilder) set(key string, value any) {
	raw, err := json.Marshal(value)
	if err != nil {
		b.diags.AddError("Unable to Encode MCP Server Setting", "Setting "+key+": "+err.Error())
		return
	}
	b.values[key] = raw
}

func (b *propertyBuilder) setString(key string, value types.String) {
	if s := tfconv.OptionalStringPtr(value); s != nil {
		b.set(key, *s)
	}
}

func (b *propertyBuilder) stringMap(ctx context.Context, value types.Map) map[string]string {
	out := map[string]string{}
	if !value.IsNull() && !value.IsUnknown() {
		b.diags.Append(value.ElementsAs(ctx, &out, false)...)
	}
	return out
}

func (b *propertyBuilder) stringSet(ctx context.Context, value types.Set) []string {
	out, diags := tfconv.StringSetToSorted(ctx, value)
	b.diags.Append(diags...)
	return out
}

// toAPIProperties builds the connector properties. Write-only values must come from config, because they are
// null in the plan.
func toAPIProperties(ctx context.Context, plan, config MCPServerResourceModel) (client.MCPServerProperties, diag.Diagnostics) {
	b := &propertyBuilder{values: map[string]json.RawMessage{}}

	b.setString("type", plan.Transport)
	if plan.Transport.ValueString() == transportStdio {
		b.setString("command", plan.Command)
		if !plan.Args.IsNull() {
			var args []string
			b.diags.Append(plan.Args.ElementsAs(ctx, &args, false)...)
			b.set("args", args)
		}
		env := b.stringMap(ctx, plan.Env)
		maps.Copy(env, b.stringMap(ctx, config.EnvWo))
		if len(env) > 0 {
			b.set("envs", env)
		}
	} else {
		b.setString("endpoint", plan.Endpoint)
		b.setString("authType", plan.AuthType)
		b.setString("bearerToken", config.BearerTokenWo)
		b.setString("armScope", plan.TokenScope)
		b.setString("dcrClientName", plan.DCRClientName)
		b.setString("oauthClientId", plan.OAuthClientID)
		b.setString("oauthClientSecret", config.OAuthClientSecretWo)
		if scopes := b.stringSet(ctx, plan.Scopes); len(scopes) > 0 {
			b.set("scopes", scopes)
		}
		for name, value := range b.stringMap(ctx, config.HeadersWo) {
			b.set(name, value)
		}
	}
	if tools := b.stringSet(ctx, plan.RequireApprovalTools); len(tools) > 0 {
		b.set("requireApprovalTools", tools)
	}
	visible := b.stringSet(ctx, plan.ToolsVisibleToMetaAgent)
	if visible == nil {
		visible = []string{}
	}
	b.set("toolsVisibleToMetaAgent", visible)

	return client.MCPServerProperties{
		Identity:           plan.Identity.ValueString(),
		ExtendedProperties: b.values,
	}, b.diags
}

func transportFromAPI(props client.MCPServerProperties) string {
	if props.Has("command") {
		return transportStdio
	}
	return transportHTTP
}

func authTypeFromAPI(props client.MCPServerProperties) types.String {
	raw := props.StringValue("authType")
	switch {
	case raw == "" && transportFromAPI(props) == transportStdio:
		return types.StringValue(authNone)
	case raw == "":
		return types.StringNull()
	case strings.EqualFold(raw, "Bearer"):
		return types.StringValue(authBearerToken)
	}
	if i := slices.IndexFunc(authTypes, func(known string) bool { return strings.EqualFold(known, raw) }); i >= 0 {
		return types.StringValue(authTypes[i])
	}
	return types.StringValue(raw)
}

func identityFromAPI(value string, prior types.String) types.String {
	switch {
	case value == "":
		return types.StringNull()
	case strings.EqualFold(value, identitySystem):
		return types.StringValue(identitySystem)
	case strings.EqualFold(value, prior.ValueString()):
		return prior
	}
	return types.StringValue(value)
}

// fromAPIEnvelope maps a connector into resource state. The server masks most settings, so those keep the prior
// value while the key exists and become null when it doesn't.
func fromAPIEnvelope(ctx context.Context, env *client.MCPServerEnvelope, prior MCPServerResourceModel) (MCPServerResourceModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	props := env.Properties
	set := func(values []string, priorSet types.Set) types.Set {
		out, d := tfconv.StringSetFromAPI(ctx, values, priorSet)
		diags.Append(d...)
		return out
	}
	masked := func(key string, priorValue types.String) types.String {
		if !props.Has(key) {
			return types.StringNull()
		}
		return priorValue
	}

	state := MCPServerResourceModel{
		Name:                    tfconv.PreserveCaseName(env.Name, prior.Name),
		Transport:               types.StringValue(transportFromAPI(props)),
		Endpoint:                masked("endpoint", prior.Endpoint),
		Command:                 masked("command", prior.Command),
		Args:                    prior.Args,
		Env:                     prior.Env,
		EnvWo:                   types.MapNull(types.StringType),
		AuthType:                authTypeFromAPI(props),
		BearerTokenWo:           types.StringNull(),
		Identity:                identityFromAPI(props.Identity, prior.Identity),
		TokenScope:              masked("armScope", prior.TokenScope),
		Scopes:                  set(props.StringList("scopes"), prior.Scopes),
		DCRClientName:           masked("dcrClientName", prior.DCRClientName),
		OAuthClientID:           masked("oauthClientId", prior.OAuthClientID),
		OAuthClientSecretWo:     types.StringNull(),
		HeadersWo:               types.MapNull(types.StringType),
		HeaderNames:             set(props.HeaderNames(), types.SetValueMust(types.StringType, nil)),
		CredentialsWoVersion:    prior.CredentialsWoVersion,
		RequireApprovalTools:    set(props.StringList("requireApprovalTools"), prior.RequireApprovalTools),
		ToolsVisibleToMetaAgent: set(props.StringList("toolsVisibleToMetaAgent"), prior.ToolsVisibleToMetaAgent),
	}
	if !props.Has("args") && len(prior.Args.Elements()) > 0 {
		state.Args = types.ListNull(types.StringType)
	}
	if !props.Has("envs") && len(prior.Env.Elements()) > 0 {
		state.Env = types.MapNull(types.StringType)
	}
	return state, diags
}

func toDataSourceModel(state MCPServerResourceModel) MCPServerDataSourceModel {
	return MCPServerDataSourceModel{
		Name:                    state.Name,
		Transport:               state.Transport,
		AuthType:                state.AuthType,
		Identity:                state.Identity,
		Scopes:                  state.Scopes,
		HeaderNames:             state.HeaderNames,
		RequireApprovalTools:    state.RequireApprovalTools,
		ToolsVisibleToMetaAgent: state.ToolsVisibleToMetaAgent,
	}
}
