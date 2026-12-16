// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package a2a_incoming_connection

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

var (
	_ resource.Resource                   = (*A2AIncomingConnectionResource)(nil)
	_ resource.ResourceWithConfigure      = (*A2AIncomingConnectionResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*A2AIncomingConnectionResource)(nil)
	_ resource.ResourceWithImportState    = (*A2AIncomingConnectionResource)(nil)
	_ resource.ResourceWithValidateConfig = (*A2AIncomingConnectionResource)(nil)
)

// A2AIncomingConnectionResource manages sreagent_a2a_incoming_connection resources on the data plane.
type A2AIncomingConnectionResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_a2a_incoming_connection resource.
func NewResource() resource.Resource {
	return &A2AIncomingConnectionResource{}
}

func (r *A2AIncomingConnectionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_a2a_incoming_connection"
}

func (r *A2AIncomingConnectionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = a2aIncomingConnectionResourceSchema()
}

func (r *A2AIncomingConnectionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *A2AIncomingConnectionResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config A2AIncomingConnectionResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if config.ManagedIdentityReference.IsNull() || config.ManagedIdentityReference.IsUnknown() {
		return
	}

	var mi ManagedIdentityReferenceModel
	resp.Diagnostics.Append(config.ManagedIdentityReference.As(ctx, &mi, basetypes.ObjectAsOptions{})...)
	if resp.Diagnostics.HasError() {
		return
	}
	if mi.Type.IsNull() || mi.Type.IsUnknown() || mi.ResourceID.IsNull() || mi.ResourceID.IsUnknown() {
		return
	}
	if err := validators.ValidateA2AManagedIdentityReference(mi.Type.ValueString(), mi.ResourceID.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(
			path.Root("managed_identity_reference").AtName("resource_id"),
			"Invalid Managed Identity Reference",
			err.Error(),
		)
	}
}

func (r *A2AIncomingConnectionResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if !req.Plan.Raw.IsNull() && r.client != nil {
		isNoOpRefresh := !req.State.Raw.IsNull() && req.Plan.Raw.Equal(req.State.Raw)
		if !isNoOpRefresh && !providerdata.RequirePreview(r.client, "sreagent_a2a_incoming_connection", &resp.Diagnostics) {
			return
		}
	}
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "A2A incoming connection", "sreagent_a2a_incoming_connection")
}

func (r *A2AIncomingConnectionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	if !providerdata.RequirePreview(r.client, "sreagent_a2a_incoming_connection", &resp.Diagnostics) {
		return
	}

	var plan A2AIncomingConnectionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	callerKey, props, diags := toAPIProperties(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Creating SRE Agent A2A incoming connection", map[string]any{"name": callerKey})

	created, err := r.client.CreateA2AIncomingConnection(ctx, callerKey, props)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("object_id"),
				"A2A Incoming Connection Already Exists",
				fmt.Sprintf("An A2A incoming connection for caller %q already exists on this SRE Agent. Import it into Terraform state instead of creating a duplicate (for example: `terraform import sreagent_a2a_incoming_connection.<resource_name> %s`).", callerKey, callerKey),
			)
			return
		}
		if client.IsEmptyNotFound(err) {
			resp.Diagnostics.AddError(
				"Unable to Create A2A Incoming Connection",
				fmt.Sprintf("%s. The A2A route returned HTTP 404 with an empty body; verify that Agent-to-Agent (A2A) is enabled on the target SRE Agent instance.", err.Error()),
			)
			return
		}
		resp.Diagnostics.AddError("Unable to Create A2A Incoming Connection", err.Error())
		return
	}

	state, d := fromAPIEnvelope(ctx, created)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *A2AIncomingConnectionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state A2AIncomingConnectionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	callerKey := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent A2A incoming connection", map[string]any{"name": callerKey})

	env, err := r.client.GetA2AIncomingConnection(ctx, callerKey)
	if err != nil {
		if client.IsNotFound(err) {
			if client.IsEmptyNotFound(err) {
				resp.Diagnostics.AddWarning(
					"A2A Incoming Connection Not Found",
					fmt.Sprintf("A2A incoming connection %q returned HTTP 404 with an empty body and will be removed from state. If this connection still exists, verify that Agent-to-Agent (A2A) is enabled on the target SRE Agent instance.", callerKey),
				)
			} else {
				resp.Diagnostics.AddWarning(
					"A2A Incoming Connection Not Found",
					fmt.Sprintf("A2A incoming connection %q was deleted outside Terraform and will be removed from state.", callerKey),
				)
			}
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Unable to Read A2A Incoming Connection", err.Error())
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, "A2A incoming connection", "sreagent_a2a_incoming_connection", callerKey, env.Properties.Detail()) {
		return
	}

	refreshed, d := fromAPIEnvelope(ctx, env)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *A2AIncomingConnectionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	if !providerdata.RequirePreview(r.client, "sreagent_a2a_incoming_connection", &resp.Diagnostics) {
		return
	}

	var plan A2AIncomingConnectionResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	callerKey, props, diags := toAPIProperties(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Updating SRE Agent A2A incoming connection", map[string]any{"name": callerKey})

	updated, err := r.client.UpdateA2AIncomingConnection(ctx, callerKey, props)
	if err != nil {
		if client.IsEmptyNotFound(err) {
			resp.Diagnostics.AddError(
				"Unable to Update A2A Incoming Connection",
				fmt.Sprintf("%s. The A2A route returned HTTP 404 with an empty body; verify that Agent-to-Agent (A2A) is enabled on the target SRE Agent instance.", err.Error()),
			)
			return
		}
		resp.Diagnostics.AddError("Unable to Update A2A Incoming Connection", err.Error())
		return
	}

	newState, d := fromAPIEnvelope(ctx, updated)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *A2AIncomingConnectionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state A2AIncomingConnectionResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	callerKey := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "A2A incoming connection", callerKey) {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent A2A incoming connection", map[string]any{"name": callerKey})

	if err := r.client.DeleteA2AIncomingConnection(ctx, callerKey); err != nil {
		resp.Diagnostics.AddError("Unable to Delete A2A Incoming Connection", err.Error())
		return
	}
}

func (r *A2AIncomingConnectionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validators.ValidateA2ACallerKey(req.ID); err != nil {
		resp.Diagnostics.AddError("Invalid Import ID", err.Error())
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}
