// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package a2a_outgoing_connection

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
	_ resource.Resource                = (*A2AOutgoingConnectionResource)(nil)
	_ resource.ResourceWithConfigure   = (*A2AOutgoingConnectionResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*A2AOutgoingConnectionResource)(nil)
	_ resource.ResourceWithImportState = (*A2AOutgoingConnectionResource)(nil)
)

// A2AOutgoingConnectionResource manages sreagent_a2a_outgoing_connection resources on the data plane.
type A2AOutgoingConnectionResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_a2a_outgoing_connection resource.
func NewResource() resource.Resource {
	return &A2AOutgoingConnectionResource{}
}

func (r *A2AOutgoingConnectionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_a2a_outgoing_connection"
}

func (r *A2AOutgoingConnectionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = a2aOutgoingConnectionResourceSchema()
}

func (r *A2AOutgoingConnectionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *A2AOutgoingConnectionResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if !req.Plan.Raw.IsNull() && r.client != nil {
		isNoOpRefresh := !req.State.Raw.IsNull() && req.Plan.Raw.Equal(req.State.Raw)
		if !isNoOpRefresh && !providerdata.RequirePreview(r.client, "sreagent_a2a_outgoing_connection", &resp.Diagnostics) {
			return
		}
	}
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "A2A outgoing connection", "sreagent_a2a_outgoing_connection")
}

func (r *A2AOutgoingConnectionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !providerdata.RequirePreview(r.client, "sreagent_a2a_outgoing_connection", &resp.Diagnostics) {
		return
	}

	var plan A2AOutgoingConnectionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	props, diags := toAPIProperties(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Creating SRE Agent A2A outgoing connection", map[string]any{"name": name})

	created, err := r.client.CreateA2AOutgoingConnection(ctx, name, props)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("name"),
				"A2A Outgoing Connection Already Exists",
				fmt.Sprintf("An A2A outgoing connection named %q already exists on this SRE Agent. Import it into Terraform state instead of creating a duplicate (for example: `terraform import sreagent_a2a_outgoing_connection.<resource_name> %s`).", name, name),
			)
			return
		}
		if client.IsEmptyNotFound(err) {
			resp.Diagnostics.AddError(
				"Unable to Create A2A Outgoing Connection",
				fmt.Sprintf("%s. The A2A route returned HTTP 404 with an empty body; verify that Agent-to-Agent (A2A) is enabled on the target SRE Agent instance.", err.Error()),
			)
			return
		}
		resp.Diagnostics.AddError("Unable to Create A2A Outgoing Connection", err.Error())
		return
	}

	state, d := fromAPIEnvelope(ctx, created)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *A2AOutgoingConnectionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state A2AOutgoingConnectionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent A2A outgoing connection", map[string]any{"name": name})

	env, err := r.client.GetA2AOutgoingConnection(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			if client.IsEmptyNotFound(err) {
				resp.Diagnostics.AddWarning(
					"A2A Outgoing Connection Not Found",
					fmt.Sprintf("A2A outgoing connection %q returned HTTP 404 with an empty body and will be removed from state. If this connection still exists, verify that Agent-to-Agent (A2A) is enabled on the target SRE Agent instance.", name),
				)
			} else {
				resp.Diagnostics.AddWarning(
					"A2A Outgoing Connection Not Found",
					fmt.Sprintf("A2A outgoing connection %q was deleted outside Terraform and will be removed from state.", name),
				)
			}
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Unable to Read A2A Outgoing Connection", err.Error())
		return
	}

	refreshed, d := fromAPIEnvelope(ctx, env)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *A2AOutgoingConnectionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !providerdata.RequirePreview(r.client, "sreagent_a2a_outgoing_connection", &resp.Diagnostics) {
		return
	}

	var plan A2AOutgoingConnectionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	props, diags := toAPIProperties(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Updating SRE Agent A2A outgoing connection", map[string]any{"name": name})

	updated, err := r.client.UpdateA2AOutgoingConnection(ctx, name, props)
	if err != nil {
		if client.IsEmptyNotFound(err) {
			resp.Diagnostics.AddError(
				"Unable to Update A2A Outgoing Connection",
				fmt.Sprintf("%s. The A2A route returned HTTP 404 with an empty body; verify that Agent-to-Agent (A2A) is enabled on the target SRE Agent instance.", err.Error()),
			)
			return
		}
		resp.Diagnostics.AddError("Unable to Update A2A Outgoing Connection", err.Error())
		return
	}

	newState, d := fromAPIEnvelope(ctx, updated)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *A2AOutgoingConnectionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state A2AOutgoingConnectionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "A2A outgoing connection", name) {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent A2A outgoing connection", map[string]any{"name": name})

	if err := r.client.DeleteA2AOutgoingConnection(ctx, name); err != nil {
		resp.Diagnostics.AddError("Unable to Delete A2A Outgoing Connection", err.Error())
		return
	}
}

func (r *A2AOutgoingConnectionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validators.ValidateA2AOutgoingName(req.ID); err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}
