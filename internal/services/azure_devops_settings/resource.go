// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package azure_devops_settings implements the sreagent_azure_devops_settings resource and data source.
package azure_devops_settings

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
	resourceType = "sreagent_azure_devops_settings"
	resourceNoun = "Azure DevOps Settings"
	singletonID  = "default"
)

var (
	_ resource.Resource                = (*AzureDevOpsSettingsResource)(nil)
	_ resource.ResourceWithConfigure   = (*AzureDevOpsSettingsResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*AzureDevOpsSettingsResource)(nil)
	_ resource.ResourceWithImportState = (*AzureDevOpsSettingsResource)(nil)
)

// AzureDevOpsSettingsResource manages the agent-wide Azure DevOps tool settings.
type AzureDevOpsSettingsResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_azure_devops_settings resource.
func NewResource() resource.Resource {
	return &AzureDevOpsSettingsResource{}
}

func (r *AzureDevOpsSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_azure_devops_settings"
}

func (r *AzureDevOpsSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = azureDevOpsSettingsResourceSchema()
}

func (r *AzureDevOpsSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *AzureDevOpsSettingsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, resourceNoun, resourceType)
}

func (r *AzureDevOpsSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan AzureDevOpsSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Configuring SRE Agent Azure DevOps settings")

	updated, err := r.client.CreateAzureDevOpsSettings(ctx, toAPISettings(plan))
	if client.IsAlreadyExists(err) {
		resp.Diagnostics.AddError("Azure DevOps Settings Already Customized",
			"One or more tool groups are disabled. Import the existing settings with `terraform import sreagent_azure_devops_settings.<resource_name> default` before changing them.")
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Unable to Configure Azure DevOps Settings", err.Error())
		return
	}
	state := fromAPISettings(updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *AzureDevOpsSettingsResource) Read(ctx context.Context, _ resource.ReadRequest, resp *resource.ReadResponse) {
	tflog.Debug(ctx, "Reading SRE Agent Azure DevOps settings")

	// The settings always exist, so a 404 is an error and never removes the resource from state.
	settings, err := r.client.GetAzureDevOpsSettings(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to Read Azure DevOps Settings", err.Error())
		return
	}
	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, resourceNoun, resourceType, singletonID, settings.Detail()) {
		return
	}
	state := fromAPISettings(settings)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *AzureDevOpsSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan AzureDevOpsSettingsModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Updating SRE Agent Azure DevOps settings")

	updated, err := r.client.UpdateAzureDevOpsSettings(ctx, toAPISettings(plan))
	if err != nil {
		resp.Diagnostics.AddError("Unable to Update Azure DevOps Settings", err.Error())
		return
	}
	state := fromAPISettings(updated)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *AzureDevOpsSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, resourceNoun, singletonID) || resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Restoring default SRE Agent Azure DevOps settings")

	if _, err := r.client.UpdateAzureDevOpsSettings(ctx, client.DefaultAzureDevOpsSettings()); err != nil {
		resp.Diagnostics.AddError("Unable to Reset Azure DevOps Settings", err.Error())
	}
}

func (r *AzureDevOpsSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID != singletonID {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			fmt.Sprintf("Import Azure DevOps settings with the ID %q (got %q).", singletonID, req.ID),
		)
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), singletonID)...)
}
