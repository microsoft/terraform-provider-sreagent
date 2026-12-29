// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package a2a_incoming_connection

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

const defaultA2AHandler = "meta_agent"

func a2aIncomingConnectionResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version:             0,
		MarkdownDescription: "> **Preview:** This resource manages a preview Azure SRE Agent capability and requires `preview = true` in the provider block. Its schema may change before general availability.\n\nManages an approved incoming Agent-to-Agent (A2A) caller connection on an Azure SRE Agent data-plane instance (`GET`/`PUT`/`DELETE /api/v2/extendedAgent/a2aIncomingConnections/{callerKey}`). Approves a Microsoft Entra caller principal (`tenant_id` and `object_id`) and binds it to an enabled top-level handler agent.",
		Attributes: map[string]rschema.Attribute{
			"name": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Canonical server-derived incoming connection key (`<tenant_id>_<object_id>`), used in the API path and as the `terraform import` ID.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"tenant_id": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Lowercase Microsoft Entra tenant ID (UUID) of the approved calling principal. Changing this forces a new incoming connection to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validators.LowercaseUUID("tenant_id"),
				},
			},
			"object_id": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Lowercase Microsoft Entra object ID (UUID) of the approved calling principal. Changing this forces a new incoming connection to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validators.LowercaseUUID("object_id"),
				},
			},
			"handler": rschema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(defaultA2AHandler),
				MarkdownDescription: "Name of the agent that handles incoming A2A requests from this caller. Defaults to `meta_agent`, the main agent. Use `GET /api/v2/a2a/handlers` to list available handlers. When `enabled` is `true`, the handler must allow top-level invocation.",
				Validators: []validator.String{
					validators.NonBlankString(),
					stringvalidator.LengthAtMost(128),
				},
			},
			"caller_display_name": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional human-readable label shown for this caller in A2A settings and conversation history (at most 128 characters, without line breaks or control characters).",
				Validators: []validator.String{
					validators.NonBlankString(),
					validators.A2ADisplayName(),
				},
			},
			"enabled": rschema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Whether incoming A2A requests from this caller are currently permitted. Disabling the connection denies new requests and access to existing tasks. Defaults to `true`.",
			},
			"managed_identity_reference": rschema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Optional Azure ARM resource reference identifying the external calling principal's managed identity (`caller.managedIdentityReference`). Unlike `sreagent_a2a_outgoing_connection.managed_identity` (which selects which identity this agent uses to mint outbound tokens), this block records metadata about the inbound caller's Azure managed identity resource.",
				Attributes: map[string]rschema.Attribute{
					"type": rschema.StringAttribute{
						Required:            true,
						MarkdownDescription: "Calling managed identity type. Valid values are `systemAssigned` and `userAssigned`.",
						Validators: []validator.String{
							stringvalidator.OneOf("systemAssigned", "userAssigned"),
						},
					},
					"resource_id": rschema.StringAttribute{
						Required:            true,
						MarkdownDescription: "Full Azure resource ID of the calling managed identity (for `userAssigned`, must reference a `Microsoft.ManagedIdentity/userAssignedIdentities` resource; for `systemAssigned`, references the owning Azure resource).",
						Validators: []validator.String{
							validators.NonBlankString(),
						},
					},
				},
			},
		},
	}
}
