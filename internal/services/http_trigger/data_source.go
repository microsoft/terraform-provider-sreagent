// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package http_trigger implements the sreagent_http_trigger resource and HTTP trigger data sources.
package http_trigger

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
	_ datasource.DataSource              = (*HTTPTriggerDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*HTTPTriggerDataSource)(nil)
)

// HTTPTriggerDataSource reads a single HTTP trigger by name from the SRE Agent data plane.
type HTTPTriggerDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_http_trigger data source.
func NewDataSource() datasource.DataSource {
	return &HTTPTriggerDataSource{}
}

func (d *HTTPTriggerDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_http_trigger"
}

func httpTriggerDataSourceAttributes(nameRequired bool) map[string]dschema.Attribute {
	nameAttr := dschema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Unique name of the HTTP trigger.",
	}
	if nameRequired {
		nameAttr = dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Unique name of the HTTP trigger to look up.",
			Validators:          httpTriggerNameValidators(),
		}
	}

	return map[string]dschema.Attribute{
		"name": nameAttr,
		"agent_prompt": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional prompt sent to the agent when the trigger is called.",
		},
		"description": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional human-readable description of the HTTP trigger.",
		},
		"agent": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional target subagent name that handles the trigger.",
		},
		"agent_mode": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Execution mode used for triggered runs (`readonly`, `review`, or `autonomous`).",
		},
		"model_tier": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional model tier override for triggered runs.",
		},
		"thread_id": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Optional conversation thread GUID reused across triggered runs.",
		},
		"trigger_url": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Server-generated HTTPS webhook URL for invoking the trigger.",
		},
		"trigger_enabled": dschema.BoolAttribute{
			Computed:            true,
			MarkdownDescription: "Whether the HTTP trigger is enabled on the server.",
		},
		"created_by": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Creator identity recorded by the server.",
		},
		"created_at": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "UTC creation timestamp recorded by the server.",
		},
	}
}

func (d *HTTPTriggerDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Reads a single HTTP trigger by name from the configured Azure SRE Agent data-plane instance.",
		Attributes:          httpTriggerDataSourceAttributes(true),
	}
}

func (d *HTTPTriggerDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *HTTPTriggerDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data HTTPTriggerDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent HTTP trigger data source", map[string]any{"name": name})

	env, err := d.client.GetHTTPTrigger(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"HTTP Trigger Not Found",
				fmt.Sprintf("HTTP trigger %q was not found on endpoint %q.", name, d.client.Endpoint()),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read HTTP Trigger",
			err.Error(),
		)
		return
	}

	mapped := mapEnvelopeToDataSourceModel(env)
	resp.Diagnostics.Append(resp.State.Set(ctx, &mapped)...)
}
