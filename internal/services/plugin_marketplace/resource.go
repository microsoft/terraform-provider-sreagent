// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package plugin_marketplace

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
	_ resource.Resource                = (*PluginMarketplaceResource)(nil)
	_ resource.ResourceWithConfigure   = (*PluginMarketplaceResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*PluginMarketplaceResource)(nil)
	_ resource.ResourceWithImportState = (*PluginMarketplaceResource)(nil)
)

// PluginMarketplaceResource manages sreagent_plugin_marketplace resources on the SRE Agent data plane.
type PluginMarketplaceResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_plugin_marketplace resource.
func NewResource() resource.Resource {
	return &PluginMarketplaceResource{}
}

func (r *PluginMarketplaceResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_plugin_marketplace"
}

func (r *PluginMarketplaceResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = pluginMarketplaceResourceSchema()
}

func (r *PluginMarketplaceResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *PluginMarketplaceResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "Plugin marketplace", "sreagent_plugin_marketplace")
}

func (r *PluginMarketplaceResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan PluginMarketplaceResourceModel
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

	tflog.Debug(ctx, "Creating SRE Agent plugin marketplace", map[string]any{"name": name})

	created, err := r.client.CreatePluginMarketplace(ctx, name, props)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("name"),
				"Plugin Marketplace Already Exists",
				fmt.Sprintf("A plugin marketplace named %q already exists on this SRE Agent. Import it into Terraform state instead of creating a duplicate (for example: `terraform import sreagent_plugin_marketplace.<resource_name> %s`).", name, name),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Create Plugin Marketplace",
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

func (r *PluginMarketplaceResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state PluginMarketplaceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent plugin marketplace", map[string]any{"name": name})

	env, err := r.client.GetPluginMarketplace(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddWarning(
				"Plugin Marketplace Not Found",
				fmt.Sprintf("Plugin marketplace %q was deleted outside Terraform and will be removed from state.", name),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Plugin Marketplace",
			err.Error(),
		)
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, "Plugin marketplace", "sreagent_plugin_marketplace", name, env.Properties.Detail()) {
		return
	}

	refreshed, d := fromAPIEnvelope(ctx, env, state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *PluginMarketplaceResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan PluginMarketplaceResourceModel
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

	tflog.Debug(ctx, "Updating SRE Agent plugin marketplace", map[string]any{"name": name})

	updated, err := r.client.UpdatePluginMarketplace(ctx, name, props)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Update Plugin Marketplace",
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

func (r *PluginMarketplaceResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state PluginMarketplaceResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "Plugin marketplace", name) {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent plugin marketplace", map[string]any{"name": name})

	if err := r.client.DeletePluginMarketplace(ctx, name); err != nil {
		resp.Diagnostics.AddError(
			"Unable to Delete Plugin Marketplace",
			err.Error(),
		)
		return
	}
}

func (r *PluginMarketplaceResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validators.ValidateExtensionName(req.ID, "plugin marketplace"); err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}
