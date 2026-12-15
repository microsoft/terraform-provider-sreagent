// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package scheduled_task

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

var (
	_ resource.Resource                   = (*ScheduledTaskResource)(nil)
	_ resource.ResourceWithConfigure      = (*ScheduledTaskResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*ScheduledTaskResource)(nil)
	_ resource.ResourceWithValidateConfig = (*ScheduledTaskResource)(nil)
	_ resource.ResourceWithImportState    = (*ScheduledTaskResource)(nil)
)

// ScheduledTaskResource manages sreagent_scheduled_task resources on the SRE Agent data plane.
type ScheduledTaskResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_scheduled_task resource.
func NewResource() resource.Resource {
	return &ScheduledTaskResource{}
}

func (r *ScheduledTaskResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_scheduled_task"
}

func (r *ScheduledTaskResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = scheduledTaskResourceSchema()
}

func (r *ScheduledTaskResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *ScheduledTaskResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config ScheduledTaskResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	startKnown := !config.StartTime.IsNull() && !config.StartTime.IsUnknown()
	endKnown := !config.EndTime.IsNull() && !config.EndTime.IsUnknown()
	if startKnown && endKnown {
		startTime, errStart := time.Parse(time.RFC3339Nano, config.StartTime.ValueString())
		endTime, errEnd := time.Parse(time.RFC3339Nano, config.EndTime.ValueString())
		if errStart == nil && errEnd == nil && !endTime.After(startTime) {
			resp.Diagnostics.AddAttributeError(
				path.Root("end_time"),
				"Invalid Time Window",
				fmt.Sprintf(`Attribute "end_time" (%s) must be strictly after "start_time" (%s).`, config.EndTime.ValueString(), config.StartTime.ValueString()),
			)
		}
	}
}

func (r *ScheduledTaskResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "Scheduled Task", "sreagent_scheduled_task")
}

func (r *ScheduledTaskResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ScheduledTaskResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	props := toAPIProperties(plan, true)

	tflog.Debug(ctx, "Creating SRE Agent scheduled task", map[string]any{"name": name})

	created, err := r.client.CreateScheduledTask(ctx, name, props)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("name"),
				"Scheduled Task Already Exists",
				fmt.Sprintf("A scheduled task named %q already exists on this SRE Agent. Import it into Terraform state instead of creating a duplicate (for example: `terraform import sreagent_scheduled_task.<resource_name> %s`).", name, name),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Create Scheduled Task",
			err.Error(),
		)
		return
	}

	state := fromAPIEnvelope(created, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *ScheduledTaskResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ScheduledTaskResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent scheduled task", map[string]any{"name": name})

	env, err := r.client.GetScheduledTask(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddWarning(
				"Scheduled Task Not Found",
				fmt.Sprintf("Scheduled task %q was deleted outside Terraform and will be removed from state.", name),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Scheduled Task",
			err.Error(),
		)
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, "Scheduled Task", "sreagent_scheduled_task", name, env.Properties.Detail()) {
		return
	}

	refreshed := fromAPIEnvelope(env, state)
	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *ScheduledTaskResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan ScheduledTaskResourceModel
	var state ScheduledTaskResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := plan.Name.ValueString()
	props := toAPIProperties(plan, !plan.Enabled.Equal(state.Enabled))

	tflog.Debug(ctx, "Updating SRE Agent scheduled task", map[string]any{"name": name})

	updated, err := r.client.UpdateScheduledTask(ctx, name, props)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Update Scheduled Task",
			err.Error(),
		)
		return
	}

	newState := fromAPIEnvelope(updated, plan)
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *ScheduledTaskResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ScheduledTaskResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "Scheduled Task", name) {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent scheduled task", map[string]any{"name": name})

	if err := r.client.DeleteScheduledTask(ctx, name); err != nil {
		resp.Diagnostics.AddError(
			"Unable to Delete Scheduled Task",
			err.Error(),
		)
		return
	}
}

func (r *ScheduledTaskResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validators.ValidateExtensionName(req.ID, "scheduled task"); err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}
