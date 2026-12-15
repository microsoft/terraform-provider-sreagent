// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package common_prompt implements the sreagent_common_prompt resource and common prompt data sources.
package common_prompt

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
	_ datasource.DataSource              = (*CommonPromptDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*CommonPromptDataSource)(nil)
)

// CommonPromptDataSource reads a single common prompt by name from the SRE Agent data plane.
type CommonPromptDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_common_prompt data source.
func NewDataSource() datasource.DataSource {
	return &CommonPromptDataSource{}
}

func (d *CommonPromptDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_common_prompt"
}

func commonPromptDataSourceAttributes(nameRequired bool) map[string]dschema.Attribute {
	nameAttr := dschema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Unique name of the common prompt.",
	}
	if nameRequired {
		nameAttr = dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Unique name of the common prompt to look up.",
			Validators:          commonPromptNameValidators(),
		}
	}

	return map[string]dschema.Attribute{
		"name": nameAttr,
		"prompt": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Reusable prompt text stored in `properties.prompt`.",
		},
	}
}

func (d *CommonPromptDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Reads a single named, reusable prompt snippet (`CommonPrompt`) by name from the configured Azure SRE Agent data-plane instance. For the agent-wide Custom instructions box, use `data.sreagent_agent_settings`.",
		Attributes:          commonPromptDataSourceAttributes(true),
	}
}

func (d *CommonPromptDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *CommonPromptDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data CommonPromptDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent common prompt data source", map[string]any{"name": name})

	env, err := d.client.GetCommonPrompt(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"Common Prompt Not Found",
				fmt.Sprintf("Common prompt %q was not found on endpoint %q.", name, d.client.Endpoint()),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Common Prompt",
			err.Error(),
		)
		return
	}

	mapped := mapEnvelopeToDataSourceModel(env)
	resp.Diagnostics.Append(resp.State.Set(ctx, &mapped)...)
}
