// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package core implements the SRE Agent provider schema and configuration
// without registering any service. internal/provider wires every resource and
// data source; unit tests register only the services they exercise so a change
// in one service does not invalidate the test cache of every other service.
package core

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/auth"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	providerconfig "github.com/microsoft/terraform-provider-sreagent/internal/provider/config"
)

var _ provider.Provider = (*SREAgentProvider)(nil)

// Options configures a provider instance. Resources and DataSources list the
// registered services; the remaining fields are test overrides.
type Options struct {
	Version       string
	Credential    auth.TokenCredential
	LookupEnv     providerconfig.EnvLookup
	ARMEndpoint   string
	RetryBackoffs []time.Duration
	Resources     []func() resource.Resource
	DataSources   []func() datasource.DataSource
}

// SREAgentProvider implements the Terraform Plugin Framework v6 provider for Azure SRE Agent.
type SREAgentProvider struct {
	version       string
	credential    auth.TokenCredential
	lookupEnv     providerconfig.EnvLookup
	armEndpoint   string
	retryBackoffs []time.Duration
	resources     []func() resource.Resource
	dataSources   []func() datasource.DataSource
}

// New returns a provider constructor configured with opts.
func New(opts Options) func() provider.Provider {
	return func() provider.Provider {
		return &SREAgentProvider{
			version:       opts.Version,
			credential:    opts.Credential,
			lookupEnv:     opts.LookupEnv,
			armEndpoint:   opts.ARMEndpoint,
			retryBackoffs: opts.RetryBackoffs,
			resources:     opts.Resources,
			dataSources:   opts.DataSources,
		}
	}
}

func (p *SREAgentProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = providerconfig.ProviderName
	resp.Version = p.version
}

func (p *SREAgentProvider) Schema(_ context.Context, _ provider.SchemaRequest, resp *provider.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Interact with the Azure SRE Agent data plane using Microsoft Entra authentication.",
		Attributes: map[string]schema.Attribute{
			"endpoint": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Base URL of the SRE Agent data-plane endpoint (for example `https://<agent>.azuresre.ai`, or an `endpoint` output exported from a separate control-plane root module). Can also be set with `SREAGENT_ENDPOINT`. Omit to discover the endpoint from Azure Resource Manager using `agent_resource_id` or `subscription_id`, `resource_group_name`, and `agent_name`.",
			},
			"agent_resource_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Full Azure Resource Manager ID of the SRE Agent (`/subscriptions/<subscription_id>/resourceGroups/<resource_group_name>/providers/Microsoft.App/agents/<agent_name>`, for example exported from a separate control-plane root module), used for ARM endpoint discovery when `endpoint` is omitted. Can also be set with `SREAGENT_AGENT_RESOURCE_ID`.",
			},
			"subscription_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Azure subscription ID containing the SRE Agent resource, used for ARM endpoint discovery when `endpoint` and `agent_resource_id` are omitted. Can also be set with `SREAGENT_SUBSCRIPTION_ID` or `ARM_SUBSCRIPTION_ID`.",
			},
			"resource_group_name": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Azure resource group name containing the SRE Agent resource, used for ARM endpoint discovery when `endpoint` and `agent_resource_id` are omitted. Can also be set with `SREAGENT_RESOURCE_GROUP_NAME`.",
			},
			"agent_name": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Azure SRE Agent resource name (`Microsoft.App/agents`), used for ARM endpoint discovery when `endpoint` and `agent_resource_id` are omitted. Can also be set with `SREAGENT_AGENT_NAME`.",
			},
			"timeout": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Default HTTP client timeout as a Go duration string (for example `30s` or `2m`). Defaults to `30s`. Can also be set with `SREAGENT_TIMEOUT`.",
			},
			"token_scope": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional Microsoft Entra OAuth2 scope override for data-plane API tokens. Defaults to `https://azuresre.dev/.default`. Can also be set with `SREAGENT_TOKEN_SCOPE`.",
			},
			"tenant_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Microsoft Entra tenant ID. Can also be set with `SREAGENT_TENANT_ID` or `ARM_TENANT_ID`.",
			},
			"client_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Microsoft Entra application (client) ID or user-assigned managed identity client ID. Can also be set with `SREAGENT_CLIENT_ID` or `ARM_CLIENT_ID`.",
			},
			"client_secret": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Client secret for service principal authentication. Can also be set with `SREAGENT_CLIENT_SECRET` or `ARM_CLIENT_SECRET`.",
			},
			"client_certificate": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "PEM certificate and key, base64-encoded PKCS#12/PEM payload, or path to a certificate file for service principal authentication. Can also be set with `SREAGENT_CLIENT_CERTIFICATE` or `ARM_CLIENT_CERTIFICATE`.",
			},
			"client_certificate_password": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Password used to decrypt `client_certificate` when encrypted. Can also be set with `SREAGENT_CLIENT_CERTIFICATE_PASSWORD` or `ARM_CLIENT_CERTIFICATE_PASSWORD`.",
			},
			"use_oidc": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Enable OpenID Connect (OIDC) federated authentication. Can also be set with `SREAGENT_USE_OIDC` or `ARM_USE_OIDC`.",
			},
			"oidc_request_token": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Bearer token used to request an OIDC ID token from `oidc_request_url`. Can also be set with `SREAGENT_OIDC_REQUEST_TOKEN`, `ARM_OIDC_REQUEST_TOKEN`, `ACTIONS_ID_TOKEN_REQUEST_TOKEN`, or `SYSTEM_ACCESSTOKEN`.",
			},
			"oidc_request_url": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "URL of the OIDC token endpoint (for example GitHub Actions or Azure DevOps Pipelines). Can also be set with `SREAGENT_OIDC_REQUEST_URL`, `ARM_OIDC_REQUEST_URL`, `ACTIONS_ID_TOKEN_REQUEST_URL`, or `SYSTEM_OIDCREQUESTURI`.",
			},
			"oidc_token": schema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				MarkdownDescription: "Inline OIDC ID token for federated authentication. Can also be set with `SREAGENT_OIDC_TOKEN` or `ARM_OIDC_TOKEN`.",
			},
			"oidc_token_file_path": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Path to a file containing an OIDC ID token for federated authentication. Can also be set with `SREAGENT_OIDC_TOKEN_FILE_PATH` or `ARM_OIDC_TOKEN_FILE_PATH`.",
			},
			"azure_devops_service_connection_id": schema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Azure DevOps Pipelines service connection ID used with OIDC workload identity federation. Can also be set with `SREAGENT_ADO_PIPELINE_SERVICE_CONNECTION_ID` or `ARM_ADO_PIPELINE_SERVICE_CONNECTION_ID`.",
			},
			"use_cli": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Enable Azure CLI (`az`) authentication. Enabled by default when no other authentication method is configured. Can also be set with `SREAGENT_USE_CLI` or `ARM_USE_CLI`.",
			},
			"use_dev_cli": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Enable Azure Developer CLI (`azd`) authentication. Can also be set with `SREAGENT_USE_DEV_CLI` or `ARM_USE_DEV_CLI`.",
			},
			"use_msi": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Enable Azure Managed Identity authentication. Can also be set with `SREAGENT_USE_MSI` or `ARM_USE_MSI`.",
			},
			"preview": schema.BoolAttribute{
				Optional:            true,
				MarkdownDescription: "Enable preview resources and data sources. Defaults to `false`. Can also be set with the `SREAGENT_PREVIEW` environment variable.",
			},
		},
	}
}

func (p *SREAgentProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var data providerconfig.ProviderModel

	resp.Diagnostics.Append(req.Config.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	checkUnknowns(data, resp)
	if resp.Diagnostics.HasError() {
		return
	}

	resolved, diags := providerconfig.Resolve(data, p.lookupEnv)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	hasEndpoint := resolved.Endpoint != ""
	hasARMCoords := resolved.SubscriptionID != "" && resolved.ResourceGroupName != "" && resolved.AgentName != ""
	if !hasEndpoint && !hasARMCoords {
		resp.Diagnostics.AddAttributeError(
			path.Root("endpoint"),
			"Missing SRE Agent Endpoint or ARM Coordinates",
			"Configure `endpoint` (`SREAGENT_ENDPOINT`), `agent_resource_id` (`SREAGENT_AGENT_RESOURCE_ID`), or all three ARM discovery attributes: `subscription_id` (`SREAGENT_SUBSCRIPTION_ID`/`ARM_SUBSCRIPTION_ID`), `resource_group_name` (`SREAGENT_RESOURCE_GROUP_NAME`), and `agent_name` (`SREAGENT_AGENT_NAME`).",
		)
		return
	}

	cred := p.credential
	var method auth.Method = "custom"
	if cred == nil {
		var err error
		cred, method, err = auth.NewCredential(resolved.Auth)
		if err != nil {
			resp.Diagnostics.AddError(
				"Unable to Configure Azure Authentication",
				err.Error(),
			)
			return
		}
	}

	endpoint := resolved.Endpoint
	if endpoint == "" {
		discovered, err := client.DiscoverAgentEndpoint(ctx, client.ARMDiscoveryOptions{
			ARMEndpoint:       p.armEndpoint,
			SubscriptionID:    resolved.SubscriptionID,
			ResourceGroupName: resolved.ResourceGroupName,
			AgentName:         resolved.AgentName,
			ProviderVersion:   p.version,
			Timeout:           resolved.Timeout,
			RetryBackoffs:     p.retryBackoffs,
			Credential:        cred,
		})
		if err != nil {
			resp.Diagnostics.AddError(
				"Unable to Discover SRE Agent Endpoint",
				err.Error(),
			)
			return
		}
		endpoint = discovered
	}

	agentResourceID := ""
	if hasARMCoords {
		agentResourceID = fmt.Sprintf(
			"/subscriptions/%s/resourceGroups/%s/providers/Microsoft.App/agents/%s",
			resolved.SubscriptionID,
			resolved.ResourceGroupName,
			resolved.AgentName,
		)
	}

	apiClient, err := client.New(client.Options{
		Endpoint:          endpoint,
		AgentResourceID:   agentResourceID,
		SubscriptionID:    resolved.SubscriptionID,
		ResourceGroupName: resolved.ResourceGroupName,
		AgentName:         resolved.AgentName,
		TenantID:          resolved.Auth.TenantID,
		TokenScope:        resolved.TokenScope,
		ProviderVersion:   p.version,
		Timeout:           resolved.Timeout,
		RetryBackoffs:     p.retryBackoffs,
		Credential:        cred,
		Preview:           resolved.Preview,
	})
	if err != nil {
		resp.Diagnostics.AddError(
			"Unable to Create SRE Agent Client",
			err.Error(),
		)
		return
	}

	tflog.Debug(ctx, "Configured SRE Agent provider", map[string]any{
		"endpoint":    apiClient.Endpoint(),
		"auth_method": string(method),
		"preview":     apiClient.PreviewEnabled(),
	})

	resp.DataSourceData = apiClient
	resp.ResourceData = apiClient
}

func (p *SREAgentProvider) Resources(_ context.Context) []func() resource.Resource {
	return p.resources
}

func (p *SREAgentProvider) DataSources(_ context.Context) []func() datasource.DataSource {
	return p.dataSources
}

func checkUnknowns(data providerconfig.ProviderModel, resp *provider.ConfigureResponse) {
	unknownFields := []struct {
		name      string
		isUnknown bool
		isTarget  bool
	}{
		{"endpoint", data.Endpoint.IsUnknown(), true},
		{"agent_resource_id", data.AgentResourceID.IsUnknown(), true},
		{"subscription_id", data.SubscriptionID.IsUnknown(), true},
		{"resource_group_name", data.ResourceGroupName.IsUnknown(), true},
		{"agent_name", data.AgentName.IsUnknown(), true},
		{"timeout", data.Timeout.IsUnknown(), false},
		{"token_scope", data.TokenScope.IsUnknown(), false},
		{"tenant_id", data.TenantID.IsUnknown(), false},
		{"client_id", data.ClientID.IsUnknown(), false},
		{"client_secret", data.ClientSecret.IsUnknown(), false},
		{"client_certificate", data.ClientCertificate.IsUnknown(), false},
		{"client_certificate_password", data.ClientCertificatePassword.IsUnknown(), false},
		{"use_oidc", data.UseOIDC.IsUnknown(), false},
		{"oidc_request_token", data.OIDCRequestToken.IsUnknown(), false},
		{"oidc_request_url", data.OIDCRequestURL.IsUnknown(), false},
		{"oidc_token", data.OIDCToken.IsUnknown(), false},
		{"oidc_token_file_path", data.OIDCTokenFilePath.IsUnknown(), false},
		{"azure_devops_service_connection_id", data.AzureDevOpsServiceConnectionID.IsUnknown(), false},
		{"use_cli", data.UseCLI.IsUnknown(), false},
		{"use_dev_cli", data.UseDevCLI.IsUnknown(), false},
		{"use_msi", data.UseMSI.IsUnknown(), false},
		{"preview", data.Preview.IsUnknown(), false},
	}

	for _, f := range unknownFields {
		if f.isUnknown {
			detail := "The provider cannot be configured because " + f.name + " is not known at plan time. Set a static value or apply dependencies before configuring the provider."
			if f.isTarget {
				detail = "The provider cannot be configured because " + f.name + " is not known at plan time. Create the Azure SRE Agent control-plane resource (azapi_resource Microsoft.App/agents, or azurerm_sre_agent once available) in a separate Terraform root module and pass its exported endpoint or resource ID into the root module that configures provider \"sreagent\"."
			}
			resp.Diagnostics.AddAttributeError(
				path.Root(f.name),
				"Unknown SRE Agent Provider Configuration",
				detail,
			)
		}
	}
}
