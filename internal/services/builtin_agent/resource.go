// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package builtin_agent

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
)

const (
	resourceNoun        = "Built-in agent"
	resourceType        = "sreagent_builtin_agent"
	importingPrivateKey = "builtin_agent_importing"
)

var (
	_ resource.Resource                = (*BuiltinAgentResource)(nil)
	_ resource.ResourceWithConfigure   = (*BuiltinAgentResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*BuiltinAgentResource)(nil)
	_ resource.ResourceWithImportState = (*BuiltinAgentResource)(nil)
)

// BuiltinAgentResource manages the settings of agents that ship with the product.
type BuiltinAgentResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_builtin_agent resource.
func NewResource() resource.Resource {
	return &BuiltinAgentResource{}
}

func (r *BuiltinAgentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_builtin_agent"
}

func (r *BuiltinAgentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = builtinAgentResourceSchema()
}

func (r *BuiltinAgentResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *BuiltinAgentResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, resourceNoun, resourceType)
}

func (r *BuiltinAgentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan BuiltinAgentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	tflog.Debug(ctx, "Adopting SRE Agent built-in agent", map[string]any{"name": name})

	updated, err := r.client.CreateBuiltinAgent(ctx, name, toAPISettings(plan, BuiltinAgentResourceModel{}))
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("name"),
				"Built-in Agent Not Found",
				fmt.Sprintf("This SRE Agent has no built-in agent named %q. Check the name, or use sreagent_subagent to create your own agent.", name),
			)
			return
		}
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddError("Built-in Agent Has Existing Settings",
				fmt.Sprintf("Import the existing settings with `terraform import sreagent_builtin_agent.<resource_name> %s` before changing them.", name))
			return
		}
		resp.Diagnostics.AddError("Unable to Configure Built-in Agent", err.Error())
		return
	}
	state := fromAPIEnvelope(updated, plan, false)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *BuiltinAgentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state BuiltinAgentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	rawImport, diags := req.Private.GetKey(ctx, importingPrivateKey)
	resp.Diagnostics.Append(diags...)
	importing := len(rawImport) > 0
	if importing {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, importingPrivateKey, nil)...)
	}
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent built-in agent", map[string]any{"name": name})

	env, err := r.client.GetBuiltinAgent(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddWarning(
				"Built-in Agent Not Found",
				fmt.Sprintf("Built-in agent %q no longer ships with this SRE Agent and will be removed from state. Remove the resource from your configuration.", name),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("Unable to Read Built-in Agent", err.Error())
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, resourceNoun, resourceType, name, env.Properties.Detail()) {
		return
	}

	refreshed := fromAPIEnvelope(env, state, importing)
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *BuiltinAgentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, prior BuiltinAgentResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &prior)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	tflog.Debug(ctx, "Updating SRE Agent built-in agent", map[string]any{"name": name})

	updated, err := r.client.UpdateBuiltinAgent(ctx, name, toAPISettings(plan, prior))
	if err != nil {
		resp.Diagnostics.AddError("Unable to Update Built-in Agent", err.Error())
		return
	}
	newState := fromAPIEnvelope(updated, plan, false)
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *BuiltinAgentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state BuiltinAgentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, resourceNoun, name) || resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Restoring shipped settings of SRE Agent built-in agent", map[string]any{"name": name})

	if err := r.client.ResetBuiltinAgent(ctx, name); err != nil {
		resp.Diagnostics.AddError("Unable to Reset Built-in Agent", err.Error())
	}
}

func (r *BuiltinAgentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if !namePattern.MatchString(req.ID) {
		resp.Diagnostics.AddError("Invalid Import ID", fmt.Sprintf("Import ID %q is not valid. It %s.", req.ID, nameRule))
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
	if resp.Private != nil {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, importingPrivateKey, []byte("true"))...)
	}
}
