// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package github_auth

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
	_ datasource.DataSource              = (*GitHubAuthsListDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*GitHubAuthsListDataSource)(nil)
)

// GitHubAuthsListDataSource lists all GitHub auth configurations stored on the SRE Agent data plane.
type GitHubAuthsListDataSource struct {
	client *client.Client
}

// NewListDataSource constructs the sreagent_github_auths data source.
func NewListDataSource() datasource.DataSource {
	return &GitHubAuthsListDataSource{}
}

func (d *GitHubAuthsListDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_github_auths"
}

func (d *GitHubAuthsListDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Lists all GitHub authentication configurations stored on the Azure SRE Agent data-plane instance, sorted deterministically by `name`. Never exposes stored tokens.",
		Attributes: map[string]dschema.Attribute{
			"github_auths": dschema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "GitHub authentication configurations stored on the SRE Agent instance.",
				NestedObject: dschema.NestedAttributeObject{
					Attributes: githubAuthDataSourceAttributes(false),
				},
			},
		},
	}
}

func (d *GitHubAuthsListDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *GitHubAuthsListDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	tflog.Debug(ctx, "Listing SRE Agent GitHub auths", map[string]any{
		"endpoint": d.client.Endpoint(),
	})

	envelopes, err := d.client.ListGitHubAuths(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to List GitHub Auths",
			err.Error(),
		)
		return
	}

	sort.Slice(envelopes, func(i, j int) bool {
		return envelopes[i].Name < envelopes[j].Name
	})

	items := make([]GitHubAuthDataSourceModel, 0, len(envelopes))
	for i := range envelopes {
		mapped, diags := mapEnvelopeToDataSourceModel(ctx, &envelopes[i])
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		items = append(items, mapped)
	}

	listVal, diags := types.ListValueFrom(ctx, githubAuthDataSourceObjectType(), items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := GitHubAuthsListDataSourceModel{
		GitHubAuths: listVal,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
