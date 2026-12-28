// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package gitlab_auth

import (
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
)

// GitLabAuthResourceModel holds the state of the sreagent_gitlab_auth resource.
type GitLabAuthResourceModel struct {
	ID           types.String `tfsdk:"id"`
	PatWo        types.String `tfsdk:"pat_wo"`
	PatWoVersion types.Int64  `tfsdk:"pat_wo_version"`
	AuthType     types.String `tfsdk:"auth_type"`
	ExpiresOn    types.String `tfsdk:"expires_on"`
}

// GitLabAuthDataSourceModel holds the state of the sreagent_gitlab_auth data source.
type GitLabAuthDataSourceModel struct {
	ID            types.String `tfsdk:"id"`
	Configured    types.Bool   `tfsdk:"configured"`
	AuthType      types.String `tfsdk:"auth_type"`
	ExpiresOn     types.String `tfsdk:"expires_on"`
	IsHealthy     types.Bool   `tfsdk:"is_healthy"`
	LastError     types.String `tfsdk:"last_error"`
	LastCheckedAt types.String `tfsdk:"last_checked_at"`
}

func resourceState(auth *client.GitLabAuth, patVersion types.Int64) GitLabAuthResourceModel {
	return GitLabAuthResourceModel{
		ID:           types.StringValue(singletonID),
		PatWo:        types.StringNull(),
		PatWoVersion: patVersion,
		AuthType:     types.StringPointerValue(auth.AuthType),
		ExpiresOn:    types.StringPointerValue(auth.ExpiresOn),
	}
}

func dataSourceState(auth *client.GitLabAuth) GitLabAuthDataSourceModel {
	return GitLabAuthDataSourceModel{
		ID:            types.StringValue(singletonID),
		Configured:    types.BoolValue(auth.Configured),
		AuthType:      types.StringPointerValue(auth.AuthType),
		ExpiresOn:     types.StringPointerValue(auth.ExpiresOn),
		IsHealthy:     types.BoolPointerValue(auth.IsHealthy),
		LastError:     types.StringPointerValue(auth.LastError),
		LastCheckedAt: types.StringPointerValue(auth.LastCheckedAt),
	}
}
