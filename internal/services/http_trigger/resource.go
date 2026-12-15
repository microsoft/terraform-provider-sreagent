// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package http_trigger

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
	_ resource.Resource                = (*HTTPTriggerResource)(nil)
	_ resource.ResourceWithConfigure   = (*HTTPTriggerResource)(nil)
	_ resource.ResourceWithImportState = (*HTTPTriggerResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*HTTPTriggerResource)(nil)
)

// HTTPTriggerResource manages sreagent_http_trigger resources on the SRE Agent data plane.
type HTTPTriggerResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_http_trigger resource.
func NewResource() resource.Resource {
	return &HTTPTriggerResource{}
}

func (r *HTTPTriggerResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_http_trigger"
}

func (r *HTTPTriggerResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = httpTriggerResourceSchema()
}

func (r *HTTPTriggerResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *HTTPTriggerResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "HTTP Trigger", "sreagent_http_trigger")
}

func (r *HTTPTriggerResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan HTTPTriggerResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	props := toAPIProperties(plan)

	tflog.Debug(ctx, "Creating SRE Agent HTTP trigger", map[string]any{"name": name})

	created, err := r.client.CreateHTTPTrigger(ctx, name, props)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("name"),
				"HTTP Trigger Already Exists",
				fmt.Sprintf("An HTTP trigger named %q already exists on this SRE Agent. Import it into Terraform state instead of creating a duplicate (for example: `terraform import sreagent_http_trigger.<resource_name> %s`).", name, name),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Create HTTP Trigger",
			err.Error(),
		)
		return
	}

	state := fromAPIEnvelope(created)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *HTTPTriggerResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state HTTPTriggerResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent HTTP trigger", map[string]any{"name": name})

	env, err := r.client.GetHTTPTrigger(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddWarning(
				"HTTP Trigger Not Found",
				fmt.Sprintf("HTTP trigger %q was deleted outside Terraform and will be removed from state.", name),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read HTTP Trigger",
			err.Error(),
		)
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, "HTTP Trigger", "sreagent_http_trigger", name, env.Properties.Detail()) {
		return
	}

	refreshed := fromAPIEnvelope(env)
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *HTTPTriggerResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan HTTPTriggerResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	props := toAPIProperties(plan)

	tflog.Debug(ctx, "Updating SRE Agent HTTP trigger", map[string]any{"name": name})

	updated, err := r.client.UpdateHTTPTrigger(ctx, name, props)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Update HTTP Trigger",
			err.Error(),
		)
		return
	}

	newState := fromAPIEnvelope(updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *HTTPTriggerResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state HTTPTriggerResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "HTTP Trigger", name) {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent HTTP trigger", map[string]any{"name": name})

	if err := r.client.DeleteHTTPTrigger(ctx, name); err != nil {
		resp.Diagnostics.AddError(
			"Unable to Delete HTTP Trigger",
			err.Error(),
		)
		return
	}
}

func (r *HTTPTriggerResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validators.ValidateExtensionName(req.ID, "HTTP trigger"); err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}
