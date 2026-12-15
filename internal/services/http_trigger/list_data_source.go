// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package http_trigger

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
	_ datasource.DataSource              = (*HTTPTriggersListDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*HTTPTriggersListDataSource)(nil)
)

// HTTPTriggersListDataSource lists all HTTP triggers configured on the SRE Agent data plane.
type HTTPTriggersListDataSource struct {
	client *client.Client
}

// NewListDataSource constructs the sreagent_http_triggers data source.
func NewListDataSource() datasource.DataSource {
	return &HTTPTriggersListDataSource{}
}

func (d *HTTPTriggersListDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_http_triggers"
}

func (d *HTTPTriggersListDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Lists all HTTP triggers configured on the Azure SRE Agent data-plane instance, sorted deterministically by `name`.",
		Attributes: map[string]dschema.Attribute{
			"http_triggers": dschema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "HTTP triggers configured on the SRE Agent instance.",
				NestedObject: dschema.NestedAttributeObject{
					Attributes: httpTriggerDataSourceAttributes(false),
				},
			},
		},
	}
}

func (d *HTTPTriggersListDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *HTTPTriggersListDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	tflog.Debug(ctx, "Listing SRE Agent HTTP triggers", map[string]any{
		"endpoint": d.client.Endpoint(),
	})

	envelopes, err := d.client.ListHTTPTriggers(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to List HTTP Triggers",
			err.Error(),
		)
		return
	}

	sort.Slice(envelopes, func(i, j int) bool {
		return envelopes[i].Name < envelopes[j].Name
	})

	items := make([]HTTPTriggerDataSourceModel, 0, len(envelopes))
	for i := range envelopes {
		items = append(items, mapEnvelopeToDataSourceModel(&envelopes[i]))
	}

	triggersList, diags := types.ListValueFrom(ctx, httpTriggerDataSourceObjectType(), items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := HTTPTriggersListDataSourceModel{
		HTTPTriggers: triggersList,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
