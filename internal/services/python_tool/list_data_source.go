// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package python_tool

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
	_ datasource.DataSource              = (*PythonToolsListDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*PythonToolsListDataSource)(nil)
)

// PythonToolsListDataSource lists all Python function tools configured on the SRE Agent data plane.
type PythonToolsListDataSource struct {
	client *client.Client
}

// NewListDataSource constructs the sreagent_python_tools data source.
func NewListDataSource() datasource.DataSource {
	return &PythonToolsListDataSource{}
}

func (d *PythonToolsListDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_python_tools"
}

func (d *PythonToolsListDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Lists all custom Python function tools (`PythonFunctionTool` and legacy `PythonTool`) configured on the Azure SRE Agent data-plane instance, sorted deterministically by `name`. Other tool types in `/api/v2/extendedAgent/tools` are filtered out.",
		Attributes: map[string]dschema.Attribute{
			"python_tools": dschema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Custom Python function tools configured on the SRE Agent instance.",
				NestedObject: dschema.NestedAttributeObject{
					Attributes: pythonToolDataSourceAttributes(false),
				},
			},
		},
	}
}

func (d *PythonToolsListDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *PythonToolsListDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	tflog.Debug(ctx, "Listing SRE Agent Python tools", map[string]any{
		"endpoint": d.client.Endpoint(),
	})

	envelopes, err := d.client.ListTools(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to List Python Tools",
			err.Error(),
		)
		return
	}

	filtered := make([]client.ToolEnvelope, 0, len(envelopes))
	for _, env := range envelopes {
		if client.IsPythonToolType(env.Properties.Type) {
			filtered = append(filtered, env)
		}
	}

	sort.Slice(filtered, func(i, j int) bool {
		return filtered[i].Name < filtered[j].Name
	})

	items := make([]PythonToolDataSourceModel, 0, len(filtered))
	for i := range filtered {
		mapped, diags := mapEnvelopeToDataSourceModel(ctx, &filtered[i])
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		items = append(items, mapped)
	}

	toolsList, diags := types.ListValueFrom(ctx, pythonToolDataSourceObjectType(), items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := PythonToolsListDataSourceModel{
		PythonTools: toolsList,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
