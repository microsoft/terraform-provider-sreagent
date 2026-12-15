// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package kusto_tool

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
	_ resource.Resource                   = (*KustoToolResource)(nil)
	_ resource.ResourceWithConfigure      = (*KustoToolResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*KustoToolResource)(nil)
	_ resource.ResourceWithValidateConfig = (*KustoToolResource)(nil)
	_ resource.ResourceWithImportState    = (*KustoToolResource)(nil)
)

// KustoToolResource manages sreagent_kusto_tool resources on the SRE Agent data plane.
type KustoToolResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_kusto_tool resource.
func NewResource() resource.Resource {
	return &KustoToolResource{}
}

func (r *KustoToolResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kusto_tool"
}

func (r *KustoToolResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = kustoToolResourceSchema()
}

func (r *KustoToolResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *KustoToolResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config KustoToolResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if config.Parameters.IsNull() || config.Parameters.IsUnknown() {
		return
	}

	var params []KustoToolParameterModel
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

func (r *KustoToolResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "Kusto Tool", "sreagent_kusto_tool")
}

func (r *KustoToolResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan KustoToolResourceModel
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

	tflog.Debug(ctx, "Creating SRE Agent Kusto tool", map[string]any{"name": name})

	created, err := r.client.CreateTool(ctx, name, props)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("name"),
				"Tool Already Exists",
				fmt.Sprintf("A tool named %q already exists on this SRE Agent (all tool types share the /api/v2/extendedAgent/tools namespace). Choose another name, or if it is a KustoTool import it into Terraform state (for example: `terraform import sreagent_kusto_tool.<resource_name> %s`).", name, name),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Create Kusto Tool",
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

func (r *KustoToolResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state KustoToolResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent Kusto tool", map[string]any{"name": name})

	env, err := r.client.GetTool(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddWarning(
				"Kusto Tool Not Found",
				fmt.Sprintf("Kusto tool %q was deleted outside Terraform and will be removed from state.", name),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Kusto Tool",
			err.Error(),
		)
		return
	}

	if !client.IsKustoToolType(env.Properties.Type) {
		resp.Diagnostics.AddError(
			"Tool Type Mismatch",
			fmt.Sprintf("Tool %q has type %q, expected %q. Use the matching Terraform resource for that tool type instead of sreagent_kusto_tool.", name, env.Properties.Type, client.ToolTypeKusto),
		)
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, "Kusto Tool", "sreagent_kusto_tool", name, env.Properties.Detail()) {
		return
	}

	refreshed, d := fromAPIEnvelope(ctx, env, state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *KustoToolResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan KustoToolResourceModel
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

	tflog.Debug(ctx, "Updating SRE Agent Kusto tool", map[string]any{"name": name})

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
			"Unable to Update Kusto Tool",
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

func (r *KustoToolResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state KustoToolResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "Kusto Tool", name) {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent Kusto tool", map[string]any{"name": name})

	if err := r.client.DeleteTool(ctx, name); err != nil {
		resp.Diagnostics.AddError(
			"Unable to Delete Kusto Tool",
			err.Error(),
		)
		return
	}
}

func (r *KustoToolResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validators.ValidateExtensionName(req.ID, "kusto tool"); err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}
