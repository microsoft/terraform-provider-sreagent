// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package link_tool implements the sreagent_link_tool resource and link tool data sources.
package link_tool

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
	_ datasource.DataSource              = (*LinkToolDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*LinkToolDataSource)(nil)
)

// LinkToolDataSource reads a single link tool by name from the SRE Agent data plane.
type LinkToolDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_link_tool data source.
func NewDataSource() datasource.DataSource {
	return &LinkToolDataSource{}
}

func (d *LinkToolDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_link_tool"
}

func linkToolDataSourceAttributes(nameRequired bool) map[string]dschema.Attribute {
	nameAttr := dschema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Unique name of the link tool.",
	}
	if nameRequired {
		nameAttr = dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Unique name of the link tool to look up.",
			Validators:          linkToolNameValidators(),
		}
	}

	return map[string]dschema.Attribute{
		"name": nameAttr,
		"description": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional human-readable description of the link tool.",
		},
		"template": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "URL template with optional `{parameter}` placeholders.",
		},
		"parameters": dschema.ListNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Ordered list of input parameters substituted into `template`.",
			NestedObject: dschema.NestedAttributeObject{
				Attributes: map[string]dschema.Attribute{
					"name": dschema.StringAttribute{
						Computed:            true,
						MarkdownDescription: "Parameter name matching a placeholder in `template`.",
					},
					"type": dschema.StringAttribute{
						Computed:            true,
						MarkdownDescription: "JSON Schema parameter type.",
					},
					"description": dschema.StringAttribute{
						Computed:            true,
						MarkdownDescription: "Optional human-readable description of the parameter.",
					},
					"required": dschema.BoolAttribute{
						Computed:            true,
						MarkdownDescription: "Whether the parameter is required when invoking the tool.",
					},
				},
			},
		},
		"tool_mode": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Invocation approval mode (`Auto` or `Manual`).",
		},
	}
}

func (d *LinkToolDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Reads a single custom link tool (`LinkTool`) by name from the configured Azure SRE Agent data-plane instance. Returns a type-mismatch error if the named tool is not a `LinkTool`.",
		Attributes:          linkToolDataSourceAttributes(true),
	}
}

func (d *LinkToolDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *LinkToolDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data LinkToolDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent link tool data source", map[string]any{"name": name})

	env, err := d.client.GetTool(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"Link Tool Not Found",
				fmt.Sprintf("Link tool %q was not found on endpoint %q.", name, d.client.Endpoint()),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Link Tool",
			err.Error(),
		)
		return
	}

	if !client.IsLinkToolType(env.Properties.Type) {
		resp.Diagnostics.AddError(
			"Tool Type Mismatch",
			fmt.Sprintf("Tool %q has type %q, expected %q. Use the matching data source for that tool type instead of data.sreagent_link_tool.", name, env.Properties.Type, client.ToolTypeLink),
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
