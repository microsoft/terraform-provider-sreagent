// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package azure_devops_auth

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

var (
	_ resource.Resource                   = (*AzureDevOpsAuthResource)(nil)
	_ resource.ResourceWithConfigure      = (*AzureDevOpsAuthResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*AzureDevOpsAuthResource)(nil)
	_ resource.ResourceWithValidateConfig = (*AzureDevOpsAuthResource)(nil)
	_ resource.ResourceWithImportState    = (*AzureDevOpsAuthResource)(nil)
)

// AzureDevOpsAuthResource manages sreagent_azure_devops_auth resources on the SRE Agent data plane.
type AzureDevOpsAuthResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_azure_devops_auth resource.
func NewResource() resource.Resource {
	return &AzureDevOpsAuthResource{}
}

func (r *AzureDevOpsAuthResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_azure_devops_auth"
}

func (r *AzureDevOpsAuthResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = azureDevOpsAuthResourceSchema()
}

func (r *AzureDevOpsAuthResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *AzureDevOpsAuthResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config AzureDevOpsAuthResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !config.Name.IsNull() && !config.Name.IsUnknown() &&
		!config.OrganizationName.IsNull() && !config.OrganizationName.IsUnknown() &&
		!strings.EqualFold(config.Name.ValueString(), config.OrganizationName.ValueString()) {
		resp.Diagnostics.AddAttributeError(
			path.Root("organization_name"),
			"Azure DevOps Organization Name Mismatch",
			fmt.Sprintf("Attribute `organization_name` (%q) must match `name` (%q) case-insensitively.", config.OrganizationName.ValueString(), config.Name.ValueString()),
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
		if !config.Identity.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("identity"),
				"Invalid Attribute for Pat Authentication",
				"Attribute `identity` can only be set when `auth_type` is `ManagedIdentity`.",
			)
		}
		if !config.FederatedClientID.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("federated_client_id"),
				"Invalid Attribute for Pat Authentication",
				"Attribute `federated_client_id` can only be set when `auth_type` is `ManagedIdentity`.",
			)
		}
		if !config.FederatedTenantID.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("federated_tenant_id"),
				"Invalid Attribute for Pat Authentication",
				"Attribute `federated_tenant_id` can only be set when `auth_type` is `ManagedIdentity`.",
			)
		}
	case "ManagedIdentity":
		if config.Identity.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("identity"),
				"Missing Required identity",
				"Attribute `identity` is required when `auth_type` is `ManagedIdentity`.",
			)
		}
		if !config.PatWo.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("pat_wo"),
				"Invalid Attribute for ManagedIdentity Authentication",
				"Attribute `pat_wo` can only be set when `auth_type` is `Pat`.",
			)
		}
		if !config.PatWoVersion.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("pat_wo_version"),
				"Invalid Attribute for ManagedIdentity Authentication",
				"Attribute `pat_wo_version` can only be set when `auth_type` is `Pat`.",
			)
		}
	}
}

func (r *AzureDevOpsAuthResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "Azure DevOps auth", "sreagent_azure_devops_auth")
}

func (r *AzureDevOpsAuthResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan AzureDevOpsAuthResourceModel
	var config AzureDevOpsAuthResourceModel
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
				"Attribute `pat_wo` must be set to a non-blank token when creating a `Pat` Azure DevOps auth resource.",
			)
			return
		}
		patWo = config.PatWo.ValueString()
	}

	upsertReq := toAPIUpsertRequest(plan, patWo)
	tflog.Debug(ctx, "Creating SRE Agent Azure DevOps auth", map[string]any{
		"name":      name,
		"auth_type": plan.AuthType.ValueString(),
	})

	result, err := r.client.CreateAzureDevOpsAuth(ctx, name, upsertReq)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("name"),
				"Azure DevOps Auth Already Exists",
				fmt.Sprintf("An Azure DevOps auth configuration for organization %q already exists on this SRE Agent. Import it into Terraform state instead of creating a duplicate (for example: `terraform import sreagent_azure_devops_auth.<resource_name> %s`).", name, name),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Create Azure DevOps Auth",
			err.Error(),
		)
		return
	}

	if result.Warning != "" {
		resp.Diagnostics.AddWarning("Azure DevOps Auth Configured With Warning", result.Warning)
	}

	state := fromAPIView(result.Auth, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *AzureDevOpsAuthResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state AzureDevOpsAuthResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent Azure DevOps auth", map[string]any{"name": name})

	auth, err := r.client.GetAzureDevOpsAuth(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddWarning(
				"Azure DevOps Auth Not Found",
				fmt.Sprintf("Azure DevOps auth %q was deleted outside Terraform and will be removed from state.", name),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Azure DevOps Auth",
			err.Error(),
		)
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, "Azure DevOps auth", "sreagent_azure_devops_auth", name, auth.Detail()) {
		return
	}

	refreshed := fromAPIView(auth, state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *AzureDevOpsAuthResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan AzureDevOpsAuthResourceModel
	var config AzureDevOpsAuthResourceModel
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
				"Attribute `pat_wo` must be set to a non-blank token when updating or rotating a `Pat` Azure DevOps auth resource.",
			)
			return
		}
		patWo = config.PatWo.ValueString()
	}

	upsertReq := toAPIUpsertRequest(plan, patWo)
	tflog.Debug(ctx, "Updating SRE Agent Azure DevOps auth", map[string]any{
		"name":      name,
		"auth_type": plan.AuthType.ValueString(),
	})

	result, err := r.client.UpdateAzureDevOpsAuth(ctx, name, upsertReq)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Update Azure DevOps Auth",
			err.Error(),
		)
		return
	}

	if result.Warning != "" {
		resp.Diagnostics.AddWarning("Azure DevOps Auth Configured With Warning", result.Warning)
	}

	newState := fromAPIView(result.Auth, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *AzureDevOpsAuthResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state AzureDevOpsAuthResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "Azure DevOps auth", name) {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent Azure DevOps auth", map[string]any{"name": name})

	if err := r.client.DeleteAzureDevOpsAuth(ctx, name); err != nil {
		resp.Diagnostics.AddError(
			"Unable to Delete Azure DevOps Auth",
			err.Error(),
		)
		return
	}
}

func (r *AzureDevOpsAuthResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validateAzureDevOpsOrgName(req.ID); err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}
