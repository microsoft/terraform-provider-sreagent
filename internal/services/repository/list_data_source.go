// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package repository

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
	_ datasource.DataSource              = (*RepositoriesListDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*RepositoriesListDataSource)(nil)
)

// RepositoriesListDataSource lists all connected code repositories configured on the SRE Agent data plane.
type RepositoriesListDataSource struct {
	client *client.Client
}

// NewListDataSource constructs the sreagent_repositories data source.
func NewListDataSource() datasource.DataSource {
	return &RepositoriesListDataSource{}
}

func (d *RepositoriesListDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_repositories"
}

func (d *RepositoriesListDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Lists all connected Git code repositories configured on the Azure SRE Agent data-plane instance, sorted deterministically by `name`.",
		Attributes: map[string]dschema.Attribute{
			"repositories": dschema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Connected Git code repositories configured on the SRE Agent instance.",
				NestedObject: dschema.NestedAttributeObject{
					Attributes: repositoryDataSourceAttributes(false),
				},
			},
		},
	}
}

func (d *RepositoriesListDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *RepositoriesListDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	tflog.Debug(ctx, "Listing SRE Agent repositories", map[string]any{
		"endpoint": d.client.Endpoint(),
	})

	envelopes, err := d.client.ListRepositories(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to List Repositories",
			err.Error(),
		)
		return
	}

	sort.Slice(envelopes, func(i, j int) bool {
		return envelopes[i].Name < envelopes[j].Name
	})

	items := make([]RepositoryDataSourceModel, 0, len(envelopes))
	for i := range envelopes {
		mapped, diags := mapEnvelopeToDataSourceModel(ctx, &envelopes[i])
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		items = append(items, mapped)
	}

	reposList, diags := types.ListValueFrom(ctx, repositoryDataSourceObjectType(), items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := RepositoriesListDataSourceModel{
		Repositories: reposList,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
