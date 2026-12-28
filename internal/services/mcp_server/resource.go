// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package mcp_server

import (
	"context"
	"errors"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
)

var (
	_ resource.Resource                   = (*MCPServerResource)(nil)
	_ resource.ResourceWithConfigure      = (*MCPServerResource)(nil)
	_ resource.ResourceWithValidateConfig = (*MCPServerResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*MCPServerResource)(nil)
	_ resource.ResourceWithImportState    = (*MCPServerResource)(nil)
)

// MCPServerResource manages sreagent_mcp_server resources on the SRE Agent data plane.
type MCPServerResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_mcp_server resource.
func NewResource() resource.Resource {
	return &MCPServerResource{}
}

func (r *MCPServerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_mcp_server"
}

func (r *MCPServerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = mcpServerResourceSchema()
}

func (r *MCPServerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

// ValidateConfig checks which settings each transport and authentication type needs and allows. Unknown values are
// skipped until they are known.
func (r *MCPServerResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config MCPServerResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || config.Transport.IsUnknown() {
		return
	}

	require := func(name string, value attr.Value, when string) {
		if value.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Missing Required "+name, fmt.Sprintf("Attribute `%s` is required when %s.", name, when))
		}
	}
	forbid := func(name string, value attr.Value, only string) {
		if !value.IsNull() {
			resp.Diagnostics.AddAttributeError(path.Root(name), "Invalid Attribute Combination", fmt.Sprintf("Attribute `%s` can only be set when %s.", name, only))
		}
	}

	if config.Transport.ValueString() == transportStdio {
		const http = "`transport` is `http`"
		require("command", config.Command, "`transport` is `stdio`")
		forbid("endpoint", config.Endpoint, http)
		forbid("bearer_token_wo", config.BearerTokenWo, http)
		forbid("identity", config.Identity, http)
		forbid("token_scope", config.TokenScope, http)
		forbid("scopes", config.Scopes, http)
		forbid("dcr_client_name", config.DCRClientName, http)
		forbid("oauth_client_id", config.OAuthClientID, http)
		forbid("oauth_client_secret_wo", config.OAuthClientSecretWo, http)
		forbid("headers_wo", config.HeadersWo, http)
		if auth := config.AuthType; !auth.IsNull() && !auth.IsUnknown() && auth.ValueString() != authNone {
			forbid("auth_type", auth, http)
		}
		for name := range config.EnvWo.Elements() {
			if _, dup := config.Env.Elements()[name]; dup {
				resp.Diagnostics.AddAttributeError(path.Root("env_wo").AtMapKey(name), "Duplicate Environment Variable", fmt.Sprintf("Environment variable %q is in both `env` and `env_wo`.", name))
			}
		}
		return
	}

	const stdio = "`transport` is `stdio`"
	require("endpoint", config.Endpoint, "`transport` is `http`")
	forbid("command", config.Command, stdio)
	forbid("args", config.Args, stdio)
	forbid("env", config.Env, stdio)
	forbid("env_wo", config.EnvWo, stdio)

	if config.AuthType.IsUnknown() {
		return
	}
	auth := config.AuthType.ValueString()
	if config.AuthType.IsNull() {
		auth = authNone
	}
	validateHeaders(config.HeadersWo, auth, &resp.Diagnostics)

	when := func(authType string) string { return "`auth_type` is `" + authType + "`" }
	switch auth {
	case authBearerToken:
		require("bearer_token_wo", config.BearerTokenWo, when(auth))
	case authCustomHeaders:
		require("headers_wo", config.HeadersWo, when(auth))
	case authAzureARM:
		require("identity", config.Identity, when(auth))
		require("token_scope", config.TokenScope, when(auth))
	case authStaticOAuth:
		require("oauth_client_id", config.OAuthClientID, when(auth))
	}
	if auth != authBearerToken {
		forbid("bearer_token_wo", config.BearerTokenWo, when(authBearerToken))
	}
	if auth != authAzureARM {
		forbid("identity", config.Identity, when(authAzureARM))
		forbid("token_scope", config.TokenScope, when(authAzureARM))
	}
	if auth != authSpecOAuth {
		forbid("dcr_client_name", config.DCRClientName, when(authSpecOAuth))
	}
	if auth != authStaticOAuth {
		forbid("oauth_client_id", config.OAuthClientID, when(authStaticOAuth))
		forbid("oauth_client_secret_wo", config.OAuthClientSecretWo, when(authStaticOAuth))
	}
	if auth != authSpecOAuth && auth != authStaticOAuth {
		forbid("scopes", config.Scopes, "`auth_type` is `SpecOAuth` or `StaticOAuth`")
	}
}

func (r *MCPServerResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "MCP server", "sreagent_mcp_server")
	if resp.Diagnostics.HasError() || req.Plan.Raw.IsNull() {
		return
	}

	var headers types.Map
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("headers_wo"), &headers)...)
	if resp.Diagnostics.HasError() {
		return
	}
	names := types.SetUnknown(types.StringType)
	if !headers.IsUnknown() {
		elements := make([]attr.Value, 0, len(headers.Elements()))
		for name := range headers.Elements() {
			elements = append(elements, types.StringValue(name))
		}
		names = types.SetValueMust(types.StringType, elements)
	}
	resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, path.Root("header_names"), names)...)
}

func (r *MCPServerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config MCPServerResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	props, diags := toAPIProperties(ctx, plan, config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Creating SRE Agent MCP server", map[string]any{"name": name})

	created, err := r.client.CreateMCPServer(ctx, name, props)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("name"),
				"MCP Server Already Exists",
				fmt.Sprintf("A connector named %q already exists. If it is an MCP server, run `terraform import sreagent_mcp_server.<resource_name> %s`.", name, name),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Create MCP Server",
			err.Error(),
		)
		return
	}

	if auth := plan.AuthType.ValueString(); auth == authSpecOAuth || auth == authStaticOAuth {
		resp.Diagnostics.AddWarning(
			"MCP Server Needs Interactive Sign-In",
			fmt.Sprintf("MCP server %q uses `%s`. Its tools don't work until someone signs in to it in the Azure SRE Agent portal.", name, auth),
		)
	}

	state, diags := fromAPIEnvelope(ctx, created, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *MCPServerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state MCPServerResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent MCP server", map[string]any{"name": name})

	env, err := r.client.GetMCPServer(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddWarning(
				"MCP Server Not Found",
				fmt.Sprintf("MCP server %q was deleted outside Terraform and will be removed from state.", name),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read MCP Server",
			err.Error(),
		)
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, "MCP server", "sreagent_mcp_server", name, env.Properties.Detail()) {
		return
	}

	refreshed, diags := fromAPIEnvelope(ctx, env, state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// A masked token has a null value. Only an absent key needs repair.
	if refreshed.AuthType.ValueString() == authBearerToken && !env.Properties.Has("bearerToken") {
		refreshed.CredentialsWoVersion = types.Int64Null()
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *MCPServerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if req.Private != nil {
		owner, diags := req.Private.GetKey(ctx, providerdata.ExternalOwnerPrivateKey)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		if len(owner) != 0 {
			resp.Diagnostics.AddError("Externally Managed MCP server", "Terraform cannot update an externally managed MCP server.")
			return
		}
	}

	var plan, config MCPServerResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	props, diags := toAPIProperties(ctx, plan, config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Updating SRE Agent MCP server", map[string]any{"name": name})

	updated, err := r.client.UpdateMCPServer(ctx, name, props)
	if err != nil {
		if errors.Is(err, client.ErrMCPServerExternallyOwned) {
			resp.Diagnostics.AddError("Externally Managed MCP server", fmt.Sprintf("MCP server %q is now externally managed. Terraform did not update it.", name))
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Update MCP Server",
			err.Error(),
		)
		return
	}

	newState, diags := fromAPIEnvelope(ctx, updated, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *MCPServerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state MCPServerResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "MCP server", name) || resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent MCP server", map[string]any{"name": name})

	if err := r.client.DeleteMCPServer(ctx, name); err != nil {
		if errors.Is(err, client.ErrMCPServerExternallyOwned) {
			resp.Diagnostics.AddWarning(
				"Skipped Remote Delete for Externally Managed MCP server",
				fmt.Sprintf("MCP server %q is now externally managed. Terraform removed it from state and left the remote connector intact.", name),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Delete MCP Server",
			err.Error(),
		)
		return
	}
}

func (r *MCPServerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validateName(req.ID); err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
	resp.Diagnostics.AddWarning(
		"MCP Server Settings Can't Be Imported",
		"The API hides connection settings and credentials. Check your configuration before applying. The next apply overwrites hidden settings and removes omitted headers.",
	)
}
