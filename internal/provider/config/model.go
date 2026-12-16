// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package config

import (
	"fmt"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/auth"
)

// ProviderModel represents the Terraform HCL schema for the sreagent provider block.
type ProviderModel struct {
	Endpoint                       types.String `tfsdk:"endpoint"`
	AgentResourceID                types.String `tfsdk:"agent_resource_id"`
	SubscriptionID                 types.String `tfsdk:"subscription_id"`
	ResourceGroupName              types.String `tfsdk:"resource_group_name"`
	AgentName                      types.String `tfsdk:"agent_name"`
	Timeout                        types.String `tfsdk:"timeout"`
	TokenScope                     types.String `tfsdk:"token_scope"`
	TenantID                       types.String `tfsdk:"tenant_id"`
	ClientID                       types.String `tfsdk:"client_id"`
	ClientSecret                   types.String `tfsdk:"client_secret"`
	ClientCertificate              types.String `tfsdk:"client_certificate"`
	ClientCertificatePassword      types.String `tfsdk:"client_certificate_password"`
	UseOIDC                        types.Bool   `tfsdk:"use_oidc"`
	OIDCRequestToken               types.String `tfsdk:"oidc_request_token"`
	OIDCRequestURL                 types.String `tfsdk:"oidc_request_url"`
	OIDCToken                      types.String `tfsdk:"oidc_token"`
	OIDCTokenFilePath              types.String `tfsdk:"oidc_token_file_path"`
	AzureDevOpsServiceConnectionID types.String `tfsdk:"azure_devops_service_connection_id"`
	UseCLI                         types.Bool   `tfsdk:"use_cli"`
	UseDevCLI                      types.Bool   `tfsdk:"use_dev_cli"`
	UseMSI                         types.Bool   `tfsdk:"use_msi"`
	Preview                        types.Bool   `tfsdk:"preview"`
}

// Resolved holds effective provider configuration after merging HCL attributes,
// SREAGENT_* environment variables, ARM_* fallbacks, and defaults.
type Resolved struct {
	Endpoint          string
	SubscriptionID    string
	ResourceGroupName string
	AgentName         string
	Timeout           time.Duration
	TokenScope        string
	Preview           bool
	Auth              auth.Config
}

// Resolve merges ProviderModel with environment variables and defaults.
func Resolve(model ProviderModel, lookup EnvLookup) (Resolved, diag.Diagnostics) {
	var diags diag.Diagnostics
	var out Resolved

	out.Endpoint = resolveString(model.Endpoint, lookup, EnvEndpoint)
	out.SubscriptionID = resolveString(model.SubscriptionID, lookup, EnvSubscriptionID, EnvArmSubscriptionID)
	out.ResourceGroupName = resolveString(model.ResourceGroupName, lookup, EnvResourceGroupName)
	out.AgentName = resolveString(model.AgentName, lookup, EnvAgentName)

	if agentResourceID := resolveString(model.AgentResourceID, lookup, EnvAgentResourceID); agentResourceID != "" {
		sub, rg, name, err := ParseAgentResourceID(agentResourceID)
		if err != nil {
			diags.AddError("Invalid agent_resource_id", err.Error())
			return out, diags
		}
		if out.SubscriptionID != "" && !strings.EqualFold(out.SubscriptionID, sub) {
			diags.AddError(
				"Conflicting SRE Agent ARM Coordinates",
				fmt.Sprintf("subscription_id %q does not match agent_resource_id subscription %q.", out.SubscriptionID, sub),
			)
			return out, diags
		}
		if out.ResourceGroupName != "" && !strings.EqualFold(out.ResourceGroupName, rg) {
			diags.AddError(
				"Conflicting SRE Agent ARM Coordinates",
				fmt.Sprintf("resource_group_name %q does not match agent_resource_id resource group %q.", out.ResourceGroupName, rg),
			)
			return out, diags
		}
		if out.AgentName != "" && !strings.EqualFold(out.AgentName, name) {
			diags.AddError(
				"Conflicting SRE Agent ARM Coordinates",
				fmt.Sprintf("agent_name %q does not match agent_resource_id agent %q.", out.AgentName, name),
			)
			return out, diags
		}
		if out.SubscriptionID == "" {
			out.SubscriptionID = sub
		}
		if out.ResourceGroupName == "" {
			out.ResourceGroupName = rg
		}
		if out.AgentName == "" {
			out.AgentName = name
		}
	}

	timeout, err := resolveDuration(model.Timeout, lookup, DefaultTimeout, EnvTimeout)
	if err != nil {
		diags.AddError("Invalid Provider Timeout", err.Error())
		return out, diags
	}
	if timeout <= 0 {
		diags.AddError("Invalid Provider Timeout", "timeout must be a positive duration (for example, \"30s\")")
		return out, diags
	}
	out.Timeout = timeout

	tokenScope := resolveString(model.TokenScope, lookup, EnvTokenScope)
	if tokenScope == "" {
		tokenScope = auth.DefaultDataPlaneScope
	}
	out.TokenScope = tokenScope

	useOIDC, _, err := resolveBool(model.UseOIDC, lookup, EnvUseOIDC, EnvArmUseOIDC)
	if err != nil {
		diags.AddError("Invalid Provider Configuration", err.Error())
		return out, diags
	}
	useCLI, useCLISet, err := resolveBool(model.UseCLI, lookup, EnvUseCLI, EnvArmUseCLI)
	if err != nil {
		diags.AddError("Invalid Provider Configuration", err.Error())
		return out, diags
	}
	useDevCLI, _, err := resolveBool(model.UseDevCLI, lookup, EnvUseDevCLI, EnvArmUseDevCLI)
	if err != nil {
		diags.AddError("Invalid Provider Configuration", err.Error())
		return out, diags
	}
	useMSI, _, err := resolveBool(model.UseMSI, lookup, EnvUseMSI, EnvArmUseMSI)
	if err != nil {
		diags.AddError("Invalid Provider Configuration", err.Error())
		return out, diags
	}
	preview, _, err := resolveBool(model.Preview, lookup, EnvPreview)
	if err != nil {
		diags.AddError("Invalid Provider Configuration", err.Error())
		return out, diags
	}
	out.Preview = preview

	out.Auth = auth.Config{
		TenantID:                       resolveString(model.TenantID, lookup, EnvTenantID, EnvArmTenantID),
		ClientID:                       resolveString(model.ClientID, lookup, EnvClientID, EnvArmClientID),
		ClientSecret:                   resolveString(model.ClientSecret, lookup, EnvClientSecret, EnvArmClientSecret),
		ClientCertificate:              resolveString(model.ClientCertificate, lookup, EnvClientCertificate, EnvArmClientCertificate),
		ClientCertificatePassword:      resolveString(model.ClientCertificatePassword, lookup, EnvClientCertificatePassword, EnvArmClientCertPassword),
		UseOIDC:                        useOIDC,
		OIDCToken:                      resolveString(model.OIDCToken, lookup, EnvOIDCToken, EnvArmOIDCToken),
		OIDCTokenFilePath:              resolveString(model.OIDCTokenFilePath, lookup, EnvOIDCTokenFilePath, EnvArmOIDCTokenFilePath),
		OIDCRequestURL:                 resolveString(model.OIDCRequestURL, lookup, EnvOIDCRequestURL, EnvArmOIDCRequestURL, EnvActionsOIDCRequestURL, EnvSystemOIDCRequestURI),
		OIDCRequestToken:               resolveString(model.OIDCRequestToken, lookup, EnvOIDCRequestToken, EnvArmOIDCRequestToken, EnvActionsOIDCRequestToken, EnvSystemAccessToken),
		AzureDevOpsServiceConnectionID: resolveString(model.AzureDevOpsServiceConnectionID, lookup, EnvAzureDevOpsServiceConnectionID, EnvArmAzureDevOpsServiceConnectionID),
		UseMSI:                         useMSI,
		UseDevCLI:                      useDevCLI,
		UseCLI:                         useCLI,
		UseCLISet:                      useCLISet,
		TokenScope:                     out.TokenScope,
	}

	return out, diags
}

func resolveString(attr types.String, lookup EnvLookup, envKeys ...string) string {
	if !attr.IsNull() && !attr.IsUnknown() {
		if trimmed := strings.TrimSpace(attr.ValueString()); trimmed != "" {
			return trimmed
		}
	}
	if val, ok := FirstEnv(lookup, envKeys...); ok {
		return val
	}
	return ""
}

func resolveBool(attr types.Bool, lookup EnvLookup, envKeys ...string) (val bool, set bool, err error) {
	if !attr.IsNull() && !attr.IsUnknown() {
		return attr.ValueBool(), true, nil
	}
	return BoolEnv(lookup, envKeys...)
}

func resolveDuration(attr types.String, lookup EnvLookup, fallback time.Duration, envKeys ...string) (time.Duration, error) {
	if !attr.IsNull() && !attr.IsUnknown() {
		raw := strings.TrimSpace(attr.ValueString())
		if raw != "" {
			d, err := time.ParseDuration(raw)
			if err != nil {
				return 0, fmt.Errorf("invalid timeout %q: %w", raw, err)
			}
			return d, nil
		}
	}
	if d, ok, err := DurationEnv(lookup, envKeys...); err != nil {
		return 0, err
	} else if ok {
		return d, nil
	}
	return fallback, nil
}

// ParseAgentResourceID parses an Azure SRE Agent ARM resource ID of the form
// /subscriptions/<subscription_id>/resourceGroups/<resource_group_name>/providers/Microsoft.App/agents/<agent_name>.
func ParseAgentResourceID(raw string) (subscriptionID, resourceGroupName, agentName string, err error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || !strings.HasPrefix(trimmed, "/") || strings.ContainsAny(trimmed, "?#") {
		return "", "", "", fmt.Errorf("agent_resource_id %q must be a valid ARM resource ID (/subscriptions/<subscription_id>/resourceGroups/<resource_group_name>/providers/Microsoft.App/agents/<agent_name>)", raw)
	}
	parts := strings.Split(strings.TrimPrefix(trimmed, "/"), "/")
	if len(parts) != 8 ||
		!strings.EqualFold(parts[0], "subscriptions") ||
		!strings.EqualFold(parts[2], "resourceGroups") ||
		!strings.EqualFold(parts[4], "providers") ||
		!strings.EqualFold(parts[5], "Microsoft.App") ||
		!strings.EqualFold(parts[6], "agents") ||
		strings.TrimSpace(parts[1]) == "" ||
		strings.TrimSpace(parts[3]) == "" ||
		strings.TrimSpace(parts[7]) == "" {
		return "", "", "", fmt.Errorf("agent_resource_id %q must match /subscriptions/<subscription_id>/resourceGroups/<resource_group_name>/providers/Microsoft.App/agents/<agent_name>", raw)
	}
	return strings.TrimSpace(parts[1]), strings.TrimSpace(parts[3]), strings.TrimSpace(parts[7]), nil
}
