// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package gitlab_auth

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
)

var (
	_ datasource.DataSource              = (*GitLabAuthDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*GitLabAuthDataSource)(nil)
)

// GitLabAuthDataSource reads the status of the GitLab credential.
type GitLabAuthDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_gitlab_auth data source.
func NewDataSource() datasource.DataSource {
	return &GitLabAuthDataSource{}
}

func (d *GitLabAuthDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_gitlab_auth"
}

func (d *GitLabAuthDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = gitLabAuthDataSourceSchema()
}

func (d *GitLabAuthDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *GitLabAuthDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	tflog.Debug(ctx, "Reading SRE Agent GitLab auth data source")

	auth, err := d.client.GetGitLabAuth(ctx)
	if err != nil {
		resp.Diagnostics.AddError("Unable to Read GitLab Auth", err.Error())
		return
	}
	state := dataSourceState(auth)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
