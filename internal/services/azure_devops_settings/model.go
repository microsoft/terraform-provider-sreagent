// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package azure_devops_settings

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
)

// AzureDevOpsSettingsModel holds the state of the sreagent_azure_devops_settings resource and data source.
type AzureDevOpsSettingsModel struct {
	ID        types.String `tfsdk:"id"`
	Code      types.Bool   `tfsdk:"code"`
	WorkItems types.Bool   `tfsdk:"work_items"`
	Pipelines types.Bool   `tfsdk:"pipelines"`
	Search    types.Bool   `tfsdk:"search"`
	TestPlans types.Bool   `tfsdk:"test_plans"`
	Wiki      types.Bool   `tfsdk:"wiki"`
}

func toAPISettings(m AzureDevOpsSettingsModel) client.AzureDevOpsSettings {
	return client.AzureDevOpsSettings{
		Code:      m.Code.ValueBool(),
		WorkItems: m.WorkItems.ValueBool(),
		Pipelines: m.Pipelines.ValueBool(),
		Search:    m.Search.ValueBool(),
		TestPlans: m.TestPlans.ValueBool(),
		Wiki:      m.Wiki.ValueBool(),
	}
}

func fromAPISettings(s *client.AzureDevOpsSettings) AzureDevOpsSettingsModel {
	return AzureDevOpsSettingsModel{
		ID:        types.StringValue(singletonID),
		Code:      types.BoolValue(s.Code),
		WorkItems: types.BoolValue(s.WorkItems),
		Pipelines: types.BoolValue(s.Pipelines),
		Search:    types.BoolValue(s.Search),
		TestPlans: types.BoolValue(s.TestPlans),
		Wiki:      types.BoolValue(s.Wiki),
	}
}
