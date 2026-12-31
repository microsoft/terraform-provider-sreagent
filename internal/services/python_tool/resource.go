// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package python_tool

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

var (
	_ resource.Resource                   = (*PythonToolResource)(nil)
	_ resource.ResourceWithConfigure      = (*PythonToolResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*PythonToolResource)(nil)
	_ resource.ResourceWithValidateConfig = (*PythonToolResource)(nil)
	_ resource.ResourceWithImportState    = (*PythonToolResource)(nil)
)

var mainFunctionPattern = regexp.MustCompile(`(?m)^(async\s+)?def\s+main\s*\(`)

// PythonToolResource manages sreagent_python_tool resources on the SRE Agent data plane.
type PythonToolResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_python_tool resource.
func NewResource() resource.Resource {
	return &PythonToolResource{}
}

func (r *PythonToolResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_python_tool"
}

func (r *PythonToolResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = pythonToolResourceSchema()
}

func (r *PythonToolResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *PythonToolResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config PythonToolResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if !config.AuthScopes.IsNull() && !config.AuthScopes.IsUnknown() && len(config.AuthScopes.Elements()) > 0 {
		authDisabled := config.AuthEnabled.IsNull() || (!config.AuthEnabled.IsUnknown() && !config.AuthEnabled.ValueBool())
		if authDisabled {
			resp.Diagnostics.AddAttributeError(
				path.Root("auth_scopes"),
				"Invalid auth_scopes Without auth_enabled",
				`Attribute "auth_scopes" cannot be non-empty unless "auth_enabled" is set to true.`,
			)
		}
	}

	if !config.TimeoutSeconds.IsNull() && !config.TimeoutSeconds.IsUnknown() {
		if timeout := config.TimeoutSeconds.ValueInt64(); timeout < minEffectiveTimeoutSeconds || timeout > maxEffectiveTimeoutSeconds {
			resp.Diagnostics.AddAttributeWarning(
				path.Root("timeout_seconds"),
				"Timeout Outside the Supported Range",
				fmt.Sprintf("The agent stores %d but runs the tool with a timeout between %d and %d seconds.", timeout, minEffectiveTimeoutSeconds, maxEffectiveTimeoutSeconds),
			)
		}
	}

	if !config.FunctionCode.IsNull() && !config.FunctionCode.IsUnknown() && !mainFunctionPattern.MatchString(config.FunctionCode.ValueString()) {
		resp.Diagnostics.AddAttributeWarning(
			path.Root("function_code"),
			"No main Function Found",
			"The agent calls a function named `main`. It accepts this code, but the tool fails when it runs unless the code defines `main`.",
		)
	}
}

func (r *PythonToolResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "Python Tool", "sreagent_python_tool")
}

func (r *PythonToolResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan PythonToolResourceModel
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

	tflog.Debug(ctx, "Creating SRE Agent Python tool", map[string]any{"name": name})

	created, err := r.client.CreateTool(ctx, name, props)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("name"),
				"Tool Already Exists",
				fmt.Sprintf("A tool named %q already exists on this SRE Agent (all tool types share the /api/v2/extendedAgent/tools namespace). Choose another name, or if it is a PythonFunctionTool import it into Terraform state (for example: `terraform import sreagent_python_tool.<resource_name> %s`).", name, name),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Create Python Tool",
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

func (r *PythonToolResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state PythonToolResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent Python tool", map[string]any{"name": name})

	env, err := r.client.GetTool(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddWarning(
				"Python Tool Not Found",
				fmt.Sprintf("Python tool %q was deleted outside Terraform and will be removed from state.", name),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Python Tool",
			err.Error(),
		)
		return
	}

	if !client.IsPythonToolType(env.Properties.Type) {
		resp.Diagnostics.AddError(
			"Tool Type Mismatch",
			fmt.Sprintf("Tool %q has type %q, expected %q. Use the matching Terraform resource for that tool type instead of sreagent_python_tool.", name, env.Properties.Type, client.ToolTypePythonFunction),
		)
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, "Python Tool", "sreagent_python_tool", name, env.Properties.Detail()) {
		return
	}

	refreshed, d := fromAPIEnvelope(ctx, env, state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *PythonToolResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan PythonToolResourceModel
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

	tflog.Debug(ctx, "Updating SRE Agent Python tool", map[string]any{"name": name})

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
			"Unable to Update Python Tool",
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

func (r *PythonToolResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state PythonToolResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "Python Tool", name) {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent Python tool", map[string]any{"name": name})

	if err := r.client.DeleteTool(ctx, name); err != nil {
		resp.Diagnostics.AddError(
			"Unable to Delete Python Tool",
			err.Error(),
		)
		return
	}
}

func (r *PythonToolResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validators.ValidateStrictName(req.ID, "python tool"); err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}
