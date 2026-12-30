// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package knowledge_file implements the sreagent_knowledge_file resource and companion knowledge file data source.
package knowledge_file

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
	_ datasource.DataSource              = (*KnowledgeFileDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*KnowledgeFileDataSource)(nil)
)

// KnowledgeFileDataSource reads a single knowledge file by name from the SRE Agent data plane.
type KnowledgeFileDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_knowledge_file data source.
func NewDataSource() datasource.DataSource {
	return &KnowledgeFileDataSource{}
}

func (d *KnowledgeFileDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_knowledge_file"
}

func knowledgeFileDataSourceAttributes() map[string]dschema.Attribute {
	return map[string]dschema.Attribute{
		"name": dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Unique name of the knowledge file (`KnowledgeFile` connector) to look up. Names are matched case-insensitively.",
			Validators:          knowledgeFileNameValidators(),
		},
		"file_name": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "File name shown in the Azure SRE Agent portal, including the extension.",
		},
		"description": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Human-readable description of the file.",
		},
		"content_type": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "MIME type stored with the file.",
		},
		"file_size": dschema.Int64Attribute{
			Computed:            true,
			MarkdownDescription: "Size in bytes of the stored file.",
		},
		"created_at": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "UTC timestamp of the first upload.",
		},
		"last_modified_at": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "UTC timestamp of the latest upload.",
		},
	}
}

func (d *KnowledgeFileDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Reads metadata for a single knowledge file (`KnowledgeFile` connector) by name from the configured Azure SRE Agent data-plane instance. The SRE Agent does not return file content, so this data source exposes only file metadata. Looking up a connector of another type fails.",
		Attributes:          knowledgeFileDataSourceAttributes(),
	}
}

func (d *KnowledgeFileDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *KnowledgeFileDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data KnowledgeFileDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent knowledge file data source", map[string]any{"name": name})

	env, err := d.client.GetKnowledgeFile(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"Knowledge File Not Found",
				fmt.Sprintf("Knowledge file %q was not found on endpoint %q.", name, d.client.Endpoint()),
			)
			return
		}
		if client.IsKnowledgeFileTypeMismatch(err) {
			addTypeMismatchError(&resp.Diagnostics, err)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Knowledge File",
			err.Error(),
		)
		return
	}

	mapped := mapEnvelopeToDataSourceModel(env)
	resp.Diagnostics.Append(resp.State.Set(ctx, &mapped)...)
}
