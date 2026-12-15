// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package plugin_installation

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
	_ resource.Resource                = (*PluginInstallationResource)(nil)
	_ resource.ResourceWithConfigure   = (*PluginInstallationResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*PluginInstallationResource)(nil)
	_ resource.ResourceWithImportState = (*PluginInstallationResource)(nil)
)

// PluginInstallationResource manages sreagent_plugin_installation resources on the SRE Agent data plane.
type PluginInstallationResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_plugin_installation resource.
func NewResource() resource.Resource {
	return &PluginInstallationResource{}
}

func (r *PluginInstallationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_plugin_installation"
}

func (r *PluginInstallationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = pluginInstallationResourceSchema()
}

func (r *PluginInstallationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *PluginInstallationResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "Plugin installation", "sreagent_plugin_installation")
}

func (r *PluginInstallationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan PluginInstallationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	marketplaceName := plan.MarketplaceName.ValueString()
	pluginName := plan.PluginName.ValueString()
	autoUpdate := !plan.AutoUpdate.IsNull() && !plan.AutoUpdate.IsUnknown() && plan.AutoUpdate.ValueBool()
	expectedName := client.PluginInstallationName(marketplaceName, pluginName)

	tflog.Debug(ctx, "Installing SRE Agent plugin from marketplace", map[string]any{
		"marketplace_name": marketplaceName,
		"plugin_name":      pluginName,
		"auto_update":      autoUpdate,
	})

	installed, err := r.client.InstallMarketplacePlugin(ctx, marketplaceName, pluginName, autoUpdate)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("plugin_name"),
				"Plugin Installation Already Exists",
				fmt.Sprintf("A plugin installation named %q already exists on this SRE Agent. Import it into Terraform state instead of installing a duplicate (for example: `terraform import sreagent_plugin_installation.<resource_name> %s`).", expectedName, expectedName),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Install Plugin",
			err.Error(),
		)
		return
	}

	state, d := fromAPIModel(ctx, installed, plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *PluginInstallationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state PluginInstallationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent plugin installation", map[string]any{"name": name})

	inst, err := r.client.GetPluginInstallation(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddWarning(
				"Plugin Installation Not Found",
				fmt.Sprintf("Plugin installation %q was deleted outside Terraform and will be removed from state.", name),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Plugin Installation",
			err.Error(),
		)
		return
	}

	refreshed, d := fromAPIModel(ctx, inst, state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *PluginInstallationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan PluginInstallationResourceModel
	var state PluginInstallationResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	autoUpdate := !plan.AutoUpdate.IsNull() && !plan.AutoUpdate.IsUnknown() && plan.AutoUpdate.ValueBool()

	tflog.Debug(ctx, "Updating SRE Agent plugin installation auto_update", map[string]any{
		"name":        name,
		"auto_update": autoUpdate,
	})

	updated, err := r.client.UpdatePluginInstallationAutoUpdate(ctx, name, autoUpdate)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Update Plugin Installation",
			err.Error(),
		)
		return
	}

	newState, d := fromAPIModel(ctx, updated, plan)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *PluginInstallationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state PluginInstallationResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "Plugin installation", name) {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent plugin installation", map[string]any{"name": name})

	if err := r.client.DeletePluginInstallation(ctx, name); err != nil {
		resp.Diagnostics.AddError(
			"Unable to Delete Plugin Installation",
			err.Error(),
		)
		return
	}
}

func (r *PluginInstallationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validators.ValidateExtensionName(req.ID, "plugin installation"); err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}
