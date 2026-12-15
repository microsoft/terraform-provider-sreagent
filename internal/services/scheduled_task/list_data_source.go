// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package scheduled_task

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
)

var (
	_ datasource.DataSource              = (*ScheduledTasksListDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ScheduledTasksListDataSource)(nil)
)

// ScheduledTasksListDataSource lists all scheduled tasks configured on the SRE Agent data plane.
type ScheduledTasksListDataSource struct {
	client *client.Client
}

// NewListDataSource constructs the sreagent_scheduled_tasks data source.
func NewListDataSource() datasource.DataSource {
	return &ScheduledTasksListDataSource{}
}

func (d *ScheduledTasksListDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_scheduled_tasks"
}

func (d *ScheduledTasksListDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Lists all scheduled tasks configured on the Azure SRE Agent data-plane instance, sorted deterministically by `name`.",
		Attributes: map[string]dschema.Attribute{
			"scheduled_tasks": dschema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Scheduled tasks configured on the SRE Agent instance.",
				NestedObject: dschema.NestedAttributeObject{
					Attributes: scheduledTaskDataSourceAttributes(false),
				},
			},
		},
	}
}

func (d *ScheduledTasksListDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *ScheduledTasksListDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	tflog.Debug(ctx, "Listing SRE Agent scheduled tasks", map[string]any{
		"endpoint": d.client.Endpoint(),
	})

	envelopes, err := d.client.ListScheduledTasks(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to List Scheduled Tasks",
			err.Error(),
		)
		return
	}

	sort.Slice(envelopes, func(i, j int) bool {
		return envelopes[i].Name < envelopes[j].Name
	})

	items := make([]ScheduledTaskDataSourceModel, 0, len(envelopes))
	for i := range envelopes {
		items = append(items, mapEnvelopeToDataSourceModel(&envelopes[i]))
	}

	tasksList, diags := types.ListValueFrom(ctx, scheduledTaskDataSourceObjectType(), items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := ScheduledTasksListDataSourceModel{
		ScheduledTasks: tasksList,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
