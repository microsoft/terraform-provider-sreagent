// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package scheduled_task implements the sreagent_scheduled_task resource and scheduled task data sources.
package scheduled_task

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
)

var (
	_ datasource.DataSource              = (*ScheduledTaskDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ScheduledTaskDataSource)(nil)
)

// ScheduledTaskDataSource reads a single scheduled task by name from the SRE Agent data plane.
type ScheduledTaskDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_scheduled_task data source.
func NewDataSource() datasource.DataSource {
	return &ScheduledTaskDataSource{}
}

func (d *ScheduledTaskDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_scheduled_task"
}

func scheduledTaskDataSourceAttributes(nameRequired bool) map[string]dschema.Attribute {
	nameAttr := dschema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Unique name of the scheduled task.",
	}
	if nameRequired {
		nameAttr = dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Unique name of the scheduled task to look up.",
			Validators:          scheduledTaskNameValidators(),
		}
	}

	return map[string]dschema.Attribute{
		"name": nameAttr,
		"cron_expression": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Five-field UTC cron expression that triggers the task.",
		},
		"agent_prompt": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Prompt sent to the agent when the schedule fires.",
		},
		"description": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional human-readable description of the scheduled task.",
		},
		"enabled": dschema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether the scheduled task is not paused (`status != \"Paused\"`).",
		},
		"status": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Current lifecycle status (`Active`, `Paused`, `Completed`, `Failed`, or `Expired`).",
		},
		"agent_mode": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Execution mode used for scheduled runs (`readonly`, `review`, or `autonomous`).",
		},
		"agent": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional target subagent name that executes the task.",
		},
		"start_time": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "RFC 3339 UTC timestamp when the schedule becomes eligible to run.",
		},
		"end_time": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional RFC 3339 UTC timestamp after which the task stops running.",
		},
		"max_executions": dschema.Int64Attribute{
			Computed:            true,
			MarkdownDescription: "Optional maximum number of scheduled runs.",
		},
		"thread_id": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional conversation thread identifier reused across runs.",
		},
		"notification_channel": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional notification channel name for task notifications.",
		},
		"model_tier": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional model tier override for scheduled runs.",
		},
		"created_by": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Creator identity recorded by the server.",
		},
	}
}

func (d *ScheduledTaskDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Reads a single scheduled task by name from the configured Azure SRE Agent data-plane instance.",
		Attributes:          scheduledTaskDataSourceAttributes(true),
	}
}

func (d *ScheduledTaskDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *ScheduledTaskDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data ScheduledTaskDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent scheduled task data source", map[string]any{"name": name})

	env, err := d.client.GetScheduledTask(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"Scheduled Task Not Found",
				fmt.Sprintf("Scheduled task %q was not found on endpoint %q.", name, d.client.Endpoint()),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Scheduled Task",
			err.Error(),
		)
		return
	}

	mapped := mapEnvelopeToDataSourceModel(env)
	resp.Diagnostics.Append(resp.State.Set(ctx, &mapped)...)
}
