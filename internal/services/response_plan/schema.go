// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package response_plan

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

const (
	defaultResponsePlanAgentMode                = "autonomous"
	defaultMergeWindowHours               int64 = 3
	defaultMaxInvestigationAttempts       int64 = 3
	defaultInvestigationStartDelaySeconds int64 = 0
	minMergeWindowHours                   int64 = 1
	minMaxInvestigationAttempts           int64 = 1
	minInvestigationStartDelaySeconds     int64 = 0
)

type defaultDisplayNameToName struct{}

func (m defaultDisplayNameToName) Description(_ context.Context) string {
	return "Defaults display_name to name when display_name is omitted."
}

func (m defaultDisplayNameToName) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m defaultDisplayNameToName) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var name types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("name"), &name)...)
	if resp.Diagnostics.HasError() || name.IsNull() || name.IsUnknown() {
		return
	}
	resp.PlanValue = name
}

func responsePlanNameValidators() []validator.String {
	return []validator.String{
		validators.ExtensionName("response plan"),
	}
}

func nonBlankStringSetValidators() []validator.Set {
	return []validator.Set{
		setvalidator.ValueStringsAre(validators.NonBlankString()),
	}
}

func responsePlanResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version:             0,
		MarkdownDescription: "Manages an incident response plan (incident filter) on an Azure SRE Agent data-plane instance.",
		Attributes: map[string]rschema.Attribute{
			"name": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Unique response plan identifier used in the data-plane API path. Must start with an alphanumeric character and contain only letters, digits, dots, underscores, or hyphens (no `/`, `\\`, or `..`). Response plan names are matched case-sensitively on the data plane. Changing this forces a new response plan to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: responsePlanNameValidators(),
			},
			"display_name": rschema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Display name shown in the Azure SRE Agent portal (`properties.name`). Defaults to `name` when omitted.",
				PlanModifiers: []planmodifier.String{
					defaultDisplayNameToName{},
				},
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"incident_platform": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Incident platform matched by this response plan (for example `AzMonitor`, `PagerDuty`, or `ServiceNow`). Must match the incident management platform configured on the SRE Agent.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"handling_agent": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name of the existing subagent (`sreagent_subagent.name`) that handles matched incidents, or `meta_agent` for the main agent.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"agent_mode": rschema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(defaultResponsePlanAgentMode),
				MarkdownDescription: "Autonomy mode for matched incidents: `readonly`, `review`, or `autonomous`. Defaults to `autonomous`.",
				Validators: []validator.String{
					stringvalidator.OneOf("readonly", "review", "autonomous"),
				},
			},
			"enabled": rschema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Whether this response plan is enabled (`properties.isEnabled`). Defaults to `true`.",
			},
			"priorities": rschema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Unordered set of priority or severity levels to match (for example `Sev0`, `Sev1`, `P1`, or numeric severity strings). Omit to match all severities.",
				Validators:          nonBlankStringSetValidators(),
			},
			"title_contains": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional single substring that must appear in the incident title. Mutually exclusive with `title_contains_all` and `title_contains_any`.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"title_contains_all": rschema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Unordered set of keywords that must all appear in the incident title (AND logic). Mutually exclusive with `title_contains`.",
				Validators:          nonBlankStringSetValidators(),
			},
			"title_contains_any": rschema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Unordered set of keywords where at least one must appear in the incident title (OR logic). Mutually exclusive with `title_contains`.",
				Validators:          nonBlankStringSetValidators(),
			},
			"title_not_contains": rschema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Unordered set of substrings that exclude an incident when any appears in its title.",
				Validators:          nonBlankStringSetValidators(),
			},
			"incident_types": rschema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Unordered set of incident types to match (for example `Incident` or `Alert`).",
				Validators:          nonBlankStringSetValidators(),
			},
			"impacted_service": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional owning or impacted service filter.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"owning_team_ids": rschema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Unordered set of owning team identifiers to match.",
				Validators:          nonBlankStringSetValidators(),
			},
			"alert_id": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional alert rule resource ID or alert identifier to match.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"target_resource_type": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional Azure Monitor target resource type filter (for example `Microsoft.App/containerApps`). Valid only when `incident_platform` is `AzMonitor`.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"target_resource": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional Azure Monitor target resource ID filter. Valid only when `incident_platform` is `AzMonitor`.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"merge_enabled": rschema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Whether related incidents are merged into a single investigation thread. Defaults to `true`.",
			},
			"merge_window_hours": rschema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(defaultMergeWindowHours),
				MarkdownDescription: "Number of hours within which related incidents are merged (must be at least `1`). Defaults to `3`.",
				Validators: []validator.Int64{
					int64validator.AtLeast(minMergeWindowHours),
				},
			},
			"max_investigation_attempts": rschema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(defaultMaxInvestigationAttempts),
				MarkdownDescription: "Maximum number of automated investigation attempts per matched incident (must be at least `1`). Defaults to `3`.",
				Validators: []validator.Int64{
					int64validator.AtLeast(minMaxInvestigationAttempts),
				},
			},
			"investigation_start_delay_seconds": rschema.Int64Attribute{
				Optional:            true,
				Computed:            true,
				Default:             int64default.StaticInt64(defaultInvestigationStartDelaySeconds),
				MarkdownDescription: "Number of seconds to wait before starting an automated investigation (must be `0` or greater). Defaults to `0`.",
				Validators: []validator.Int64{
					int64validator.AtLeast(minInvestigationStartDelaySeconds),
				},
			},
			"created_at": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Read-only UTC creation timestamp recorded by the SRE Agent data plane.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}
