// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package common_prompt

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
	_ datasource.DataSource              = (*CommonPromptsListDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*CommonPromptsListDataSource)(nil)
)

// CommonPromptsListDataSource lists all common prompts configured on the SRE Agent data plane.
type CommonPromptsListDataSource struct {
	client *client.Client
}

// NewListDataSource constructs the sreagent_common_prompts data source.
func NewListDataSource() datasource.DataSource {
	return &CommonPromptsListDataSource{}
}

func (d *CommonPromptsListDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_common_prompts"
}

func (d *CommonPromptsListDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dschema.Schema{
		MarkdownDescription: "Lists all named, reusable prompt snippets (`CommonPrompt`) configured on the Azure SRE Agent data-plane instance, sorted deterministically by `name`. For the agent-wide Custom instructions box, use `data.sreagent_agent_settings`.",
		Attributes: map[string]dschema.Attribute{
			"common_prompts": dschema.ListNestedAttribute{
				Computed:            true,
				MarkdownDescription: "Common prompts configured on the SRE Agent instance.",
				NestedObject: dschema.NestedAttributeObject{
					Attributes: commonPromptDataSourceAttributes(false),
				},
			},
		},
	}
}

func (d *CommonPromptsListDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	if c := providerdata.ClientFromProviderData(req.ProviderData, "Data Source", &resp.Diagnostics); c != nil {
		d.client = c
	}
}

func (d *CommonPromptsListDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	tflog.Debug(ctx, "Listing SRE Agent common prompts", map[string]any{
		"endpoint": d.client.Endpoint(),
	})

	envelopes, err := d.client.ListCommonPrompts(ctx)
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to List Common Prompts",
			err.Error(),
		)
		return
	}

	sort.Slice(envelopes, func(i, j int) bool {
		return envelopes[i].Name < envelopes[j].Name
	})

	items := make([]CommonPromptDataSourceModel, 0, len(envelopes))
	for i := range envelopes {
		items = append(items, mapEnvelopeToDataSourceModel(&envelopes[i]))
	}

	listVal, diags := types.ListValueFrom(ctx, commonPromptDataSourceObjectType(), items)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	state := CommonPromptsListDataSourceModel{
		CommonPrompts: listVal,
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
