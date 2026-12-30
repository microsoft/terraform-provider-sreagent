// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package github_auth

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

var (
	_ resource.Resource                   = (*GitHubAuthResource)(nil)
	_ resource.ResourceWithConfigure      = (*GitHubAuthResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*GitHubAuthResource)(nil)
	_ resource.ResourceWithValidateConfig = (*GitHubAuthResource)(nil)
	_ resource.ResourceWithImportState    = (*GitHubAuthResource)(nil)
)

// GitHubAuthResource manages sreagent_github_auth resources on the SRE Agent data plane.
type GitHubAuthResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_github_auth resource.
func NewResource() resource.Resource {
	return &GitHubAuthResource{}
}

func (r *GitHubAuthResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_github_auth"
}

func (r *GitHubAuthResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = githubAuthResourceSchema()
}

func (r *GitHubAuthResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *GitHubAuthResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config GitHubAuthResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !config.Scope.IsNull() && !config.Scope.IsUnknown() {
		var scopeModel GitHubAuthScopeModel
		resp.Diagnostics.Append(config.Scope.As(ctx, &scopeModel, basetypes.ObjectAsOptions{})...)
		if resp.Diagnostics.HasError() {
			return
		}
		if !config.Name.IsNull() && !config.Name.IsUnknown() &&
			!scopeModel.GitHubDomain.IsNull() && !scopeModel.GitHubDomain.IsUnknown() &&
			!scopeModel.OrganizationOrUser.IsUnknown() && !scopeModel.RepositoryName.IsUnknown() {
			expected := encodeGitHubScopeName(
				scopeModel.GitHubDomain.ValueString(),
				scopeModel.OrganizationOrUser.ValueString(),
				scopeModel.RepositoryName.ValueString(),
			)
			if config.Name.ValueString() != expected {
				resp.Diagnostics.AddAttributeError(
					path.Root("name"),
					"GitHub Auth Name Does Not Match Scope",
					fmt.Sprintf("Attribute `name` (%q) must match the canonical underscore-encoded `scope` value (%q).", config.Name.ValueString(), expected),
				)
			}
		}
	}

	if validators.IsKeyVaultSecretURI(config.PrivateKeySecretURI.ValueString()) {
		resp.Diagnostics.AddAttributeWarning(
			path.Root("private_key_secret_uri"),
			"Key Vault Secret Used for a GitHub App Key",
			"The agent rejects a `/secrets/` URI for a new or changed credential. It accepts one only when the existing credential already uses the same URI. Import the private key as a Key Vault key and use its `/keys/` URI.",
		)
	}

	if config.AuthType.IsNull() || config.AuthType.IsUnknown() {
		return
	}

	switch config.AuthType.ValueString() {
	case "Pat":
		if config.PatWoVersion.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("pat_wo_version"),
				"Missing Required pat_wo_version",
				"Attribute `pat_wo_version` is required when `auth_type` is `Pat`.",
			)
		}
		if !config.ClientID.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("client_id"),
				"Invalid Attribute for Pat Authentication",
				"Attribute `client_id` can only be set when `auth_type` is `GitHubApp`.",
			)
		}
		if !config.PrivateKeySecretURI.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("private_key_secret_uri"),
				"Invalid Attribute for Pat Authentication",
				"Attribute `private_key_secret_uri` can only be set when `auth_type` is `GitHubApp`.",
			)
		}
		if !config.KeyVaultManagedIdentityID.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("key_vault_managed_identity_id"),
				"Invalid Attribute for Pat Authentication",
				"Attribute `key_vault_managed_identity_id` can only be set when `auth_type` is `GitHubApp`.",
			)
		}
		if !config.Name.IsNull() && !config.Name.IsUnknown() {
			domain, _, _ := decodeScopeFromName(config.Name.ValueString())
			if isGheDomain(domain) {
				resp.Diagnostics.AddAttributeError(
					path.Root("auth_type"),
					"PAT Not Supported for GitHub Enterprise Cloud",
					fmt.Sprintf("GitHub Enterprise Cloud host %q does not support Personal Access Tokens. Configure `auth_type = \"GitHubApp\"` instead.", domain),
				)
			}
		}
	case "GitHubApp":
		if config.ClientID.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("client_id"),
				"Missing Required client_id",
				"Attribute `client_id` is required when `auth_type` is `GitHubApp`.",
			)
		}
		if config.PrivateKeySecretURI.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("private_key_secret_uri"),
				"Missing Required private_key_secret_uri",
				"Attribute `private_key_secret_uri` is required when `auth_type` is `GitHubApp`.",
			)
		}
		if !config.PatWo.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("pat_wo"),
				"Invalid Attribute for GitHubApp Authentication",
				"Attribute `pat_wo` can only be set when `auth_type` is `Pat`.",
			)
		}
		if !config.PatWoVersion.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("pat_wo_version"),
				"Invalid Attribute for GitHubApp Authentication",
				"Attribute `pat_wo_version` can only be set when `auth_type` is `Pat`.",
			)
		}
	}
}

func (r *GitHubAuthResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "GitHub auth", "sreagent_github_auth")
}

func (r *GitHubAuthResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan GitHubAuthResourceModel
	var config GitHubAuthResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	var patWo string
	if plan.AuthType.ValueString() == "Pat" {
		if config.PatWo.IsNull() || config.PatWo.IsUnknown() || strings.TrimSpace(config.PatWo.ValueString()) == "" {
			resp.Diagnostics.AddAttributeError(
				path.Root("pat_wo"),
				"Missing Required pat_wo",
				"Attribute `pat_wo` must be set to a non-blank token when creating a `Pat` GitHub auth resource.",
			)
			return
		}
		patWo = config.PatWo.ValueString()
	}

	props, diags := toAPIProperties(ctx, plan, patWo)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Creating SRE Agent GitHub auth", map[string]any{
		"name":      name,
		"auth_type": plan.AuthType.ValueString(),
	})

	created, err := r.client.CreateGitHubAuth(ctx, name, props)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("name"),
				"GitHub Auth Already Exists",
				fmt.Sprintf("A GitHub auth configuration named %q already exists on this SRE Agent. Import it into Terraform state instead of creating a duplicate (for example: `terraform import sreagent_github_auth.<resource_name> %s`).", name, name),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Create GitHub Auth",
			err.Error(),
		)
		return
	}

	state, d := fromAPIEnvelope(ctx, created, plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *GitHubAuthResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state GitHubAuthResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent GitHub auth", map[string]any{"name": name})

	env, err := r.client.GetGitHubAuth(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddWarning(
				"GitHub Auth Not Found",
				fmt.Sprintf("GitHub auth %q was deleted outside Terraform and will be removed from state.", name),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read GitHub Auth",
			err.Error(),
		)
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, "GitHub auth", "sreagent_github_auth", name, env.Properties.Detail()) {
		return
	}

	refreshed, d := fromAPIEnvelope(ctx, env, state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *GitHubAuthResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan GitHubAuthResourceModel
	var config GitHubAuthResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	var patWo string
	if plan.AuthType.ValueString() == "Pat" {
		if config.PatWo.IsNull() || config.PatWo.IsUnknown() || strings.TrimSpace(config.PatWo.ValueString()) == "" {
			resp.Diagnostics.AddAttributeError(
				path.Root("pat_wo"),
				"Missing Required pat_wo",
				"Attribute `pat_wo` must be set to a non-blank token when updating or rotating a `Pat` GitHub auth resource.",
			)
			return
		}
		patWo = config.PatWo.ValueString()
	}

	props, diags := toAPIProperties(ctx, plan, patWo)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Updating SRE Agent GitHub auth", map[string]any{
		"name":      name,
		"auth_type": plan.AuthType.ValueString(),
	})

	updated, err := r.client.UpdateGitHubAuth(ctx, name, props)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Update GitHub Auth",
			err.Error(),
		)
		return
	}

	newState, d := fromAPIEnvelope(ctx, updated, plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *GitHubAuthResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state GitHubAuthResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "GitHub auth", name) {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent GitHub auth", map[string]any{"name": name})

	if err := r.client.DeleteGitHubAuth(ctx, name); err != nil {
		resp.Diagnostics.AddError(
			"Unable to Delete GitHub Auth",
			err.Error(),
		)
		return
	}
}

func (r *GitHubAuthResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validateGitHubAuthName(req.ID); err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}
