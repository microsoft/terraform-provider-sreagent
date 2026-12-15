// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package python_tool implements the sreagent_python_tool resource and Python tool data sources.
package python_tool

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
	_ datasource.DataSource              = (*PythonToolDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*PythonToolDataSource)(nil)
)

// PythonToolDataSource reads a single Python function tool by name from the SRE Agent data plane.
type PythonToolDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_python_tool data source.
func NewDataSource() datasource.DataSource {
	return &PythonToolDataSource{}
}

func (d *PythonToolDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_python_tool"
}

func pythonToolDataSourceAttributes(nameRequired bool) map[string]dschema.Attribute {
	nameAttr := dschema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Unique name of the Python tool.",
	}
	if nameRequired {
		nameAttr = dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Unique name of the Python tool to look up.",
			Validators:          pythonToolNameValidators(),
		}
	}

	return map[string]dschema.Attribute{
		"name": nameAttr,
		"description": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional human-readable description of the Python tool.",
		},
		"function_code": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Inline Python source code executed by the tool.",
		},
		"parameters": dschema.ListNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Ordered list of input parameters accepted by the Python function.",
			NestedObject: dschema.NestedAttributeObject{
				Attributes: map[string]dschema.Attribute{
					"name": dschema.StringAttribute{
						Computed:            true,
						MarkdownDescription: "Parameter name passed to the Python function.",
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
		"timeout_seconds": dschema.Int64Attribute{
			Computed:            true,
			MarkdownDescription: "Execution timeout in seconds.",
		},
		"dependencies": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Unordered set of pip package requirements installed for the Python function.",
		},
		"auth_enabled": dschema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether Microsoft Entra managed identity authentication is enabled.",
		},
		"auth_scopes": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Unordered set of Microsoft Entra OAuth2 scopes requested when `auth_enabled` is `true`.",
		},
		"tool_mode": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Invocation approval mode (`Auto` or `Manual`).",
		},
	}
}

func (d *PythonToolDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Reads a single custom Python function tool (`PythonFunctionTool`) by name from the configured Azure SRE Agent data-plane instance. Accepts `PythonFunctionTool` and legacy `PythonTool`, and returns a type-mismatch error for other tool types.",
		Attributes:          pythonToolDataSourceAttributes(true),
	}
}

func (d *PythonToolDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *PythonToolDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data PythonToolDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent Python tool data source", map[string]any{"name": name})

	env, err := d.client.GetTool(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"Python Tool Not Found",
				fmt.Sprintf("Python tool %q was not found on endpoint %q.", name, d.client.Endpoint()),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Python Tool",
			err.Error(),
		)
		return
	}

	if !client.IsPythonToolType(env.Properties.Type) {
		resp.Diagnostics.AddError(
			"Tool Type Mismatch",
			fmt.Sprintf("Tool %q has type %q, expected %q. Use the matching data source for that tool type instead of data.sreagent_python_tool.", name, env.Properties.Type, client.ToolTypePythonFunction),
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
