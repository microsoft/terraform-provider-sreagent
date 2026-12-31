// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package agent_settings

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

const (
	minApprovalExpirationMinutes int64 = 1
	maxApprovalExpirationMinutes int64 = 1440
	maxToolPermissionRules             = 1000
)

func nonBlankStringSetValidators() []validator.Set {
	return []validator.Set{
		setvalidator.ValueStringsAre(validators.NonBlankString()),
	}
}

func permissionPatternSetValidators() []validator.Set {
	return append(nonBlankStringSetValidators(), validators.CaseInsensitiveUniqueSet())
}

func nonBlankBoolMapValidators() []validator.Map {
	return []validator.Map{
		mapvalidator.KeysAre(validators.NonBlankString()),
	}
}

func agentSettingsResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version: 0,
		MarkdownDescription: "Manages the singleton `default` global settings on an Azure SRE Agent data-plane instance (`GET`/`PUT /api/v2/extendedAgent/globalSettings/default`).\n\n" +
			"Applying this resource requires a role that can write agent configuration and approve agent actions, such as `SRE Agent Administrator`.\n\n" +
			"Omitting `custom_instructions`, `tool_permissions`, or `approval_expiration` clears that setting on the agent, including a value set in the portal. Tool and skill status overrides that are not in the configuration are left alone.\n\n" +
			"Updates preserve unmodeled server properties and unmanaged status overrides. The agent has no `DELETE` route for these settings, so destroying this resource removes it from Terraform state with a warning and leaves the agent's live `default` settings intact.",
		Attributes: map[string]rschema.Attribute{
			"id": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Singleton settings identifier. Always `default`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"custom_instructions": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Agent-wide custom instructions applied across conversations (`properties.customInstructions`). At most 16,384 bytes, without `{{`, `}}`, or `<user-instruction>` tags. Omit to clear.",
				Validators: []validator.String{
					validators.NonBlankString(),
					validators.CustomInstructions(),
				},
			},
			"tool_permissions": rschema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Agent-wide tool execution permission lists (`allow`, `ask`, and `deny`). Each entry is a tool name or a pattern: a wildcard such as `Get*`, a tool with an argument pattern such as `RunInTerminal(git status)`, or an MCP tool. The three lists can hold at most 1,000 entries in total. The provider always sends all three arrays to the data plane, using empty lists for omitted categories. The agent keeps one set of these rules, so this attribute replaces rules added in the portal. Manage them in one place.",
				Attributes: map[string]rschema.Attribute{
					"allow": rschema.SetAttribute{
						ElementType:         types.StringType,
						Optional:            true,
						MarkdownDescription: "Unordered set of permission patterns for tools allowed to run without approval prompts.",
						Validators:          permissionPatternSetValidators(),
					},
					"ask": rschema.SetAttribute{
						ElementType:         types.StringType,
						Optional:            true,
						MarkdownDescription: "Unordered set of permission patterns for tools that require user approval before execution.",
						Validators:          permissionPatternSetValidators(),
					},
					"deny": rschema.SetAttribute{
						ElementType:         types.StringType,
						Optional:            true,
						MarkdownDescription: "Unordered set of permission patterns for tools denied from execution.",
						Validators:          permissionPatternSetValidators(),
					},
				},
			},
			"approval_expiration": rschema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Controls automatic expiration of pending tool-approval requests (`properties.approvalExpirationSetting`).",
				Attributes: map[string]rschema.Attribute{
					"enabled": rschema.BoolAttribute{
						Required:            true,
						MarkdownDescription: "Whether pending tool-approval requests expire automatically.",
					},
					"expiration_in_minutes": rschema.Int64Attribute{
						Optional:            true,
						MarkdownDescription: "Number of minutes before a pending approval request expires (`approvalExpirationInMinutes`). Must be from `1` to `1440` when set.",
						Validators: []validator.Int64{
							int64validator.Between(minApprovalExpirationMinutes, maxApprovalExpirationMinutes),
						},
					},
				},
			},
			"tool_statuses": rschema.MapAttribute{
				ElementType:         types.BoolType,
				Optional:            true,
				MarkdownDescription: "Map of built-in tool names to enabled states. Names match ignoring case. Terraform tracks only the specified tools and reads their defaults from the built-in tool inventory when the agent omits an override.",
				Validators:          nonBlankBoolMapValidators(),
			},
			"mcp_tool_statuses": rschema.MapAttribute{
				ElementType:         types.BoolType,
				Optional:            true,
				MarkdownDescription: "Map of MCP tool names (for example `<server>_<tool>`) to enabled states via `PATCH /api/v2/extendedAgent/toolSettings/mcp`. Names match ignoring case. Terraform updates only enablement for the specified tools, leaving unmanaged MCP tools and permission rules intact, and reads defaults from the MCP tool inventory when the agent omits an override.",
				Validators:          nonBlankBoolMapValidators(),
			},
			"custom_tool_statuses": rschema.MapAttribute{
				ElementType:         types.BoolType,
				Optional:            true,
				MarkdownDescription: "Map of custom tool names (Python, Kusto, or link tools) to enabled states via `PATCH /api/v2/extendedAgent/toolSettings/custom`. Names match ignoring case. Terraform updates only enablement for the specified tools, leaving unmanaged custom tools and permission rules intact, and reads defaults from the custom tool inventory when the agent omits an override.",
				Validators:          nonBlankBoolMapValidators(),
			},
			"skill_statuses": rschema.MapAttribute{
				ElementType:         types.BoolType,
				Optional:            true,
				MarkdownDescription: "Map of built-in skill names to enabled states. Names match ignoring case. The agent omits default values, so Terraform cannot detect a skill reset to its default outside Terraform.",
				Validators:          nonBlankBoolMapValidators(),
			},
		},
	}
}

func agentSettingsDataSourceSchema() dschema.Schema {
	return dschema.Schema{
		MarkdownDescription: "Reads the singleton `default` global settings from the configured Azure SRE Agent data-plane instance.",
		Attributes: map[string]dschema.Attribute{
			"id": dschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Singleton settings identifier. Always `default`.",
			},
			"custom_instructions": dschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Agent-wide custom instructions applied across conversations (`properties.customInstructions`).",
			},
			"tool_permissions": dschema.SingleNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Agent-wide tool execution permission lists (`allow`, `ask`, and `deny`).",
				Attributes: map[string]dschema.Attribute{
					"allow": dschema.SetAttribute{
						ElementType:         types.StringType,
						Computed:            true,
						MarkdownDescription: "Unordered set of tool names allowed to run without approval prompts.",
					},
					"ask": dschema.SetAttribute{
						ElementType:         types.StringType,
						Computed:            true,
						MarkdownDescription: "Unordered set of tool names that require user approval before execution.",
					},
					"deny": dschema.SetAttribute{
						ElementType:         types.StringType,
						Computed:            true,
						MarkdownDescription: "Unordered set of tool names denied from execution.",
					},
				},
			},
			"approval_expiration": dschema.SingleNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Automatic expiration configuration for pending tool-approval requests (`properties.approvalExpirationSetting`).",
				Attributes: map[string]dschema.Attribute{
					"enabled": dschema.BoolAttribute{
						Computed:            true,
						MarkdownDescription: "Whether pending tool-approval requests expire automatically.",
					},
					"expiration_in_minutes": dschema.Int64Attribute{
						Computed:            true,
						MarkdownDescription: "Number of minutes before a pending approval request expires, or `null` when unset.",
					},
				},
			},
			"tool_statuses": dschema.MapAttribute{
				ElementType:         types.BoolType,
				Computed:            true,
				MarkdownDescription: "Built-in tool status overrides reported by the agent. Tools using their defaults are absent.",
			},
			"mcp_tool_statuses": dschema.MapAttribute{
				ElementType:         types.BoolType,
				Computed:            true,
				MarkdownDescription: "MCP tool enablement overrides reported by `/api/v2/extendedAgent/toolSettings/mcp`. Tools using their defaults are absent.",
			},
			"custom_tool_statuses": dschema.MapAttribute{
				ElementType:         types.BoolType,
				Computed:            true,
				MarkdownDescription: "Custom tool enablement overrides reported by `/api/v2/extendedAgent/toolSettings/custom`. Tools using their defaults are absent.",
			},
			"skill_statuses": dschema.MapAttribute{
				ElementType:         types.BoolType,
				Computed:            true,
				MarkdownDescription: "Built-in skill status overrides reported by the agent. Skills using their defaults are absent.",
			},
		},
	}
}
