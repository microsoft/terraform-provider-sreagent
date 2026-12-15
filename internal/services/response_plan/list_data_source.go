// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package response_plan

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
	_ datasource.DataSource              = (*ResponsePlansListDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*ResponsePlansListDataSource)(nil)
)

// ResponsePlansListDataSource lists all response plans configured on the SRE Agent data plane.
type ResponsePlansListDataSource struct {
	client *client.Client
}

// NewListDataSource constructs the sreagent_response_plans data source.
func NewListDataSource() datasource.DataSource {
	return &ResponsePlansListDataSource{}
}

func (d *ResponsePlansListDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_response_plans"
}

func (d *ResponsePlansListDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Lists all incident response plans (incident filters) configured on the Azure SRE Agent data-plane instance, sorted deterministically by `name`.",
		Attributes: map[string]dschema.Attribute{
			"response_plans": dschema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Response plans configured on the SRE Agent instance.",
				NestedObject: dschema.NestedAttributeObject{
					Attributes: responsePlanDataSourceAttributes(false),
				},
			},
		},
	}
}

func (d *ResponsePlansListDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *ResponsePlansListDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	tflog.Debug(ctx, "Listing SRE Agent response plans", map[string]any{
		"endpoint": d.client.Endpoint(),
	})

	envelopes, err := d.client.ListResponsePlans(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to List Response Plans",
			err.Error(),
		)
		return
	}

	sort.Slice(envelopes, func(i, j int) bool {
		return envelopes[i].Name < envelopes[j].Name
	})

	items := make([]ResponsePlanDataSourceModel, 0, len(envelopes))
	for i := range envelopes {
		mapped, diags := mapEnvelopeToDataSourceModel(ctx, &envelopes[i])
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		items = append(items, mapped)
	}

	plansList, diags := types.ListValueFrom(ctx, responsePlanDataSourceObjectType(), items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := ResponsePlansListDataSourceModel{
		ResponsePlans: plansList,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
