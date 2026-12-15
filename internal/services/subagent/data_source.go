// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package subagent implements the sreagent_subagent resource and subagent data sources.
package subagent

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
	_ datasource.DataSource              = (*SubagentDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*SubagentDataSource)(nil)
)

// SubagentDataSource reads a single subagent by name from the SRE Agent data plane.
type SubagentDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_subagent data source.
func NewDataSource() datasource.DataSource {
	return &SubagentDataSource{}
}

func (d *SubagentDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_subagent"
}

func subagentHookEntryDataSourceAttributes() map[string]dschema.Attribute {
	return map[string]dschema.Attribute{
		"type": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Execution mode for the hook body (`prompt` or `command`).",
		},
		"prompt": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "LLM prompt evaluated for `prompt` hooks.",
		},
		"command": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Shell command executed for `command` hooks.",
		},
		"script": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Inline script executed for `command` hooks.",
		},
		"matcher": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Tool-name regular expression or `*` used to match tools.",
		},
		"fail_mode": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Behavior when the hook itself errors or times out (`Allow` or `Block`).",
		},
		"timeout": dschema.Int64Attribute{
			Computed:            true,
			MarkdownDescription: "Execution timeout in seconds.",
		},
		"max_rejections": dschema.Int64Attribute{
			Computed:            true,
			MarkdownDescription: "Maximum number of times a `Stop` hook may reject completion.",
		},
		"model": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional LLM model name override for hook evaluation.",
		},
		"sources": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Unordered set of trigger sources that activate a `Start` hook.",
		},
	}
}

func subagentDataSourceAttributes(nameRequired bool) map[string]dschema.Attribute {
	nameAttr := dschema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Unique name of the subagent.",
	}
	if nameRequired {
		nameAttr = dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Unique name of the subagent to look up.",
			Validators:          subagentNameValidators(),
		}
	}

	return map[string]dschema.Attribute{
		"name": nameAttr,
		"instructions": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "System instructions defining the subagent's role and workflow.",
		},
		"handoff_description": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Description explaining to the main agent when to delegate work to this subagent.",
		},
		"tools": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Unordered set of built-in or custom tool names enabled for the subagent.",
		},
		"mcp_tools": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Unordered set of MCP tool names enabled for the subagent.",
		},
		"common_tools": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Unordered set of common tool names enabled for the subagent.",
		},
		"common_prompts": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Unordered set of common prompt names attached to the subagent.",
		},
		"connectors": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Unordered set of connector names enabled for the subagent.",
		},
		"allowed_skills": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Unordered set of skill names permitted for the subagent.",
		},
		"allow_parallel_tool_calls": dschema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether the subagent may invoke multiple tools in parallel.",
		},
		"allow_as_subagent": dschema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether this agent can be invoked as a subagent.",
		},
		"allow_as_top_level_agent": dschema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether this agent can be invoked as a top-level agent.",
		},
		"enable_skills": dschema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether skills are enabled for this subagent.",
		},
		"llm_model_name": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional LLM model name override for the subagent.",
		},
		"temperature": dschema.Float64Attribute{
			Computed:            true,
			MarkdownDescription: "Optional sampling temperature override for the subagent.",
		},
		"hooks": dschema.SingleNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Optional per-subagent lifecycle hooks grouped by event (`start`, `pre_tool_use`, `post_tool_use`, and `stop`). `null` when no hooks are configured.",
			Attributes: map[string]dschema.Attribute{
				"start": dschema.ListNestedAttribute{
					Computed:            true,
					MarkdownDescription: "Ordered list of `Start` hooks configured for this subagent.",
					NestedObject: dschema.NestedAttributeObject{
						Attributes: subagentHookEntryDataSourceAttributes(),
					},
				},
				"pre_tool_use": dschema.ListNestedAttribute{
					Computed:            true,
					MarkdownDescription: "Ordered list of `PreToolUse` hooks configured for this subagent.",
					NestedObject: dschema.NestedAttributeObject{
						Attributes: subagentHookEntryDataSourceAttributes(),
					},
				},
				"post_tool_use": dschema.ListNestedAttribute{
					Computed:            true,
					MarkdownDescription: "Ordered list of `PostToolUse` hooks configured for this subagent.",
					NestedObject: dschema.NestedAttributeObject{
						Attributes: subagentHookEntryDataSourceAttributes(),
					},
				},
				"stop": dschema.ListNestedAttribute{
					Computed:            true,
					MarkdownDescription: "Ordered list of `Stop` hooks configured for this subagent.",
					NestedObject: dschema.NestedAttributeObject{
						Attributes: subagentHookEntryDataSourceAttributes(),
					},
				},
			},
		},
	}
}

func (d *SubagentDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Reads a single custom subagent by name from the configured Azure SRE Agent data-plane instance.",
		Attributes:          subagentDataSourceAttributes(true),
	}
}

func (d *SubagentDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *SubagentDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data SubagentDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent subagent data source", map[string]any{"name": name})

	env, err := d.client.GetSubagent(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"Subagent Not Found",
				fmt.Sprintf("Subagent %q was not found on endpoint %q.", name, d.client.Endpoint()),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Subagent",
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
