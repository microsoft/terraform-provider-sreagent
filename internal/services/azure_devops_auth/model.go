// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package azure_devops_auth

import (
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/tfconv"
)

// AzureDevOpsAuthResourceModel maps the sreagent_azure_devops_auth resource schema.
type AzureDevOpsAuthResourceModel struct {
	Name              types.String `tfsdk:"name"`
	AuthType          types.String `tfsdk:"auth_type"`
	PatWo             types.String `tfsdk:"pat_wo"`
	PatWoVersion      types.Int64  `tfsdk:"pat_wo_version"`
	Identity          types.String `tfsdk:"identity"`
	FederatedClientID types.String `tfsdk:"federated_client_id"`
	FederatedTenantID types.String `tfsdk:"federated_tenant_id"`
	OrganizationName  types.String `tfsdk:"organization_name"`
	ExpiresOn         types.String `tfsdk:"expires_on"`
}

// AzureDevOpsAuthDataSourceModel maps both data.sreagent_azure_devops_auth and items in
// data.sreagent_azure_devops_auths.azure_devops_auths. Write-only attributes are never exposed on data sources.
type AzureDevOpsAuthDataSourceModel struct {
	Name              types.String `tfsdk:"name"`
	AuthType          types.String `tfsdk:"auth_type"`
	Identity          types.String `tfsdk:"identity"`
	FederatedClientID types.String `tfsdk:"federated_client_id"`
	FederatedTenantID types.String `tfsdk:"federated_tenant_id"`
	OrganizationName  types.String `tfsdk:"organization_name"`
	ExpiresOn         types.String `tfsdk:"expires_on"`
	IsHealthy         types.Bool   `tfsdk:"is_healthy"`
	LastError         types.String `tfsdk:"last_error"`
	LastCheckedAt     types.String `tfsdk:"last_checked_at"`
}

// AzureDevOpsAuthsListDataSourceModel maps the data.sreagent_azure_devops_auths list data source schema.
type AzureDevOpsAuthsListDataSourceModel struct {
	AzureDevOpsAuths types.List `tfsdk:"azure_devops_auths"`
}

func azureDevOpsAuthDataSourceAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":                types.StringType,
		"auth_type":           types.StringType,
		"identity":            types.StringType,
		"federated_client_id": types.StringType,
		"federated_tenant_id": types.StringType,
		"organization_name":   types.StringType,
		"expires_on":          types.StringType,
		"is_healthy":          types.BoolType,
		"last_error":          types.StringType,
		"last_checked_at":     types.StringType,
	}
}

func azureDevOpsAuthDataSourceObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: azureDevOpsAuthDataSourceAttrTypes()}
}

// toAPIUpsertRequest converts a Terraform resource plan and write-only config secret into an
// AzureDevOpsAuthUpsertRequest. patWo must come from req.Config, never req.Plan or req.State.
func toAPIUpsertRequest(plan AzureDevOpsAuthResourceModel, patWo string) client.AzureDevOpsAuthUpsertRequest {
	orgName := strings.ToLower(plan.Name.ValueString())
	if !plan.OrganizationName.IsNull() && !plan.OrganizationName.IsUnknown() {
		orgName = plan.OrganizationName.ValueString()
	}

	req := client.AzureDevOpsAuthUpsertRequest{
		AuthType: plan.AuthType.ValueString(),
		Scope: &client.AzureDevOpsAuthScope{
			OrganizationName: orgName,
		},
	}

	switch plan.AuthType.ValueString() {
	case "Pat":
		req.PAT = patWo
	case "ManagedIdentity":
		req.Identity = tfconv.OptionalStringPtr(plan.Identity)
		req.FederatedClientID = tfconv.OptionalStringPtr(plan.FederatedClientID)
		req.FederatedTenantID = tfconv.OptionalStringPtr(plan.FederatedTenantID)
	}

	return req
}

func orgNameFromAPI(auth *client.AzureDevOpsAuth, prior types.String) types.String {
	apiOrg := strings.ToLower(auth.Name)
	if auth.Scope != nil && strings.TrimSpace(auth.Scope.OrganizationName) != "" {
		apiOrg = auth.Scope.OrganizationName
	}
	return tfconv.PreserveCaseName(apiOrg, prior)
}

// fromAPIView maps a data-plane AzureDevOpsAuth view into Terraform resource state.
// PatWo is always set to types.StringNull() so secrets are never persisted in state.
func fromAPIView(auth *client.AzureDevOpsAuth, prior AzureDevOpsAuthResourceModel) AzureDevOpsAuthResourceModel {
	patVersion := types.Int64Null()
	if auth.AuthType == "Pat" && !prior.PatWoVersion.IsNull() && !prior.PatWoVersion.IsUnknown() {
		patVersion = prior.PatWoVersion
	}

	return AzureDevOpsAuthResourceModel{
		Name:              tfconv.PreserveCaseName(auth.Name, prior.Name),
		AuthType:          tfconv.NormalizeStringValue(auth.AuthType),
		PatWo:             types.StringNull(),
		PatWoVersion:      patVersion,
		Identity:          tfconv.NormalizeOptionalString(auth.Identity),
		FederatedClientID: tfconv.NormalizeOptionalString(auth.FederatedClientID),
		FederatedTenantID: tfconv.NormalizeOptionalString(auth.FederatedTenantID),
		OrganizationName:  orgNameFromAPI(auth, prior.OrganizationName),
		ExpiresOn:         tfconv.NormalizeOptionalString(auth.ExpiresOn),
	}
}

func mapViewToDataSourceModel(auth *client.AzureDevOpsAuth) AzureDevOpsAuthDataSourceModel {
	isHealthy := types.BoolNull()
	if auth.IsHealthy != nil {
		isHealthy = types.BoolValue(*auth.IsHealthy)
	}

	return AzureDevOpsAuthDataSourceModel{
		Name:              types.StringValue(auth.Name),
		AuthType:          tfconv.NormalizeStringValue(auth.AuthType),
		Identity:          tfconv.NormalizeOptionalString(auth.Identity),
		FederatedClientID: tfconv.NormalizeOptionalString(auth.FederatedClientID),
		FederatedTenantID: tfconv.NormalizeOptionalString(auth.FederatedTenantID),
		OrganizationName:  orgNameFromAPI(auth, types.StringNull()),
		ExpiresOn:         tfconv.NormalizeOptionalString(auth.ExpiresOn),
		IsHealthy:         isHealthy,
		LastError:         tfconv.NormalizeOptionalString(auth.LastError),
		LastCheckedAt:     tfconv.NormalizeOptionalString(auth.LastCheckedAt),
	}
}
