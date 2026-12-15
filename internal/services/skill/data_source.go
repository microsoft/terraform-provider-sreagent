// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package skill implements the sreagent_skill resource and skill data sources.
package skill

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
	_ datasource.DataSource              = (*SkillDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*SkillDataSource)(nil)
)

// SkillDataSource reads a single skill by name from the SRE Agent data plane.
type SkillDataSource struct {
	client *client.Client
}

// NewDataSource constructs the sreagent_skill data source.
func NewDataSource() datasource.DataSource {
	return &SkillDataSource{}
}

func (d *SkillDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_skill"
}

func skillDataSourceAttributes(nameRequired bool) map[string]dschema.Attribute {
	nameAttr := dschema.StringAttribute{
		Computed:            true,
		MarkdownDescription: "Unique name of the skill.",
	}
	if nameRequired {
		nameAttr = dschema.StringAttribute{
			Required:            true,
			MarkdownDescription: "Unique name of the skill to look up.",
			Validators:          skillNameValidators(),
		}
	}

	return map[string]dschema.Attribute{
		"name": nameAttr,
		"description": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Human-readable description of the skill.",
		},
		"skill_content": dschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: "Primary Markdown instruction body (`SKILL.md`) for the skill.",
		},
		"tools": dschema.SetAttribute{
			ElementType:         types.StringType,
			Computed:            true,
			MarkdownDescription: "Unordered set of tool names enabled for the skill.",
		},
		"additional_files": dschema.SetNestedAttribute{
			Computed:            true,
			MarkdownDescription: "Supplementary UTF-8 files bundled with the skill.",
			NestedObject: dschema.NestedAttributeObject{
				Attributes: map[string]dschema.Attribute{
					"file_path": dschema.StringAttribute{
						Computed:            true,
						MarkdownDescription: "Relative POSIX path of the file inside the skill bundle.",
					},
					"content": dschema.StringAttribute{
						Computed:            true,
						MarkdownDescription: "UTF-8 content of the file.",
					},
				},
			},
		},
	}
}

func (d *SkillDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Reads a single custom skill by name from the configured Azure SRE Agent data-plane instance.",
		Attributes:          skillDataSourceAttributes(true),
	}
}

func (d *SkillDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *SkillDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var data SkillDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	name := data.Name.ValueString()
	tflog.Debug(ctx, "Reading SRE Agent skill data source", map[string]any{"name": name})

	env, err := d.client.GetSkill(ctx, name)
	if err != nil {
		if client.IsNotFound(err) {
			resp.Diagnostics.AddError(
				"Skill Not Found",
				fmt.Sprintf("Skill %q was not found on endpoint %q.", name, d.client.Endpoint()),
			)
			return
		}
		resp.Diagnostics.AddError(
			"Unable to Read Skill",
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
