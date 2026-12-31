// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package agent_settings

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
)

const importingPrivateKey = "agent_settings_importing"

var (
	_ resource.Resource                   = (*AgentSettingsResource)(nil)
	_ resource.ResourceWithConfigure      = (*AgentSettingsResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*AgentSettingsResource)(nil)
	_ resource.ResourceWithValidateConfig = (*AgentSettingsResource)(nil)
	_ resource.ResourceWithImportState    = (*AgentSettingsResource)(nil)
)

// AgentSettingsResource manages the singleton sreagent_agent_settings resource on the SRE Agent data plane.
type AgentSettingsResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_agent_settings resource.
func NewResource() resource.Resource {
	return &AgentSettingsResource{}
}

func (r *AgentSettingsResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_agent_settings"
}

func (r *AgentSettingsResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = agentSettingsResourceSchema()
}

func (r *AgentSettingsResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *AgentSettingsResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config AgentSettingsResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() || config.ToolPermissions.IsNull() || config.ToolPermissions.IsUnknown() {
		return
	}

	var permissions ToolPermissionsModel
	resp.Diagnostics.Append(config.ToolPermissions.As(ctx, &permissions, basetypes.ObjectAsOptions{})...)
	if resp.Diagnostics.HasError() {
		return
	}
	if total := len(permissions.Allow.Elements()) + len(permissions.Ask.Elements()) + len(permissions.Deny.Elements()); total > maxToolPermissionRules {
		resp.Diagnostics.AddAttributeError(
			path.Root("tool_permissions"),
			"Too Many Tool Permission Entries",
			fmt.Sprintf("The `allow`, `ask`, and `deny` lists hold %d entries in total, and the limit is %d.", total, maxToolPermissionRules),
		)
	}
}

func (r *AgentSettingsResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "Agent Settings", "sreagent_agent_settings")
}

func (r *AgentSettingsResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan AgentSettingsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	update, diags := toAPIUpdate(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Configuring singleton SRE Agent settings", map[string]any{"name": client.AgentSettingsSingletonName})

	existing, err := r.client.GetAgentSettings(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Read Existing Agent Settings",
			err.Error(),
		)
		return
	}

	if resetFields := omittedNonDefaultServerFields(plan, existing.Properties); len(resetFields) > 0 {
		resp.Diagnostics.AddWarning(
			"Existing Agent Settings Reset to Default",
			fmt.Sprintf(
				"Creating singleton sreagent_agent_settings resets the following attributes omitted from configuration that currently have non-default values on the agent: %s. To inspect or preserve existing settings before managing them in Terraform, run `terraform import sreagent_agent_settings.default default` first.",
				strings.Join(resetFields, ", "),
			),
		)
	}

	updated, err := r.client.UpdateAgentSettings(ctx, update)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Configure Agent Settings",
			err.Error(),
		)
		return
	}

	scoped, sd := r.patchScopedToolStatuses(ctx, plan)
	resp.Diagnostics.Append(sd...)
	if resp.Diagnostics.HasError() {
		return
	}

	state, d := fromAPIEnvelope(ctx, updated, plan, false, nil, scoped)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *AgentSettingsResource) patchScopedToolStatuses(ctx context.Context, plan AgentSettingsResourceModel) (scopedToolReadData, diag.Diagnostics) {
	var diags diag.Diagnostics
	var scoped scopedToolReadData

	mcpOverrides, d := boolMapToGo(ctx, plan.MCPToolStatuses)
	diags.Append(d...)
	customOverrides, d := boolMapToGo(ctx, plan.CustomToolStatuses)
	diags.Append(d...)
	if diags.HasError() {
		return scoped, diags
	}

	if len(mcpOverrides) > 0 {
		entries, err := r.client.PatchToolSettingsEnablement(ctx, client.ToolSettingsScopeMCP, mcpOverrides)
		if err != nil {
			diags.AddError("Unable to Configure MCP Tool Statuses", err.Error())
			return scoped, diags
		}
		scoped.mcpEntries = entries
	}
	if len(customOverrides) > 0 {
		entries, err := r.client.PatchToolSettingsEnablement(ctx, client.ToolSettingsScopeCustom, customOverrides)
		if err != nil {
			diags.AddError("Unable to Configure Custom Tool Statuses", err.Error())
			return scoped, diags
		}
		scoped.customEntries = entries
	}
	return scoped, diags
}

func omittedNonDefaultServerFields(plan AgentSettingsResourceModel, existing client.AgentSettingsProperties) []string {
	var reset []string
	if plan.CustomInstructions.IsNull() && existing.CustomInstructions != "" {
		reset = append(reset, "custom_instructions")
	}
	if plan.ToolPermissions.IsNull() && existing.ToolPermissions != nil &&
		(len(existing.ToolPermissions.Allow) > 0 || len(existing.ToolPermissions.Ask) > 0 || len(existing.ToolPermissions.Deny) > 0) {
		reset = append(reset, "tool_permissions")
	}
	if plan.ApprovalExpiration.IsNull() && existing.ApprovalExpirationSetting != nil && existing.ApprovalExpirationSetting.Enabled {
		reset = append(reset, "approval_expiration")
	}
	return reset
}

func (r *AgentSettingsResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state AgentSettingsResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	importing := false
	if req.Private != nil {
		rawImport, diags := req.Private.GetKey(ctx, importingPrivateKey)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		importing = len(rawImport) > 0
	}
	if importing && resp.Private != nil {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, importingPrivateKey, nil)...)
		if resp.Diagnostics.HasError() {
			return
		}
	}

	tflog.Debug(ctx, "Reading singleton SRE Agent settings", map[string]any{"name": client.AgentSettingsSingletonName})

	env, err := r.client.GetAgentSettings(ctx)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"Agent Settings Not Found",
				fmt.Sprintf("Singleton global settings %q returned HTTP 404 on endpoint %q. The singleton is kept in Terraform state so a transient 404 does not trigger a destructive recreate; verify the agent endpoint and retry.", client.AgentSettingsSingletonName, r.client.Endpoint()),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Agent Settings",
			err.Error(),
		)
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, "Agent Settings", "sreagent_agent_settings", client.AgentSettingsSingletonName, env.Properties.Detail()) {
		return
	}

	var defaults map[string]bool
	if !importing && missingToolStatus(state.ToolStatuses, env.Properties.ToolStatuses) {
		defaults, err = r.client.BuiltinToolDefaults(ctx)
		if client.IsNotFound(err) || errors.Is(err, client.ErrRouteUnavailable) {
			resp.Diagnostics.AddWarning("Built-in Tool Inventory Unavailable",
				"Terraform kept the previous status of tools missing from the settings response. It cannot detect resets to defaults on this agent.")
		} else if err != nil {
			resp.Diagnostics.AddError("Unable to Read Built-in Tool Inventory", err.Error())
			return
		}
	}

	var scoped scopedToolReadData
	if importing || !state.MCPToolStatuses.IsNull() {
		entries, d := r.readScopedToolStatus(ctx, client.ToolSettingsScopeMCP, "MCP", state.MCPToolStatuses, importing)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		scoped.mcpEntries = entries.entries
		scoped.mcpDefaults = entries.defaults
	}
	if importing || !state.CustomToolStatuses.IsNull() {
		entries, d := r.readScopedToolStatus(ctx, client.ToolSettingsScopeCustom, "Custom", state.CustomToolStatuses, importing)
		resp.Diagnostics.Append(d...)
		if resp.Diagnostics.HasError() {
			return
		}
		scoped.customEntries = entries.entries
		scoped.customDefaults = entries.defaults
	}

	refreshed, d := fromAPIEnvelope(ctx, env, state, importing, defaults, scoped)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

type singleScopeRead struct {
	entries  []client.StatusEntry
	defaults map[string]bool
}

func (r *AgentSettingsResource) readScopedToolStatus(
	ctx context.Context,
	scope, label string,
	tracked types.Map,
	importing bool,
) (singleScopeRead, diag.Diagnostics) {
	var diags diag.Diagnostics
	entries, err := r.client.GetToolSettingsOverrides(ctx, scope)
	if err != nil {
		if importing && (client.IsNotFound(err) || errors.Is(err, client.ErrRouteUnavailable)) {
			return singleScopeRead{}, diags
		}
		diags.AddError(fmt.Sprintf("Unable to Read %s Tool Statuses", label), err.Error())
		return singleScopeRead{}, diags
	}
	var defaults map[string]bool
	if !importing && missingToolStatus(tracked, entries) {
		defaults, err = r.client.ToolInventoryDefaults(ctx, scope)
		if client.IsNotFound(err) || errors.Is(err, client.ErrRouteUnavailable) {
			diags.AddWarning(
				fmt.Sprintf("%s Tool Inventory Unavailable", label),
				fmt.Sprintf("Terraform kept the previous status of %s tools missing from the settings response. It cannot detect resets to defaults on this agent.", strings.ToLower(label)),
			)
		} else if err != nil {
			diags.AddError(fmt.Sprintf("Unable to Read %s Tool Inventory", label), err.Error())
			return singleScopeRead{}, diags
		}
	}
	return singleScopeRead{entries: entries, defaults: defaults}, diags
}

func missingToolStatus(tracked types.Map, entries []client.StatusEntry) bool {
	overrides := make(map[string]bool, len(entries))
	for _, entry := range entries {
		overrides[strings.ToLower(entry.Name)] = true
	}
	for name := range tracked.Elements() {
		if !overrides[strings.ToLower(name)] {
			return true
		}
	}
	return false
}

func (r *AgentSettingsResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan AgentSettingsResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	update, diags := toAPIUpdate(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	tflog.Debug(ctx, "Updating singleton SRE Agent settings", map[string]any{"name": client.AgentSettingsSingletonName})

	updated, err := r.client.UpdateAgentSettings(ctx, update)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Update Agent Settings",
			err.Error(),
		)
		return
	}

	scoped, sd := r.patchScopedToolStatuses(ctx, plan)
	resp.Diagnostics.Append(sd...)
	if resp.Diagnostics.HasError() {
		return
	}

	newState, d := fromAPIEnvelope(ctx, updated, plan, false, nil, scoped)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
}

func (r *AgentSettingsResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "Agent Settings", client.AgentSettingsSingletonName) {
		return
	}

	tflog.Debug(ctx, "Removing singleton SRE Agent settings from state only (no remote DELETE route)", map[string]any{"name": client.AgentSettingsSingletonName})

	resp.Diagnostics.AddWarning(
		"Singleton Agent Settings Removed From State Only",
		"The Azure SRE Agent data plane does not provide a DELETE endpoint for singleton globalSettings/default. This resource has been removed from Terraform state while leaving the agent's current settings intact.",
	)
}

func (r *AgentSettingsResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if req.ID != client.AgentSettingsSingletonName {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			fmt.Sprintf("Singleton agent settings must be imported with ID %q (got %q). Example: `terraform import sreagent_agent_settings.default default`.", client.AgentSettingsSingletonName, req.ID),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), client.AgentSettingsSingletonName)...)
	if resp.Private != nil {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, importingPrivateKey, []byte("true"))...)
	}
}
