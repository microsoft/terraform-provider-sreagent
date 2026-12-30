// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package scheduled_task

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

const (
	defaultScheduledTaskAgentMode       = "autonomous"
	minScheduledTaskExecutions    int64 = 1
	cronFieldCount                int   = 5
)

var cronFieldPattern = regexp.MustCompile(`^[A-Za-z0-9*/,-]+$`)

func scheduledTaskNameValidators() []validator.String {
	return []validator.String{
		validators.ExtensionName("scheduled task"),
	}
}

type cronExpressionValidator struct{}

func (v cronExpressionValidator) Description(_ context.Context) string {
	return "value must be a 5-field UTC cron expression (minute hour day-of-month month day-of-week) without leading or trailing whitespace"
}

func (v cronExpressionValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v cronExpressionValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	raw := req.ConfigValue.ValueString()
	if strings.TrimSpace(raw) != raw {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Cron Expression",
			fmt.Sprintf("Cron expression %q must not have leading or trailing whitespace.", raw),
		)
		return
	}
	fields := strings.Fields(raw)
	if len(fields) != cronFieldCount {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Cron Expression",
			fmt.Sprintf("Cron expression %q must contain exactly 5 space-separated fields (minute hour day-of-month month day-of-week), got %d. Six-field expressions with seconds are not supported.", raw, len(fields)),
		)
		return
	}
	for _, field := range fields {
		if !cronFieldPattern.MatchString(field) {
			resp.Diagnostics.AddAttributeError(
				req.Path,
				"Invalid Cron Expression",
				fmt.Sprintf("Cron expression %q contains invalid field %q.", raw, field),
			)
			return
		}
	}
}

type utcRFC3339Validator struct{}

func (v utcRFC3339Validator) Description(_ context.Context) string {
	return "value must be a valid RFC 3339 UTC timestamp ending in Z (for example 2026-07-01T00:00:00Z)"
}

func (v utcRFC3339Validator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v utcRFC3339Validator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	raw := req.ConfigValue.ValueString()
	if !strings.HasSuffix(raw, "Z") {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid UTC Timestamp",
			fmt.Sprintf("Timestamp %q must be an RFC 3339 UTC timestamp ending in \"Z\" (for example \"2026-07-01T00:00:00Z\").", raw),
		)
		return
	}
	if _, err := time.Parse(time.RFC3339Nano, raw); err != nil {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid UTC Timestamp",
			fmt.Sprintf("Timestamp %q is not a valid RFC 3339 UTC timestamp: %s.", raw, err),
		)
	}
}

func scheduledTaskResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version:             0,
		MarkdownDescription: "Manages a cron-triggered scheduled task on an Azure SRE Agent data-plane instance.",
		Attributes: map[string]rschema.Attribute{
			"name": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Unique scheduled task identifier used in the data-plane API path. Must start with an alphanumeric character and contain only letters, digits, dots, underscores, or hyphens (no `/`, `\\`, or `..`). Task names are matched case-insensitively server-side, so use lowercase canonical names to avoid replace diffs after import. Changing this forces a new scheduled task to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: scheduledTaskNameValidators(),
			},
			"cron_expression": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Standard 5-field UTC cron expression (`minute hour day-of-month month day-of-week`, for example `0 9 * * 1-5`). Six-field expressions with seconds are rejected.",
				Validators: []validator.String{
					validators.NonBlankString(),
					cronExpressionValidator{},
				},
			},
			"agent_prompt": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Prompt sent to the agent each time the scheduled task fires.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"description": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional human-readable description of what the scheduled task checks or performs.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"enabled": rschema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(true),
				MarkdownDescription: "Whether the scheduled task is enabled. `true` maps to server status `Active` and `false` maps to `Paused`. Defaults to `true`.",
			},
			"status": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Current lifecycle status reported by the SRE Agent data plane (`Active`, `Paused`, `Completed`, `Failed`, or `Expired`). Controlled declaratively through `enabled`.",
			},
			"agent_mode": rschema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(defaultScheduledTaskAgentMode),
				MarkdownDescription: "Execution mode used for scheduled runs: `review` or `autonomous`. Defaults to `autonomous`, even if the parent agent runs in review mode. Applying `autonomous` requires a role that can approve agent actions, such as `SRE Agent Administrator`.",
				Validators: []validator.String{
					validators.AgentMode(),
				},
			},
			"agent": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional target subagent name (`sreagent_subagent.name`) that runs the task instead of the main agent. Changing or removing this value forces replacement because the data plane ignores `agent` updates on an existing scheduled task.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"start_time": rschema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "RFC 3339 UTC timestamp when the schedule becomes eligible to run. If you change `cron_expression` after this time, the service moves the start to the current time. Terraform keeps an explicitly configured start time in state. If you omit `start_time`, Terraform uses the server value.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
				Validators: []validator.String{
					utcRFC3339Validator{},
				},
			},
			"end_time": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional RFC 3339 UTC timestamp (for example `2026-12-31T23:59:59Z`) after which the task stops running. Must be strictly after `start_time` when both are set. Updating between timestamps occurs in-place; removing `end_time` once set forces replacement because the data plane preserves the prior value on `PUT`.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplaceIf(
						func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
							if !req.StateValue.IsNull() && !req.StateValue.IsUnknown() && req.ConfigValue.IsNull() {
								resp.RequiresReplace = true
							}
						},
						"Forces replacement when removing end_time because the SRE Agent data plane preserves prior endTime on PUT.",
						"Forces replacement when removing `end_time` because the SRE Agent data plane preserves prior `endTime` on `PUT`.",
					),
				},
				Validators: []validator.String{
					utcRFC3339Validator{},
				},
			},
			"max_executions": rschema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Optional maximum number of times the scheduled task may execute (must be at least `1`). Updating between positive integers occurs in-place; removing `max_executions` once set forces replacement because the data plane preserves the prior value on `PUT`.",
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.RequiresReplaceIf(
						func(_ context.Context, req planmodifier.Int64Request, resp *int64planmodifier.RequiresReplaceIfFuncResponse) {
							if !req.StateValue.IsNull() && !req.StateValue.IsUnknown() && req.ConfigValue.IsNull() {
								resp.RequiresReplace = true
							}
						},
						"Forces replacement when removing max_executions because the SRE Agent data plane preserves prior maxExecutions on PUT.",
						"Forces replacement when removing `max_executions` because the SRE Agent data plane preserves prior `maxExecutions` on `PUT`.",
					),
				},
				Validators: []validator.Int64{
					int64validator.AtLeast(minScheduledTaskExecutions),
				},
			},
			"thread_id": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional GUID of the conversation thread reused across scheduled runs. Remove `thread_id` to start a new thread for each run.",
				Validators: []validator.String{
					validators.GUID(),
				},
			},
			"notification_channel": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional notification channel name used for task notifications.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"model_tier": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional model tier override for scheduled task runs (`ReasoningHeavy`, `ReasoningFast`, `GeneralPurpose`, or `SmallFast`, matched case-insensitively). Omit to use the default model.",
				Validators: []validator.String{
					stringvalidator.OneOfCaseInsensitive("ReasoningHeavy", "ReasoningFast", "GeneralPurpose", "SmallFast"),
				},
			},
			"created_by": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Read-only creator identity recorded by the SRE Agent data plane.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}
