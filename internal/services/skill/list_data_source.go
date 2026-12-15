// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package skill

import (
	"context"
	"sort"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/providerdata"
)

var (
	_ datasource.DataSource              = (*SkillsListDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*SkillsListDataSource)(nil)
)

// SkillsListDataSource lists all skills configured on the SRE Agent data plane.
type SkillsListDataSource struct {
	client *client.Client
}

// NewListDataSource constructs the sreagent_skills data source.
func NewListDataSource() datasource.DataSource {
	return &SkillsListDataSource{}
}

func (d *SkillsListDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_skills"
}

func (d *SkillsListDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Lists all custom skills configured on the Azure SRE Agent data-plane instance, sorted deterministically by `name`.",
		Attributes: map[string]dschema.Attribute{
			"skills": dschema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Custom skills configured on the SRE Agent instance.",
				NestedObject: dschema.NestedAttributeObject{
					Attributes: skillDataSourceAttributes(false),
				},
			},
		},
	}
}

func (d *SkillsListDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *SkillsListDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	tflog.Debug(ctx, "Listing SRE Agent skills", map[string]any{
		"endpoint": d.client.Endpoint(),
	})

	envelopes, err := d.client.ListSkills(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to List Skills",
			err.Error(),
		)
		return
	}

	sort.Slice(envelopes, func(i, j int) bool {
		return envelopes[i].Name < envelopes[j].Name
	})

	items := make([]SkillDataSourceModel, 0, len(envelopes))
	for i := range envelopes {
		mapped, diags := mapEnvelopeToDataSourceModel(ctx, &envelopes[i])
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		items = append(items, mapped)
	}

	skillsList, diags := types.ListValueFrom(ctx, skillDataSourceObjectType(), items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := SkillsListDataSourceModel{
		Skills: skillsList,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
