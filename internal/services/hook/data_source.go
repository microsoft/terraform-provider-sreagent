// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package hook implements the sreagent_hook resource and hook data sources.
package hook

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
	_ datasource.DataSource              = (*HookDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*HookDataSource)(nil)
)

// HookDataSource reads a single global hook by name from the SRE Agent data plane.
type HookDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_hook data source.
func NewDataSource() datasource.DataSource {
	return &HookDataSource{}
}

func (d *HookDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_hook"
}

func hookDataSourceAttributes(nameRequired bool) map[string]dschema.Attribute {
	nameAttr := dschema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Unique name of the hook.",
	}
	if nameRequired {
		nameAttr = dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Unique name of the hook to look up.",
			Validators:          hookNameValidators(),
		}
	}

	return map[string]dschema.Attribute{
		"name": nameAttr,
		"event_type": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Agent lifecycle event that triggers the hook (`Start`, `PreToolUse`, `PostToolUse`, or `Stop`).",
		},
		"activation_mode": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Activation mode (`always` or `onDemand`).",
		},
		"description": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional human-readable description of the hook.",
		},
		"type": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Hook execution mode (`prompt` or `command`).",
		},
		"prompt": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "LLM prompt evaluated for prompt hooks.",
		},
		"command": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Shell command executed for command hooks.",
		},
		"script": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Inline script executed for command hooks.",
		},
		"matcher": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Tool-name regular expression or `*` used to match tool invocations.",
		},
		"fail_mode": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Behavior when the hook errors or times out (`Allow` or `Block`).",
		},
		"timeout": dschema.Int64Attribute{
			Computed:            true,
			MarkdownDescription: "Execution timeout in seconds.",
		},
		"max_rejections": dschema.Int64Attribute{
			Computed:            true,
			MarkdownDescription: "Maximum rejection count for `Stop` hooks.",
		},
		"model": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional LLM model name override for hook evaluation.",
		},
		"sources": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Unordered set of trigger sources for `Start` hooks.",
		},
	}
}

func (d *HookDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Reads a single global lifecycle hook by name from the configured Azure SRE Agent data-plane instance.",
		Attributes:          hookDataSourceAttributes(true),
	}
}

func (d *HookDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *HookDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data HookDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent hook data source", map[string]any{"name": name})

	env, err := d.client.GetHook(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"Hook Not Found",
				fmt.Sprintf("Hook %q was not found on endpoint %q.", name, d.client.Endpoint()),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Hook",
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
