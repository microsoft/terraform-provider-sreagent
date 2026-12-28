// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package gitlab_auth implements the sreagent_gitlab_auth resource and data source.
package gitlab_auth

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
)

const (
	resourceType = "sreagent_gitlab_auth"
	resourceNoun = "GitLab Auth"
	singletonID  = "default"
)

var (
	_ resource.Resource                = (*GitLabAuthResource)(nil)
	_ resource.ResourceWithConfigure   = (*GitLabAuthResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*GitLabAuthResource)(nil)
	_ resource.ResourceWithImportState = (*GitLabAuthResource)(nil)
)

// GitLabAuthResource manages the agent's gitlab.com credential.
type GitLabAuthResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_gitlab_auth resource.
func NewResource() resource.Resource {
	return &GitLabAuthResource{}
}

func (r *GitLabAuthResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_gitlab_auth"
}

func (r *GitLabAuthResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = gitLabAuthResourceSchema()
}

func (r *GitLabAuthResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *GitLabAuthResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, resourceNoun, resourceType)
}

func (r *GitLabAuthResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan, config GitLabAuthResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Creating SRE Agent GitLab auth")

	auth, err := r.client.CreateGitLabAuth(ctx, strings.TrimSpace(config.PatWo.ValueString()))
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddError(
				"GitLab Auth Already Exists",
				"This SRE Agent already has a GitLab credential. Import it instead of creating a second one (for example: `terraform import sreagent_gitlab_auth.<resource_name> default`).",
			)
			return
		}
		resp.Diagnostics.AddError("Unable to Create GitLab Auth", err.Error())
		return
	}
	state := resourceState(auth, plan.PatWoVersion)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *GitLabAuthResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state GitLabAuthResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Reading SRE Agent GitLab auth")

	// The route answers 200 when no credential exists, so a 404 is an error and never removes the resource from state.
	auth, err := r.client.GetGitLabAuth(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to Read GitLab Auth", err.Error())
		return
	}
	if !auth.Configured {
		resp.Diagnostics.AddWarning(
			"GitLab Auth Not Found",
			"The GitLab credential was deleted outside Terraform and will be removed from state.",
		)
		resp.State.RemoveResource(ctx)
		return
	}
	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, resourceNoun, resourceType, singletonID, auth.Detail()) {
		return
	}
	refreshed := resourceState(auth, state.PatWoVersion)
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *GitLabAuthResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, config GitLabAuthResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Rotating SRE Agent GitLab token")

	auth, err := r.client.PutGitLabAuth(ctx, strings.TrimSpace(config.PatWo.ValueString()))
	if err != nil {
		resp.Diagnostics.AddError("Unable to Update GitLab Auth", err.Error())
		return
	}
	state := resourceState(auth, plan.PatWoVersion)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *GitLabAuthResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, resourceNoun, singletonID) {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent GitLab auth")

	if err := r.client.DeleteGitLabAuth(ctx); err != nil {
		resp.Diagnostics.AddError("Unable to Delete GitLab Auth", err.Error())
	}
}

func (r *GitLabAuthResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID != singletonID {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			fmt.Sprintf("Import GitLab auth with the ID %q (got %q).", singletonID, req.ID),
		)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), singletonID)...)
}
