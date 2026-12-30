// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package hook

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

const (
	defaultHookActivationMode       = "always"
	defaultHookTimeout        int64 = 30
	minHookTimeout            int64 = 1
	minHookMaxRejections      int64 = 1
	maxHookMaxRejections      int64 = 25
)

func hookNameValidators() []validator.String {
	return []validator.String{
		validators.StrictName("hook"),
	}
}

func hookResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version:             0,
		MarkdownDescription: "Manages a global lifecycle hook on an Azure SRE Agent data-plane instance. Changes require a role that can write agent configuration and approve agent actions, such as `SRE Agent Administrator`.",
		Attributes: map[string]rschema.Attribute{
			"name": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Unique hook identifier used in the data-plane API path. Must contain 1 to 128 letters, digits, underscores, or hyphens. Hook names are matched case-insensitively server-side, so use lowercase canonical names to avoid replace diffs after import. Changing this forces a new hook to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: hookNameValidators(),
			},
			"event_type": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Agent lifecycle event that triggers the hook. Must be one of `Start`, `PreToolUse`, `PostToolUse`, or `Stop`.",
				Validators: []validator.String{
					stringvalidator.OneOf("Start", "PreToolUse", "PostToolUse", "Stop"),
				},
			},
			"activation_mode": rschema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(defaultHookActivationMode),
				MarkdownDescription: "Controls whether the hook runs automatically (`always`) or on demand (`onDemand`). Defaults to `always`.",
				Validators: []validator.String{
					stringvalidator.OneOf("always", "onDemand"),
				},
			},
			"description": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional human-readable description of what the hook inspects or enforces.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"type": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Execution mode for the hook body. Must be `prompt` (LLM prompt evaluation) or `command` (shell command or inline script).",
				Validators: []validator.String{
					stringvalidator.OneOf("prompt", "command"),
				},
			},
			"prompt": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "LLM prompt evaluated when `type` is `prompt`. Required for prompt hooks and disallowed for command hooks.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"command": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Shell command executed when `type` is `command`. Mutually exclusive with `script` and disallowed for prompt hooks.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"script": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Inline script executed when `type` is `command`. Must begin with `#!/bin/bash` or `#!/usr/bin/env python3`. Mutually exclusive with `command` and disallowed for prompt hooks. Use `file(\"${path.module}/...\")` to load script files from disk.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"matcher": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Tool-name regular expression matched against the whole tool name (for example `RunInTerminal` or `RunInTerminal|RunAzCli.*`), or `*` to match all tools. Required when `event_type` is `PreToolUse` or `PostToolUse`. The SRE Agent accepts a pattern that matches no tool and never runs the hook, so check the tool name.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"fail_mode": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Behavior when the hook itself errors or times out (not the hook's allow/deny decision output). Must be `Allow` or `Block` (case-insensitive; server preserves configured casing).",
				Validators: []validator.String{
					stringvalidator.OneOfCaseInsensitive("Allow", "Block"),
				},
			},
			"timeout": rschema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(defaultHookTimeout),
				MarkdownDescription: "Execution timeout in seconds (must be at least `1`). Defaults to `30`.",
				Validators: []validator.Int64{
					int64validator.AtLeast(minHookTimeout),
				},
			},
			"max_rejections": rschema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Maximum number of times a `Stop` hook may reject completion (between `1` and `25`). Only applicable when `event_type` is `Stop`.",
				Validators: []validator.Int64{
					int64validator.Between(minHookMaxRejections, maxHookMaxRejections),
				},
			},
			"model": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional LLM model name override for hook evaluation.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"sources": rschema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Unordered set of trigger sources that activate the hook (for example `Incident`, `Portal`, `ScheduledTask`, `HttpTrigger`, `Teams`, or `Slack`). Only applicable when `event_type` is `Start`.",
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(validators.NonBlankString()),
				},
			},
		},
	}
}
