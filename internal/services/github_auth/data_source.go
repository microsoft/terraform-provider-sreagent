// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package github_auth implements the sreagent_github_auth resource and GitHub auth data sources.
package github_auth

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
)

var (
	_ datasource.DataSource              = (*GitHubAuthDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*GitHubAuthDataSource)(nil)
)

// GitHubAuthDataSource reads a single GitHub auth configuration by canonical name from the SRE Agent data plane.
type GitHubAuthDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_github_auth data source.
func NewDataSource() datasource.DataSource {
	return &GitHubAuthDataSource{}
}

func (d *GitHubAuthDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_github_auth"
}

func githubAuthDataSourceAttributes(nameRequired bool) map[string]dschema.Attribute {
	nameAttr := dschema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Canonical underscore-encoded GitHub auth resource name (for example `github_com` or `github_com|contoso`).",
	}
	if nameRequired {
		nameAttr = dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Canonical underscore-encoded GitHub auth resource name to look up (for example `github_com` or `github_com|contoso`).",
			Validators:          githubAuthNameValidators(),
		}
	}

	return map[string]dschema.Attribute{
		"name": nameAttr,
		"auth_type": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Authentication method reported by the server (`OAuth`, `Pat`, or `GitHubApp`).",
		},
		"client_id": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "GitHub App Client ID when `auth_type` is `GitHubApp`, or null otherwise.",
		},
		"private_key_secret_uri": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Azure Key Vault key or secret URI when `auth_type` is `GitHubApp`, or null otherwise.",
		},
		"key_vault_managed_identity_id": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "User-assigned managed identity resource ID used for Key Vault access, or null when using the agent default identity.",
		},
		"scope": dschema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Authentication scope covered by this GitHub credential.",
			Attributes: map[string]dschema.Attribute{
				"github_domain": dschema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "GitHub host (`github.com` or `<tenant>.ghe.com`).",
				},
				"organization_or_user": dschema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "Optional GitHub organization or user scope, or null for host-wide credentials.",
				},
				"repository_name": dschema.StringAttribute{
					Computed:            true,
					MarkdownDescription: "Optional GitHub repository scope, or null for host-wide or organization credentials.",
				},
			},
		},
		"expires_on": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Read-only UTC expiration timestamp reported by the server, or null when the credential does not expire.",
		},
		"is_healthy": dschema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Point-in-time health status reported by the server on the last credential check, or null if unchecked.",
		},
		"last_error": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Last credential health error reported by the server, or null when healthy.",
		},
		"last_checked_at": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "UTC timestamp of the last credential health check reported by the server.",
		},
	}
}

func (d *GitHubAuthDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Reads a single GitHub authentication configuration by canonical resource name from the configured Azure SRE Agent data-plane instance. Never exposes stored tokens.",
		Attributes:          githubAuthDataSourceAttributes(true),
	}
}

func (d *GitHubAuthDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *GitHubAuthDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data GitHubAuthDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent GitHub auth data source", map[string]any{"name": name})

	env, err := d.client.GetGitHubAuth(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"GitHub Auth Not Found",
				fmt.Sprintf("GitHub auth %q was not found on endpoint %q.", name, d.client.Endpoint()),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read GitHub Auth",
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
