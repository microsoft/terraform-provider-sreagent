// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package repository implements the sreagent_repository resource and repository data sources.
package repository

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
	_ datasource.DataSource              = (*RepositoryDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*RepositoryDataSource)(nil)
)

// RepositoryDataSource reads a single connected code repository by name from the SRE Agent data plane.
type RepositoryDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_repository data source.
func NewDataSource() datasource.DataSource {
	return &RepositoryDataSource{}
}

func (d *RepositoryDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_repository"
}

func repositoryDataSourceAttributes() map[string]dschema.Attribute {
	return map[string]dschema.Attribute{
		"name": dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Unique name of the repository to look up.",
			Validators:          repositoryNameValidators(),
		},
		"url": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Canonical HTTPS clone URL of the Git repository.",
		},
		"description": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional human-readable description of the repository.",
		},
		"type": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Repository host type derived by the server from `url` (`GitHub`, `AzureDevOps`, or `GitLab`).",
		},
		"branch": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Configured Git branch name, or null when tracking the repository default branch.",
		},
		"sparse_checkout_paths": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Unordered set of repository-relative paths configured for Git sparse checkout.",
		},
		"auto_register_skills": dschema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether skills discovered in the repository are automatically registered on the agent.",
		},
		"clone_status": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Point-in-time Git clone status reported by the agent (for example `NotStarted`, `Cloning`, `Ready`, or `Failed`).",
		},
		"local_path": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Local path inside the agent workspace where the repository is cloned, once available.",
		},
		"latest_commit": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Latest cloned Git commit SHA, once available.",
		},
		"last_successful_sync": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "UTC timestamp of the last successful Git sync, once available.",
		},
		"scan_status": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Point-in-time repository scan status reported by the agent.",
		},
		"error_message": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Error from the last failed clone or sync, or null when there is none.",
		},
		"scan_pull_request_url": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "URL of the pull request opened by the last repository scan, or null when there is none.",
		},
	}
}

func (d *RepositoryDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Reads a single connected Git code repository by name from the configured Azure SRE Agent data-plane instance.",
		Attributes:          repositoryDataSourceAttributes(),
	}
}

func (d *RepositoryDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *RepositoryDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data RepositoryDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent repository data source", map[string]any{"name": name})

	env, err := d.client.GetRepository(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"Repository Not Found",
				fmt.Sprintf("Repository %q was not found on endpoint %q.", name, d.client.Endpoint()),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Repository",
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
