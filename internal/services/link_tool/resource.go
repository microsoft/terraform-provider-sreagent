// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package link_tool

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
	_ resource.Resource                   = (*LinkToolResource)(nil)
	_ resource.ResourceWithConfigure      = (*LinkToolResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*LinkToolResource)(nil)
	_ resource.ResourceWithValidateConfig = (*LinkToolResource)(nil)
	_ resource.ResourceWithImportState    = (*LinkToolResource)(nil)
)

// LinkToolResource manages sreagent_link_tool resources on the SRE Agent data plane.
type LinkToolResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_link_tool resource.
func NewResource() resource.Resource {
	return &LinkToolResource{}
}

func (r *LinkToolResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_link_tool"
}

func (r *LinkToolResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = linkToolResourceSchema()
}

func (r *LinkToolResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *LinkToolResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config LinkToolResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if config.Parameters.IsNull() || config.Parameters.IsUnknown() {
		return
	}

	var params []LinkToolParameterModel
	resp.Diagnostics.Append(config.Parameters.ElementsAs(ctx, &params, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	seen := make(map[string]int, len(params))
	for i, p := range params {
		if p.Name.IsNull() || p.Name.IsUnknown() {
			continue
		}
		name := p.Name.ValueString()
		if prev, dup := seen[name]; dup {
			resp.Diagnostics.AddAttributeError(
				path.Root("parameters").AtListIndex(i).AtName("name"),
				"Duplicate Parameter Name",
				fmt.Sprintf("Parameter name %q is already defined at parameters[%d]. Parameter names must be unique within a tool.", name, prev),
			)
			continue
		}
		seen[name] = i
	}
}

func (r *LinkToolResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "Link Tool", "sreagent_link_tool")
}

func (r *LinkToolResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan LinkToolResourceModel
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

	tflog.Debug(ctx, "Creating SRE Agent link tool", map[string]any{"name": name})

	created, err := r.client.CreateTool(ctx, name, props)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("name"),
				"Tool Already Exists",
				fmt.Sprintf("A tool named %q already exists on this SRE Agent (all tool types share the /api/v2/extendedAgent/tools namespace). Choose another name, or if it is a LinkTool import it into Terraform state (for example: `terraform import sreagent_link_tool.<resource_name> %s`).", name, name),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Create Link Tool",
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

func (r *LinkToolResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state LinkToolResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent link tool", map[string]any{"name": name})

	env, err := r.client.GetTool(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddWarning(
				"Link Tool Not Found",
				fmt.Sprintf("Link tool %q was deleted outside Terraform and will be removed from state.", name),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Link Tool",
			err.Error(),
		)
		return
	}

	if !client.IsLinkToolType(env.Properties.Type) {
		resp.Diagnostics.AddError(
			"Tool Type Mismatch",
			fmt.Sprintf("Tool %q has type %q, expected %q. Use the matching Terraform resource for that tool type instead of sreagent_link_tool.", name, env.Properties.Type, client.ToolTypeLink),
		)
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, "Link Tool", "sreagent_link_tool", name, env.Properties.Detail()) {
		return
	}

	refreshed, d := fromAPIEnvelope(ctx, env, state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *LinkToolResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan LinkToolResourceModel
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

	tflog.Debug(ctx, "Updating SRE Agent link tool", map[string]any{"name": name})

	updated, err := r.client.UpdateTool(ctx, name, props)
	if err != nil {
		if client.IsToolTypeMismatch(err) {
			resp.Diagnostics.AddError(
				"Tool Type Mismatch",
				err.Error(),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Update Link Tool",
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

func (r *LinkToolResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state LinkToolResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "Link Tool", name) {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent link tool", map[string]any{"name": name})

	if err := r.client.DeleteTool(ctx, name); err != nil {
		resp.Diagnostics.AddError(
			"Unable to Delete Link Tool",
			err.Error(),
		)
		return
	}
}

func (r *LinkToolResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validators.ValidateExtensionName(req.ID, "link tool"); err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}
