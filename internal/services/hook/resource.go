// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package hook

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

var (
	_ resource.Resource                   = (*HookResource)(nil)
	_ resource.ResourceWithConfigure      = (*HookResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*HookResource)(nil)
	_ resource.ResourceWithValidateConfig = (*HookResource)(nil)
	_ resource.ResourceWithImportState    = (*HookResource)(nil)
)

// HookResource manages sreagent_hook resources on the SRE Agent data plane.
type HookResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_hook resource.
func NewResource() resource.Resource {
	return &HookResource{}
}

func (r *HookResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hook"
}

func (r *HookResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = hookResourceSchema()
}

func (r *HookResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *HookResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config HookResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	hookTypeKnown := !config.Type.IsNull() && !config.Type.IsUnknown()
	eventTypeKnown := !config.EventType.IsNull() && !config.EventType.IsUnknown()
	promptSet := !config.Prompt.IsNull() && !config.Prompt.IsUnknown()
	commandSet := !config.Command.IsNull() && !config.Command.IsUnknown()
	scriptSet := !config.Script.IsNull() && !config.Script.IsUnknown()

	if hookTypeKnown {
		switch config.Type.ValueString() {
		case "prompt":
			if config.Prompt.IsNull() {
				resp.Diagnostics.AddAttributeError(
					path.Root("prompt"),
					"Missing Prompt for Prompt Hook",
					`Attribute "prompt" is required when "type" is "prompt".`,
				)
			}
			if commandSet {
				resp.Diagnostics.AddAttributeError(
					path.Root("command"),
					"Unexpected Command on Prompt Hook",
					`Attribute "command" cannot be set when "type" is "prompt". Set "type" to "command" or remove "command".`,
				)
			}
			if scriptSet {
				resp.Diagnostics.AddAttributeError(
					path.Root("script"),
					"Unexpected Script on Prompt Hook",
					`Attribute "script" cannot be set when "type" is "prompt". Set "type" to "command" or remove "script".`,
				)
			}
		case "command":
			if promptSet {
				resp.Diagnostics.AddAttributeError(
					path.Root("prompt"),
					"Unexpected Prompt on Command Hook",
					`Attribute "prompt" cannot be set when "type" is "command". Set "type" to "prompt" or remove "prompt".`,
				)
			}
			if !config.Command.IsUnknown() && !config.Script.IsUnknown() {
				if config.Command.IsNull() && config.Script.IsNull() {
					resp.Diagnostics.AddError(
						"Missing Command or Script for Command Hook",
						`Command hooks (type = "command") require either "command" or "script" to be set.`,
					)
				}
				if commandSet && scriptSet {
					resp.Diagnostics.AddError(
						"Conflicting Command and Script",
						`Cannot specify both "command" and "script" on a command hook. Set only one of them.`,
					)
				}
			}
		}
	}

	if scriptSet && !hasValidHookScriptShebang(config.Script.ValueString()) {
		resp.Diagnostics.AddAttributeError(
			path.Root("script"),
			"Invalid Hook Script Shebang",
			`Attribute "script" must start with a supported shebang line: "#!/bin/bash" or "#!/usr/bin/env python3".`,
		)
	}

	if eventTypeKnown {
		eventType := config.EventType.ValueString()
		if (eventType == "PreToolUse" || eventType == "PostToolUse") && config.Matcher.IsNull() {
			resp.Diagnostics.AddAttributeError(
				path.Root("matcher"),
				fmt.Sprintf("Missing Matcher for %s Hook", eventType),
				fmt.Sprintf(`Attribute "matcher" is required when "event_type" is %q, because the hook never runs without it. Set it to a tool-name regular expression (for example "RunInTerminal") or "*" to match all tools.`, eventType),
			)
		}
		if eventType != "Stop" && !config.MaxRejections.IsNull() && !config.MaxRejections.IsUnknown() {
			resp.Diagnostics.AddAttributeError(
				path.Root("max_rejections"),
				"Invalid max_rejections for Event Type",
				fmt.Sprintf(`Attribute "max_rejections" is only applicable when "event_type" is "Stop" (got %q).`, eventType),
			)
		}
		if eventType != "Start" && !config.Sources.IsNull() && !config.Sources.IsUnknown() {
			resp.Diagnostics.AddAttributeError(
				path.Root("sources"),
				"Invalid sources for Event Type",
				fmt.Sprintf(`Attribute "sources" is only applicable when "event_type" is "Start" (got %q).`, eventType),
			)
		}
	}
}

func hasValidHookScriptShebang(script string) bool {
	firstLine := strings.SplitN(script, "\n", 2)[0]
	firstLine = strings.TrimRight(firstLine, "\r")
	return firstLine == "#!/bin/bash" || firstLine == "#!/usr/bin/env python3"
}

func (r *HookResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "Hook", "sreagent_hook")
}

func (r *HookResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan HookResourceModel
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

	tflog.Debug(ctx, "Creating SRE Agent hook", map[string]any{"name": name})

	created, err := r.client.CreateHook(ctx, name, props)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("name"),
				"Hook Already Exists",
				fmt.Sprintf("A hook named %q already exists on this SRE Agent. Import it into Terraform state instead of creating a duplicate (for example: `terraform import sreagent_hook.<resource_name> %s`).", name, name),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Create Hook",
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

func (r *HookResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state HookResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent hook", map[string]any{"name": name})

	env, err := r.client.GetHook(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddWarning(
				"Hook Not Found",
				fmt.Sprintf("Hook %q was deleted outside Terraform and will be removed from state.", name),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Hook",
			err.Error(),
		)
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, "Hook", "sreagent_hook", name, env.Properties.Detail()) {
		return
	}

	refreshed, d := fromAPIEnvelope(ctx, env, state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *HookResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan HookResourceModel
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

	tflog.Debug(ctx, "Updating SRE Agent hook", map[string]any{"name": name})

	updated, err := r.client.UpdateHook(ctx, name, props)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Update Hook",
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

func (r *HookResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state HookResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "Hook", name) {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent hook", map[string]any{"name": name})

	if err := r.client.DeleteHook(ctx, name); err != nil {
		resp.Diagnostics.AddError(
			"Unable to Delete Hook",
			err.Error(),
		)
		return
	}
}

func (r *HookResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validators.ValidateStrictName(req.ID, "hook"); err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}
