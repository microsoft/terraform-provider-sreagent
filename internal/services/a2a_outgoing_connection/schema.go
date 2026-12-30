// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package a2a_outgoing_connection

import (
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

func a2aOutgoingConnectionResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version:             0,
		MarkdownDescription: "> **Preview:** This resource manages a preview Azure SRE Agent capability and requires `preview = true` in the provider block. Its schema may change before general availability.\n\nManages an outgoing Agent-to-Agent (A2A) connection on an Azure SRE Agent data-plane instance (`GET`/`PUT`/`DELETE /api/v2/extendedAgent/a2aOutgoingConnections/{name}`). Configures a remote A2A peer Agent Card URL authenticated with Microsoft Entra managed identity. Each Agent Card URL can have only one connection on an agent.\n\nA successful apply does not show that the peer accepts the caller. The peer agent must also approve it, for example with `sreagent_a2a_incoming_connection`.",
		Attributes: map[string]rschema.Attribute{
			"name": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Unique name of the outgoing A2A connection (1 to 128 ASCII letters, digits, underscores, or hyphens). Changing this forces a new connection to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validators.A2AOutgoingName(),
				},
			},
			"description": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Human-readable description explaining when the agent should delegate work to this remote A2A peer.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"agent_card_url": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Absolute HTTPS DNS URL on the default port pointing to the remote peer's A2A Agent Card (without credentials, fragments, or dot traversal segments). Immutable after creation; changing this forces a new connection to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validators.A2AAgentCardURL(),
				},
			},
			"enabled": rschema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Whether this outgoing A2A connection is enabled for delegation. Defaults to `true`.",
			},
			"managed_identity": rschema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Optional selector specifying which of this SRE Agent's own managed identities acquires outbound Microsoft Entra tokens for calling this peer (`authentication.identity`). Omit to use the agent's default managed identity. Unlike `sreagent_a2a_incoming_connection.managed_identity_reference` (which records an external caller's ARM identity metadata), this block selects an outbound token credential.",
				Attributes: map[string]rschema.Attribute{
					"type": rschema.StringAttribute{
						Required:            true,
						MarkdownDescription: "Outbound managed identity selector type. Valid values are `client_id`, `mi_res_id`, `principal_id`, and `object_id`.",
						Validators: []validator.String{
							stringvalidator.OneOf("client_id", "mi_res_id", "principal_id", "object_id"),
						},
					},
					"value": rschema.StringAttribute{
						Required:            true,
						MarkdownDescription: "Identifier value matching `type` (client ID, managed identity Azure resource ID, principal ID, or object ID).",
						Validators: []validator.String{
							validators.NonBlankString(),
						},
					},
				},
			},
		},
	}
}
