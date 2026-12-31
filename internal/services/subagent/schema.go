// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package subagent

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/float64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/boolplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

const (
	minInstructionsLength             = 50
	maxInstructionsLength             = 60000
	maxHandoffDescriptionLength       = 500
	defaultHookTimeout          int64 = 30
	minHookTimeout              int64 = 1
	minHookMaxRejections        int64 = 1
	maxHookMaxRejections        int64 = 25
)

func subagentNameValidators() []validator.String {
	return []validator.String{
		validators.StrictName("subagent"),
	}
}

func nonBlankStringSetValidators() []validator.Set {
	return []validator.Set{
		setvalidator.ValueStringsAre(validators.NonBlankString()),
	}
}

func subagentHookEntryResourceAttributes() map[string]rschema.Attribute {
	return map[string]rschema.Attribute{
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
			MarkdownDescription: "Tool-name regular expression (for example `RunAzCli.*`) or `*` to match all tools. Required for `post_tool_use` hooks.",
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
			MarkdownDescription: "Maximum number of times a `stop` hook may reject completion (between `1` and `25`). Only applicable inside `hooks.stop`.",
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
			MarkdownDescription: "Unordered set of trigger sources that activate the hook (for example `Incident`, `Portal`, `ScheduledTask`, `HttpTrigger`, `Teams`, or `Slack`). Only applicable inside `hooks.start`.",
			Validators:          nonBlankStringSetValidators(),
		},
	}
}

func subagentResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version:             0,
		MarkdownDescription: "Manages a custom subagent on an Azure SRE Agent data-plane instance.",
		Attributes: map[string]rschema.Attribute{
			"name": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Unique subagent identifier used in the data-plane API path. Must contain 1 to 128 letters, digits, underscores, or hyphens. Subagent names are matched case-insensitively server-side, so use lowercase canonical names to avoid replace diffs after import. Changing this forces a new subagent to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: subagentNameValidators(),
			},
			"instructions": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "System instructions defining the subagent's role, scope, and workflow. Must be non-blank and between 50 and 60,000 characters long.",
				Validators: []validator.String{
					stringvalidator.UTF8LengthBetween(minInstructionsLength, maxInstructionsLength),
					validators.NonBlankString(),
				},
			},
			"handoff_description": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Concise description explaining to the main agent when to delegate work to this subagent. At most 500 characters.",
				Validators: []validator.String{
					stringvalidator.UTF8LengthAtMost(maxHandoffDescriptionLength),
					validators.NonBlankString(),
				},
			},
			"tools": rschema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Unordered set of built-in or custom tool names enabled for the subagent (for example `RunAzCliReadCommands`). The agent ignores a name it does not recognize and does not report an error.",
				Validators:          nonBlankStringSetValidators(),
			},
			"mcp_tools": rschema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Unordered set of MCP tool names enabled for the subagent. A tool from `sreagent_mcp_server` is named `<server name>_<tool name>`.",
				Validators:          nonBlankStringSetValidators(),
			},
			"common_tools": rschema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Unordered set of common tools list names enabled for the subagent (for example `RCAAgentTools`). Each value names a list of tools, so put individual tool names in `tools`. The server rejects a list that does not exist.",
				Validators:          nonBlankStringSetValidators(),
			},
			"common_prompts": rschema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Unordered set of common prompt names (`sreagent_common_prompt.name`) attached to the subagent. Referenced prompts must exist before creating or updating the subagent.",
				Validators:          nonBlankStringSetValidators(),
			},
			"connectors": rschema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Unordered set of connector names enabled for the subagent.",
				Validators:          nonBlankStringSetValidators(),
			},
			"allowed_skills": rschema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Unordered set of skill names (`sreagent_skill.name`) that this subagent is permitted to use.",
				Validators:          nonBlankStringSetValidators(),
			},
			"allow_parallel_tool_calls": rschema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Whether the subagent may invoke multiple tools in parallel. When omitted, adopts the server default.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"allow_as_subagent": rschema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Whether this agent can be invoked as a subagent. When omitted, adopts the server default.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"allow_as_top_level_agent": rschema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Whether this agent can be invoked as a top-level agent. When omitted, adopts the server default.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"enable_skills": rschema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Whether skills are enabled for this subagent. When omitted, adopts the server default.",
				PlanModifiers: []planmodifier.Bool{
					boolplanmodifier.UseStateForUnknown(),
				},
			},
			"llm_model_name": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional LLM model name override for the subagent.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"temperature": rschema.Float64Attribute{
				Optional:            true,
				MarkdownDescription: "Optional sampling temperature override for the subagent (between `0` and `2`).",
				Validators: []validator.Float64{
					float64validator.Between(0.0, 2.0),
				},
			},
			"hooks": rschema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Optional per-subagent lifecycle hooks grouped by event (`start`, `pre_tool_use`, `post_tool_use`, and `stop`). Entries within each event execute in list order. Omit to clear all subagent hooks.",
				Attributes: map[string]rschema.Attribute{
					"start": rschema.ListNestedAttribute{
						Optional:            true,
						MarkdownDescription: "Ordered list of `Start` hooks executed when this subagent begins a session.",
						NestedObject: rschema.NestedAttributeObject{
							Attributes: subagentHookEntryResourceAttributes(),
						},
					},
					"pre_tool_use": rschema.ListNestedAttribute{
						Optional:            true,
						MarkdownDescription: "Ordered list of `PreToolUse` hooks executed before this subagent invokes a tool. Each entry requires `matcher`.",
						NestedObject: rschema.NestedAttributeObject{
							Attributes: subagentHookEntryResourceAttributes(),
						},
					},
					"post_tool_use": rschema.ListNestedAttribute{
						Optional:            true,
						MarkdownDescription: "Ordered list of `PostToolUse` hooks executed after this subagent invokes a tool. Each entry requires `matcher`.",
						NestedObject: rschema.NestedAttributeObject{
							Attributes: subagentHookEntryResourceAttributes(),
						},
					},
					"stop": rschema.ListNestedAttribute{
						Optional:            true,
						MarkdownDescription: "Ordered list of `Stop` hooks executed before this subagent completes a turn.",
						NestedObject: rschema.NestedAttributeObject{
							Attributes: subagentHookEntryResourceAttributes(),
						},
					},
				},
			},
		},
	}
}
