// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package subagent

import (
	"context"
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
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

var (
	_ resource.Resource                   = (*SubagentResource)(nil)
	_ resource.ResourceWithConfigure      = (*SubagentResource)(nil)
	_ resource.ResourceWithImportState    = (*SubagentResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*SubagentResource)(nil)
	_ resource.ResourceWithValidateConfig = (*SubagentResource)(nil)
)

// SubagentResource manages sreagent_subagent resources on the SRE Agent data plane.
type SubagentResource struct {
	client *client.Client
}

// NewResource constructs the sreagent_subagent resource.
func NewResource() resource.Resource {
	return &SubagentResource{}
}

func (r *SubagentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_subagent"
}

func (r *SubagentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = subagentResourceSchema()
}

func (r *SubagentResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Resource", &resp.Diagnostics); c != nil {
		r.client = c
	}
}

func (r *SubagentResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var config SubagentResourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if config.Hooks.IsNull() || config.Hooks.IsUnknown() {
		return
	}

	var hooksModel SubagentHooksModel
	resp.Diagnostics.Append(config.Hooks.As(ctx, &hooksModel, basetypes.ObjectAsOptions{})...)
	if resp.Diagnostics.HasError() {
		return
	}

	events := []struct {
		attrName  string
		eventType string
		entries   types.List
	}{
		{attrName: "start", eventType: "Start", entries: hooksModel.Start},
		{attrName: "pre_tool_use", eventType: "PreToolUse", entries: hooksModel.PreToolUse},
		{attrName: "post_tool_use", eventType: "PostToolUse", entries: hooksModel.PostToolUse},
		{attrName: "stop", eventType: "Stop", entries: hooksModel.Stop},
	}

	for _, ev := range events {
		validateSubagentHookEntries(ctx, ev.attrName, ev.eventType, ev.entries, &resp.Diagnostics)
	}
}

func validateSubagentHookEntries(
	ctx context.Context,
	attrName string,
	eventType string,
	entries types.List,
	diags *diag.Diagnostics,
) {
	if entries.IsNull() || entries.IsUnknown() {
		return
	}

	for i, elem := range entries.Elements() {
		obj, ok := elem.(types.Object)
		if !ok || obj.IsNull() || obj.IsUnknown() {
			continue
		}

		var entry SubagentHookEntryModel
		d := obj.As(ctx, &entry, basetypes.ObjectAsOptions{})
		diags.Append(d...)
		if d.HasError() {
			continue
		}

		entryPath := path.Root("hooks").AtName(attrName).AtListIndex(i)
		hookTypeKnown := !entry.Type.IsNull() && !entry.Type.IsUnknown()
		promptSet := !entry.Prompt.IsNull() && !entry.Prompt.IsUnknown()
		commandSet := !entry.Command.IsNull() && !entry.Command.IsUnknown()
		scriptSet := !entry.Script.IsNull() && !entry.Script.IsUnknown()

		if hookTypeKnown {
			switch entry.Type.ValueString() {
			case "prompt":
				if entry.Prompt.IsNull() {
					diags.AddAttributeError(
						entryPath.AtName("prompt"),
						"Missing Prompt for Prompt Hook",
						`Attribute "prompt" is required when "type" is "prompt".`,
					)
				}
				if commandSet {
					diags.AddAttributeError(
						entryPath.AtName("command"),
						"Unexpected Command on Prompt Hook",
						`Attribute "command" cannot be set when "type" is "prompt". Set "type" to "command" or remove "command".`,
					)
				}
				if scriptSet {
					diags.AddAttributeError(
						entryPath.AtName("script"),
						"Unexpected Script on Prompt Hook",
						`Attribute "script" cannot be set when "type" is "prompt". Set "type" to "command" or remove "script".`,
					)
				}
			case "command":
				if promptSet {
					diags.AddAttributeError(
						entryPath.AtName("prompt"),
						"Unexpected Prompt on Command Hook",
						`Attribute "prompt" cannot be set when "type" is "command". Set "type" to "prompt" or remove "prompt".`,
					)
				}
				if !entry.Command.IsUnknown() && !entry.Script.IsUnknown() {
					if entry.Command.IsNull() && entry.Script.IsNull() {
						diags.AddAttributeError(
							entryPath,
							"Missing Command or Script for Command Hook",
							`Command hooks (type = "command") require either "command" or "script" to be set.`,
						)
					}
					if commandSet && scriptSet {
						diags.AddAttributeError(
							entryPath,
							"Conflicting Command and Script",
							`Cannot specify both "command" and "script" on a command hook. Set only one of them.`,
						)
					}
				}
			}
		}

		if scriptSet && !hasValidHookScriptShebang(entry.Script.ValueString()) {
			diags.AddAttributeError(
				entryPath.AtName("script"),
				"Invalid Hook Script Shebang",
				`Attribute "script" must start with a supported shebang line: "#!/bin/bash" or "#!/usr/bin/env python3".`,
			)
		}

		if (eventType == "PreToolUse" || eventType == "PostToolUse") && entry.Matcher.IsNull() {
			diags.AddAttributeError(
				entryPath.AtName("matcher"),
				fmt.Sprintf("Missing Matcher for %s Hook", eventType),
				fmt.Sprintf(`Attribute "matcher" is required on hooks.%s entries, because the hook never runs without it. Set it to a tool-name regular expression (for example "RunAzCli.*") or "*" to match all tools.`, attrName),
			)
		}
		if eventType != "Stop" && !entry.MaxRejections.IsNull() && !entry.MaxRejections.IsUnknown() {
			diags.AddAttributeError(
				entryPath.AtName("max_rejections"),
				"Invalid max_rejections for Hook Event",
				fmt.Sprintf(`Attribute "max_rejections" is only applicable inside hooks.stop (found under hooks.%s).`, attrName),
			)
		}
		if eventType != "Start" && !entry.Sources.IsNull() && !entry.Sources.IsUnknown() {
			diags.AddAttributeError(
				entryPath.AtName("sources"),
				"Invalid sources for Hook Event",
				fmt.Sprintf(`Attribute "sources" is only applicable inside hooks.start (found under hooks.%s).`, attrName),
			)
		}
	}
}

func hasValidHookScriptShebang(script string) bool {
	firstLine := strings.SplitN(script, "\n", 2)[0]
	firstLine = strings.TrimRight(firstLine, "\r")
	return firstLine == "#!/bin/bash" || firstLine == "#!/usr/bin/env python3"
}

func (r *SubagentResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	providerdata.CheckExternalOwnershipModifyPlan(ctx, req, resp, "Subagent", "sreagent_subagent")
}

func (r *SubagentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan SubagentResourceModel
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

	tflog.Debug(ctx, "Creating SRE Agent subagent", map[string]any{"name": name})

	created, err := r.client.CreateSubagent(ctx, name, props)
	if err != nil {
		if client.IsAlreadyExists(err) {
			resp.Diagnostics.AddAttributeError(
				path.Root("name"),
				"Subagent Already Exists",
				fmt.Sprintf("A subagent named %q already exists on this SRE Agent. Import it into Terraform state instead of creating a duplicate (for example: `terraform import sreagent_subagent.<resource_name> %s`).", name, name),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Create Subagent",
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

func (r *SubagentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state SubagentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent subagent", map[string]any{"name": name})

	env, err := r.client.GetSubagent(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddWarning(
				"Subagent Not Found",
				fmt.Sprintf("Subagent %q was deleted outside Terraform and will be removed from state.", name),
			)
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Subagent",
			err.Error(),
		)
		return
	}

	if providerdata.HandleExternalOwnershipRead(ctx, resp.Private, &resp.Diagnostics, "Subagent", "sreagent_subagent", name, env.Properties.Detail()) {
		return
	}

	refreshed, d := fromAPIEnvelope(ctx, env, state)
	resp.Diagnostics.Append(d...)
	if resp.Diagnostics.HasError() {
		return
	}

	resp.Diagnostics.Append(resp.State.Set(ctx, &refreshed)...)
}

func (r *SubagentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan SubagentResourceModel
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

	tflog.Debug(ctx, "Updating SRE Agent subagent", map[string]any{"name": name})

	updated, err := r.client.UpdateSubagent(ctx, name, props)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Update Subagent",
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

func (r *SubagentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state SubagentResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := state.Name.ValueString()
	if providerdata.SkipDeleteIfExternallyOwned(ctx, req, resp, "Subagent", name) {
		return
	}

	tflog.Debug(ctx, "Deleting SRE Agent subagent", map[string]any{"name": name})

	if err := r.client.DeleteSubagent(ctx, name); err != nil {
		resp.Diagnostics.AddError(
			"Unable to Delete Subagent",
			err.Error(),
		)
		return
	}
}

func (r *SubagentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	if err := validators.ValidateStrictName(req.ID, "subagent"); err != nil {
		resp.Diagnostics.AddError(
			"Invalid Import ID",
			err.Error(),
		)
		return
	}

	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("name"), req.ID)...)
}
