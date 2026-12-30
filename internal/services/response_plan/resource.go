// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package response_plan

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
	_ resource.Resource                   = (*ResponsePlanResource)(nil)
	_ resource.ResourceWithConfigure      = (*ResponsePlanResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*ResponsePlanResource)(nil)
	_ resource.ResourceWithValidateConfig = (*ResponsePlanResource)(nil)
	_ resource.ResourceWithImportState    = (*ResponsePlanResource)(nil)
)

// ResponsePlanResource manages sreagent_response_plan resources on the SRE Agent data plane.
type ResponsePlanResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_response_plan resource.
func NewResource() resource.Resource {
	return &ResponsePlanResource{}
}

func (r *ResponsePlanResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_response_plan"
}

func (r *ResponsePlanResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = responsePlanResourceSchema()
}

func (r *ResponsePlanResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *ResponsePlanResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config ResponsePlanResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	titleContainsSet := !config.TitleContains.IsNull() && !config.TitleContains.IsUnknown()
	if titleContainsSet {
		if !config.TitleContainsAll.IsNull() && !config.TitleContainsAll.IsUnknown() && len(config.TitleContainsAll.Elements()) > 0 {
			resp.Diagnostics.AddAttributeError(
				path.Root("title_contains_all"),
				"Conflicting Title Filters",
				`Attributes "title_contains" and "title_contains_all" cannot both be set. Use "title_contains" for a single substring or "title_contains_all" for multiple AND keywords.`,
			)
		}
		if !config.TitleContainsAny.IsNull() && !config.TitleContainsAny.IsUnknown() && len(config.TitleContainsAny.Elements()) > 0 {
			resp.Diagnostics.AddAttributeError(
				path.Root("title_contains_any"),
				"Conflicting Title Filters",
				`Attributes "title_contains" and "title_contains_any" cannot both be set. Use "title_contains" for a single substring or "title_contains_any" for multiple OR keywords.`,
			)
		}
	}

	if !config.AgentMode.IsNull() && !config.AgentMode.IsUnknown() && config.AgentMode.ValueString() == "readonly" {
		resp.Diagnostics.AddAttributeWarning(
			path.Root("agent_mode"),
			"Deprecated Agent Mode",
			"The SRE Agent no longer has a separate `readonly` mode and treats this value as `review`. Use `review` instead.",
		)
	}

	if !config.IncidentPlatform.IsNull() && !config.IncidentPlatform.IsUnknown() && config.IncidentPlatform.ValueString() != "AzMonitor" {
		if !config.TargetResourceType.IsNull() && !config.TargetResourceType.IsUnknown() {
			resp.Diagnostics.AddAttributeError(
				path.Root("target_resource_type"),
				"Unsupported Azure Monitor Filter Attribute",
				`Attribute "target_resource_type" is only valid when "incident_platform" is "AzMonitor".`,
			)
		}
		if !config.TargetResource.IsNull() && !config.TargetResource.IsUnknown() {
			resp.Diagnostics.AddAttributeError(
				path.Root("target_resource"),
				"Unsupported Azure Monitor Filter Attribute",
				`Attribute "target_resource" is only valid when "incident_platform" is "AzMonitor".`,
			)
		}
	}
	mergeDisabled := !config.MergeEnabled.IsUnknown() && !config.MergeEnabled.IsNull() && !config.MergeEnabled.ValueBool()
	if !mergeDisabled && !config.MergeEnabled.IsUnknown() && config.MergeWindowHours.ValueInt64() > maxMergeWindowHours {
		resp.Diagnostics.AddAttributeError(
			path.Root("merge_window_hours"),
			"Invalid Merge Window",
			fmt.Sprintf("Attribute \"merge_window_hours\" must be at most %d while \"merge_enabled\" is true.", maxMergeWindowHours),
		)
	}
	resp.Diagnostics.Append(validateServiceNowConfig(ctx, config)...)
}

func (r *ResponsePlanResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "Response Plan", "sreagent_response_plan")
}

func (r *ResponsePlanResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ResponsePlanResourceModel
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

	tflog.Debug(ctx, "Creating SRE Agent response plan", map[string]any{"name": name})

	created, err := r.client.CreateResponsePlan(ctx, name, props)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("name"),
				"Response Plan Already Exists",
				fmt.Sprintf("A response plan named %q already exists on this SRE Agent. Import it into Terraform state instead of creating a duplicate (for example: `terraform import sreagent_response_plan.<resource_name> %s`).", name, name),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Create Response Plan",
			err.Error(),
		)
		return
	}

	state, diags := fromAPIEnvelope(ctx, created, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ResponsePlanResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ResponsePlanResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent response plan", map[string]any{"name": name})

	env, err := r.client.GetResponsePlan(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddWarning(
				"Response Plan Not Found",
				fmt.Sprintf("Response plan %q was deleted outside Terraform and will be removed from state.", name),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Response Plan",
			err.Error(),
		)
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, "Response Plan", "sreagent_response_plan", name, env.Properties.Detail()) {
		return
	}

	refreshed, diags := fromAPIEnvelope(ctx, env, state)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *ResponsePlanResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan ResponsePlanResourceModel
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

	tflog.Debug(ctx, "Updating SRE Agent response plan", map[string]any{"name": name})

	updated, err := r.client.UpdateResponsePlan(ctx, name, props)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Update Response Plan",
			err.Error(),
		)
		return
	}

	newState, diags := fromAPIEnvelope(ctx, updated, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *ResponsePlanResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ResponsePlanResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "Response Plan", name) {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent response plan", map[string]any{"name": name})

	if err := r.client.DeleteResponsePlan(ctx, name); err != nil {
		resp.Diagnostics.AddError(
			"Unable to Delete Response Plan",
			err.Error(),
		)
		return
	}
}

func (r *ResponsePlanResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validators.ValidateExtensionName(req.ID, "response plan"); err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}
