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

const minApprovalExpirationMinutes int64 = 1

func nonBlankStringSetValidators() []validator.Set {
	return []validator.Set{
		setvalidator.ValueStringsAre(validators.NonBlankString()),
	}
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
			"Because the data plane pre-seeds built-in `toolStatuses` and `skillStatuses` and provides no `DELETE` route, updates use read-modify-write to preserve unmodeled server properties and unmanaged status entries. Destroying this resource removes it from Terraform state with a warning and leaves the agent's live `default` settings intact.",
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
				MarkdownDescription: "Agent-wide custom instructions applied across conversations (`properties.customInstructions`). Omit to clear.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"tool_permissions": rschema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Agent-wide tool execution permission lists (`allow`, `ask`, and `deny`). The provider always sends all three arrays to the data plane, using empty lists for omitted categories.",
				Attributes: map[string]rschema.Attribute{
					"allow": rschema.SetAttribute{
						ElementType:         types.StringType,
						Optional:            true,
						MarkdownDescription: "Unordered set of tool names allowed to run without approval prompts.",
						Validators:          nonBlankStringSetValidators(),
					},
					"ask": rschema.SetAttribute{
						ElementType:         types.StringType,
						Optional:            true,
						MarkdownDescription: "Unordered set of tool names that require user approval before execution.",
						Validators:          nonBlankStringSetValidators(),
					},
					"deny": rschema.SetAttribute{
						ElementType:         types.StringType,
						Optional:            true,
						MarkdownDescription: "Unordered set of tool names denied from execution.",
						Validators:          nonBlankStringSetValidators(),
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
						MarkdownDescription: "Number of minutes before a pending approval request expires (`approvalExpirationInMinutes`). Must be at least `1` when set.",
						Validators: []validator.Int64{
							int64validator.AtLeast(minApprovalExpirationMinutes),
						},
					},
				},
			},
			"tool_statuses": rschema.MapAttribute{
				ElementType:         types.BoolType,
				Optional:            true,
				MarkdownDescription: "Map of tool name to enabled state (`true` or `false`) merged onto existing `properties.toolStatuses` entries during `PUT`. Only keys specified here are tracked in Terraform state during normal refreshes so server-seeded built-in tools are preserved without drift.",
				Validators:          nonBlankBoolMapValidators(),
			},
			"skill_statuses": rschema.MapAttribute{
				ElementType:         types.BoolType,
				Optional:            true,
				MarkdownDescription: "Map of skill name to enabled state (`true` or `false`) merged onto existing `properties.skillStatuses` entries during `PUT`. Only keys specified here are tracked in Terraform state during normal refreshes so server-seeded built-in skills are preserved without drift.",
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
				MarkdownDescription: "Complete map of tool name to enabled state (`true` or `false`) reported by the agent, including server-seeded built-in tools.",
			},
			"skill_statuses": dschema.MapAttribute{
				ElementType:         types.BoolType,
				Computed:            true,
				MarkdownDescription: "Complete map of skill name to enabled state (`true` or `false`) reported by the agent, including server-seeded built-in skills.",
			},
		},
	}
}
