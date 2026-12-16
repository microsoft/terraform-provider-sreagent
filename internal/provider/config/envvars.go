// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Environment variable names. SREAGENT_* variables always take precedence over ARM_* fallbacks.
const (
	EnvEndpoint                          = "SREAGENT_ENDPOINT"
	EnvAgentResourceID                   = "SREAGENT_AGENT_RESOURCE_ID"
	EnvSubscriptionID                    = "SREAGENT_SUBSCRIPTION_ID"
	EnvArmSubscriptionID                 = "ARM_SUBSCRIPTION_ID"
	EnvResourceGroupName                 = "SREAGENT_RESOURCE_GROUP_NAME"
	EnvAgentName                         = "SREAGENT_AGENT_NAME"
	EnvTimeout                           = "SREAGENT_TIMEOUT"
	EnvTenantID                          = "SREAGENT_TENANT_ID"
	EnvArmTenantID                       = "ARM_TENANT_ID"
	EnvClientID                          = "SREAGENT_CLIENT_ID"
	EnvArmClientID                       = "ARM_CLIENT_ID"
	EnvClientSecret                      = "SREAGENT_CLIENT_SECRET"
	EnvArmClientSecret                   = "ARM_CLIENT_SECRET"
	EnvClientCertificate                 = "SREAGENT_CLIENT_CERTIFICATE"
	EnvArmClientCertificate              = "ARM_CLIENT_CERTIFICATE"
	EnvClientCertificatePassword         = "SREAGENT_CLIENT_CERTIFICATE_PASSWORD"
	EnvArmClientCertPassword             = "ARM_CLIENT_CERTIFICATE_PASSWORD"
	EnvUseOIDC                           = "SREAGENT_USE_OIDC"
	EnvArmUseOIDC                        = "ARM_USE_OIDC"
	EnvOIDCToken                         = "SREAGENT_OIDC_TOKEN"
	EnvArmOIDCToken                      = "ARM_OIDC_TOKEN"
	EnvOIDCTokenFilePath                 = "SREAGENT_OIDC_TOKEN_FILE_PATH"
	EnvArmOIDCTokenFilePath              = "ARM_OIDC_TOKEN_FILE_PATH"
	EnvOIDCRequestURL                    = "SREAGENT_OIDC_REQUEST_URL"
	EnvArmOIDCRequestURL                 = "ARM_OIDC_REQUEST_URL"
	EnvActionsOIDCRequestURL             = "ACTIONS_ID_TOKEN_REQUEST_URL"
	EnvSystemOIDCRequestURI              = "SYSTEM_OIDCREQUESTURI"
	EnvOIDCRequestToken                  = "SREAGENT_OIDC_REQUEST_TOKEN"
	EnvArmOIDCRequestToken               = "ARM_OIDC_REQUEST_TOKEN"
	EnvActionsOIDCRequestToken           = "ACTIONS_ID_TOKEN_REQUEST_TOKEN"
	EnvSystemAccessToken                 = "SYSTEM_ACCESSTOKEN"
	EnvAzureDevOpsServiceConnectionID    = "SREAGENT_ADO_PIPELINE_SERVICE_CONNECTION_ID"
	EnvArmAzureDevOpsServiceConnectionID = "ARM_ADO_PIPELINE_SERVICE_CONNECTION_ID"
	EnvUseCLI                            = "SREAGENT_USE_CLI"
	EnvArmUseCLI                         = "ARM_USE_CLI"
	EnvUseDevCLI                         = "SREAGENT_USE_DEV_CLI"
	EnvArmUseDevCLI                      = "ARM_USE_DEV_CLI"
	EnvUseMSI                            = "SREAGENT_USE_MSI"
	EnvArmUseMSI                         = "ARM_USE_MSI"
	EnvTokenScope                        = "SREAGENT_TOKEN_SCOPE"
	EnvPreview                           = "SREAGENT_PREVIEW"
)

// EnvLookup resolves an environment variable value, matching os.LookupEnv.
type EnvLookup func(key string) (string, bool)

func defaultEnvLookup(lookup EnvLookup) EnvLookup {
	if lookup != nil {
		return lookup
	}
	return os.LookupEnv
}

// FirstEnv returns the first non-empty trimmed value across the given keys in order.
func FirstEnv(lookup EnvLookup, keys ...string) (string, bool) {
	fn := defaultEnvLookup(lookup)
	for _, k := range keys {
		if v, ok := fn(k); ok && strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v), true
		}
	}
	return "", false
}

// BoolEnv parses the first non-empty boolean environment variable across keys.
func BoolEnv(lookup EnvLookup, keys ...string) (val bool, set bool, err error) {
	fn := defaultEnvLookup(lookup)
	for _, k := range keys {
		if raw, ok := fn(k); ok && strings.TrimSpace(raw) != "" {
			parsed, parseErr := strconv.ParseBool(strings.TrimSpace(raw))
			if parseErr != nil {
				return false, false, fmt.Errorf("invalid boolean value for %s: %w", k, parseErr)
			}
			return parsed, true, nil
		}
	}
	return false, false, nil
}

// DurationEnv parses the first non-empty Go duration string across keys.
func DurationEnv(lookup EnvLookup, keys ...string) (time.Duration, bool, error) {
	fn := defaultEnvLookup(lookup)
	for _, k := range keys {
		if raw, ok := fn(k); ok && strings.TrimSpace(raw) != "" {
			d, err := time.ParseDuration(strings.TrimSpace(raw))
			if err != nil {
				return 0, false, fmt.Errorf("invalid duration for %s: %w", k, err)
			}
			return d, true, nil
		}
	}
	return 0, false, nil
}
