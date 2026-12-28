// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package azure_devops_settings

import (
	dschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
)

const idDescription = "Singleton settings identifier. Always `default`."

var groupDescriptions = map[string]string{
	"code":       "Whether the agent can use the built-in Azure DevOps repository and pull request tools.",
	"work_items": "Whether the agent can use the built-in Azure DevOps work item tools.",
	"pipelines":  "Whether the agent can use the built-in Azure DevOps pipeline tools.",
	"search":     "Whether the agent can use the built-in Azure DevOps search tools.",
	"test_plans": "Whether the agent can use the built-in Azure DevOps test plan tools.",
	"wiki":       "Whether the agent can use the built-in Azure DevOps wiki tools.",
}

func azureDevOpsSettingsResourceSchema() rschema.Schema {
	attrs := map[string]rschema.Attribute{
		"id": rschema.StringAttribute{
			Computed:            true,
			MarkdownDescription: idDescription,
			PlanModifiers: []planmodifier.String{
				stringplanmodifier.UseStateForUnknown(),
			},
		},
	}
	for name, desc := range groupDescriptions {
		attrs[name] = rschema.BoolAttribute{
			Optional:            true,
			Computed:            true,
			Default:             booldefault.StaticBool(true),
			MarkdownDescription: desc + " Defaults to `true`.",
		}
	}
	return rschema.Schema{
		Version: 0,
		MarkdownDescription: "Turns groups of built-in Azure DevOps tools on or off for the whole agent.\n\n" +
			"Manage one instance per agent. If any group is disabled, import the settings first. Terraform enables every omitted group, even if previously disabled. Destroying the resource enables all groups.\n\n" +
			"Changes require the SRE Agent Administrator role. Use `sreagent_azure_devops_auth` to give the agent access to an organization.",
		Attributes: attrs,
	}
}

func azureDevOpsSettingsDataSourceSchema() dschema.Schema {
	attrs := map[string]dschema.Attribute{
		"id": dschema.StringAttribute{Computed: true, MarkdownDescription: idDescription},
	}
	for name, desc := range groupDescriptions {
		attrs[name] = dschema.BoolAttribute{Computed: true, MarkdownDescription: desc}
	}
	return dschema.Schema{
		MarkdownDescription: "Reads which groups of built-in Azure DevOps tools are on for the agent.",
		Attributes:          attrs,
	}
}
