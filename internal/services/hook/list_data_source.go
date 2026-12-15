// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package hook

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
	_ datasource.DataSource              = (*HooksListDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*HooksListDataSource)(nil)
)

// HooksListDataSource lists all global hooks configured on the SRE Agent data plane.
type HooksListDataSource struct {
	client *client.Client
}

// NewListDataSource constructs the sreagent_hooks data source.
func NewListDataSource() datasource.DataSource {
	return &HooksListDataSource{}
}

func (d *HooksListDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hooks"
}

func (d *HooksListDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Lists all global lifecycle hooks configured on the Azure SRE Agent data-plane instance, sorted deterministically by `name`.",
		Attributes: map[string]dschema.Attribute{
			"hooks": dschema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Global lifecycle hooks configured on the SRE Agent instance.",
				NestedObject: dschema.NestedAttributeObject{
					Attributes: hookDataSourceAttributes(false),
				},
			},
		},
	}
}

func (d *HooksListDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *HooksListDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	tflog.Debug(ctx, "Listing SRE Agent hooks", map[string]any{
		"endpoint": d.client.Endpoint(),
	})

	envelopes, err := d.client.ListHooks(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to List Hooks",
			err.Error(),
		)
		return
	}

	sort.Slice(envelopes, func(i, j int) bool {
		return envelopes[i].Name < envelopes[j].Name
	})

	items := make([]HookDataSourceModel, 0, len(envelopes))
	for i := range envelopes {
		mapped, diags := mapEnvelopeToDataSourceModel(ctx, &envelopes[i])
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		items = append(items, mapped)
	}

	hooksList, diags := types.ListValueFrom(ctx, hookDataSourceObjectType(), items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := HooksListDataSourceModel{
		Hooks: hooksList,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
