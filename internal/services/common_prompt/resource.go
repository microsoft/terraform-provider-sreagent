// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package common_prompt

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

var (
	_ resource.Resource                = (*CommonPromptResource)(nil)
	_ resource.ResourceWithConfigure   = (*CommonPromptResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*CommonPromptResource)(nil)
	_ resource.ResourceWithImportState = (*CommonPromptResource)(nil)
)

// CommonPromptResource manages sreagent_common_prompt resources on the SRE Agent data plane.
type CommonPromptResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_common_prompt resource.
func NewResource() resource.Resource {
	return &CommonPromptResource{}
}

func (r *CommonPromptResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_common_prompt"
}

func (r *CommonPromptResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = commonPromptResourceSchema()
}

func (r *CommonPromptResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *CommonPromptResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "Common prompt", "sreagent_common_prompt")
}

func (r *CommonPromptResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan CommonPromptResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	props := toAPIProperties(plan)

	tflog.Debug(ctx, "Creating SRE Agent common prompt", map[string]any{"name": name})

	created, err := r.client.CreateCommonPrompt(ctx, name, props)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("name"),
				"Common Prompt Already Exists",
				fmt.Sprintf("A common prompt named %q already exists on this SRE Agent. Import it into Terraform state instead of creating a duplicate (for example: `terraform import sreagent_common_prompt.<resource_name> %s`).", name, name),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Create Common Prompt",
			err.Error(),
		)
		return
	}

	state := fromAPIEnvelope(created, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *CommonPromptResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state CommonPromptResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent common prompt", map[string]any{"name": name})

	env, err := r.client.GetCommonPrompt(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddWarning(
				"Common Prompt Not Found",
				fmt.Sprintf("Common prompt %q was deleted outside Terraform and will be removed from state.", name),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Common Prompt",
			err.Error(),
		)
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, "Common prompt", "sreagent_common_prompt", name, env.Properties.Detail()) {
		return
	}

	refreshed := fromAPIEnvelope(env, state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *CommonPromptResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan CommonPromptResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	props := toAPIProperties(plan)

	tflog.Debug(ctx, "Updating SRE Agent common prompt", map[string]any{"name": name})

	updated, err := r.client.UpdateCommonPrompt(ctx, name, props)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Update Common Prompt",
			err.Error(),
		)
		return
	}

	newState := fromAPIEnvelope(updated, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *CommonPromptResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state CommonPromptResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "Common prompt", name) {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent common prompt", map[string]any{"name": name})

	if err := r.client.DeleteCommonPrompt(ctx, name); err != nil {
		resp.Diagnostics.AddError(
			"Unable to Delete Common Prompt",
			err.Error(),
		)
		return
	}
}

func (r *CommonPromptResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validators.ValidateExtensionName(req.ID, "common prompt"); err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}
