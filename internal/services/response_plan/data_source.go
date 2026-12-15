// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package response_plan implements the sreagent_response_plan resource and response plan data sources.
package response_plan

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
)

var (
	_ datasource.DataSource              = (*ResponsePlanDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ResponsePlanDataSource)(nil)
)

// ResponsePlanDataSource reads a single response plan by name from the SRE Agent data plane.
type ResponsePlanDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_response_plan data source.
func NewDataSource() datasource.DataSource {
	return &ResponsePlanDataSource{}
}

func (d *ResponsePlanDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_response_plan"
}

func responsePlanDataSourceAttributes(nameRequired bool) map[string]dschema.Attribute {
	nameAttr := dschema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Unique name of the response plan.",
	}
	if nameRequired {
		nameAttr = dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Unique name of the response plan to look up.",
			Validators:          responsePlanNameValidators(),
		}
	}

	return map[string]dschema.Attribute{
		"name": nameAttr,
		"display_name": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Display name shown in the portal.",
		},
		"incident_platform": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Incident platform matched by this response plan.",
		},
		"handling_agent": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Subagent name (or `meta_agent`) that handles matched incidents.",
		},
		"agent_mode": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Autonomy mode for matched incidents (`readonly`, `review`, or `autonomous`).",
		},
		"enabled": dschema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether this response plan is enabled.",
		},
		"priorities": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Priority or severity levels matched by this response plan.",
		},
		"title_contains": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Single substring filter matched against incident titles.",
		},
		"title_contains_all": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Keywords that must all appear in the incident title (AND logic).",
		},
		"title_contains_any": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Keywords where at least one must appear in the incident title (OR logic).",
		},
		"title_not_contains": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Substrings that exclude an incident when present in its title.",
		},
		"incident_types": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Incident types matched by this response plan.",
		},
		"impacted_service": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Owning or impacted service matched by this response plan.",
		},
		"owning_team_ids": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Owning team identifiers matched by this response plan.",
		},
		"alert_id": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Alert rule identifier matched by this response plan.",
		},
		"target_resource_type": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Azure Monitor target resource type filter.",
		},
		"target_resource": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Azure Monitor target resource filter.",
		},
		"merge_enabled": dschema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether related incidents are merged into one investigation thread.",
		},
		"merge_window_hours": dschema.Int64Attribute{
			Computed:            true,
			MarkdownDescription: "Hours within which related incidents are merged.",
		},
		"max_investigation_attempts": dschema.Int64Attribute{
			Computed:            true,
			MarkdownDescription: "Maximum automated investigation attempts per matched incident.",
		},
		"investigation_start_delay_seconds": dschema.Int64Attribute{
			Computed:            true,
			MarkdownDescription: "Seconds to wait before starting an automated investigation.",
		},
		"created_at": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "UTC creation timestamp recorded by the server.",
		},
	}
}

func (d *ResponsePlanDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Reads a single incident response plan (incident filter) by name from the configured Azure SRE Agent data-plane instance.",
		Attributes:          responsePlanDataSourceAttributes(true),
	}
}

func (d *ResponsePlanDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *ResponsePlanDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data ResponsePlanDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent response plan data source", map[string]any{"name": name})

	env, err := d.client.GetResponsePlan(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"Response Plan Not Found",
				fmt.Sprintf("Response plan %q was not found on endpoint %q.", name, d.client.Endpoint()),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Response Plan",
			err.Error(),
		)
		return
	}

	mapped, diags := mapEnvelopeToDataSourceModel(ctx, env)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &mapped)...)
}
