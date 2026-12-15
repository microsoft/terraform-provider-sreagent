// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package kusto_tool implements the sreagent_kusto_tool resource and Kusto tool data sources.
package kusto_tool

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
	_ datasource.DataSource              = (*KustoToolDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*KustoToolDataSource)(nil)
)

// KustoToolDataSource reads a single Kusto tool by name from the SRE Agent data plane.
type KustoToolDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_kusto_tool data source.
func NewDataSource() datasource.DataSource {
	return &KustoToolDataSource{}
}

func (d *KustoToolDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_kusto_tool"
}

func kustoToolDataSourceAttributes(nameRequired bool) map[string]dschema.Attribute {
	nameAttr := dschema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Unique name of the Kusto tool.",
	}
	if nameRequired {
		nameAttr = dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Unique name of the Kusto tool to look up.",
			Validators:          kustoToolNameValidators(),
		}
	}

	return map[string]dschema.Attribute{
		"name": nameAttr,
		"description": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional human-readable description of the Kusto tool.",
		},
		"connector": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional name of the Kusto data connector configured on the SRE Agent instance.",
		},
		"cluster_uri": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional direct Azure Data Explorer cluster URI.",
		},
		"database": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Target Azure Data Explorer database name.",
		},
		"query": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "KQL query string with optional `{parameter}` placeholders.",
		},
		"parameters": dschema.ListNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Ordered list of input parameters substituted into `query`.",
			NestedObject: dschema.NestedAttributeObject{
				Attributes: map[string]dschema.Attribute{
					"name": dschema.StringAttribute{
						Computed:            true,
						MarkdownDescription: "Parameter name matching a placeholder in `query`.",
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

func (d *KustoToolDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Reads a single custom Kusto query tool (`KustoTool`) by name from the configured Azure SRE Agent data-plane instance. Returns a type-mismatch error if the named tool is not a `KustoTool`.",
		Attributes:          kustoToolDataSourceAttributes(true),
	}
}

func (d *KustoToolDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *KustoToolDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data KustoToolDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent Kusto tool data source", map[string]any{"name": name})

	env, err := d.client.GetTool(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"Kusto Tool Not Found",
				fmt.Sprintf("Kusto tool %q was not found on endpoint %q.", name, d.client.Endpoint()),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Kusto Tool",
			err.Error(),
		)
		return
	}

	if !client.IsKustoToolType(env.Properties.Type) {
		resp.Diagnostics.AddError(
			"Tool Type Mismatch",
			fmt.Sprintf("Tool %q has type %q, expected %q. Use the matching data source for that tool type instead of data.sreagent_kusto_tool.", name, env.Properties.Type, client.ToolTypeKusto),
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
