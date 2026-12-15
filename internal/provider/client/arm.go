// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/microsoft/terraform-provider-sreagent/internal/auth"
	providerconfig "github.com/microsoft/terraform-provider-sreagent/internal/provider/config"
)

// Control-plane ARM REST specification:
// https://github.com/Azure/azure-rest-api-specs/blob/main/specification/app/resource-manager/Microsoft.App/SreAgent/stable/2026-07-01/sreagent.json
// When the live ARM response disagrees with the published specification, the live response wins.
const armAgentsAPIVersion = "2026-07-01"

// ARMDiscoveryOptions configures ARM control-plane lookup of an SRE Agent data-plane endpoint.
type ARMDiscoveryOptions struct {
	ARMEndpoint       string
	ARMScope          string
	SubscriptionID    string
	ResourceGroupName string
	AgentName         string
	ProviderVersion   string
	Timeout           time.Duration
	RetryBackoffs     []time.Duration
	Credential        auth.TokenCredential
	HTTPClient        *http.Client
}

// DiscoverAgentEndpoint resolves properties.agentEndpoint from Azure Resource Manager
// using GET /subscriptions/{sub}/resourceGroups/{rg}/providers/Microsoft.App/agents/{name}?api-version=2026-07-01.
func DiscoverAgentEndpoint(ctx context.Context, opts ARMDiscoveryOptions) (string, error) {
	if opts.Credential == nil {
		return "", errors.New("credential is required for ARM endpoint discovery")
	}

	sub := strings.TrimSpace(opts.SubscriptionID)
	rg := strings.TrimSpace(opts.ResourceGroupName)
	agentName := strings.TrimSpace(opts.AgentName)
	if sub == "" || rg == "" || agentName == "" {
		return "", errors.New("subscription_id, resource_group_name, and agent_name are all required for ARM endpoint discovery")
	}

	armEndpoint := strings.TrimSpace(opts.ARMEndpoint)
	if armEndpoint == "" {
		armEndpoint = auth.DefaultARMEndpoint
	}
	armEndpoint, err := normalizeEndpoint(armEndpoint)
	if err != nil {
		return "", fmt.Errorf("invalid ARM endpoint: %w", err)
	}

	armScope := strings.TrimSpace(opts.ARMScope)
	if armScope == "" {
		armScope = auth.DefaultARMScope
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = providerconfig.DefaultTimeout
	}
	httpClient := opts.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{Timeout: timeout}
	}

	retryBackoffs := opts.RetryBackoffs
	if retryBackoffs == nil {
		retryBackoffs = DefaultRetryBackoffs
	}

	userAgent := buildUserAgent(opts.ProviderVersion)
	targetURL := fmt.Sprintf(
		"%s/subscriptions/%s/resourceGroups/%s/providers/Microsoft.App/agents/%s?api-version=%s",
		armEndpoint,
		url.PathEscape(sub),
		url.PathEscape(rg),
		url.PathEscape(agentName),
		armAgentsAPIVersion,
	)

	for attempt := 0; ; attempt++ {
		token, err := opts.Credential.GetToken(ctx, policy.TokenRequestOptions{
			Scopes: []string{armScope},
		})
		if err != nil {
			return "", fmt.Errorf("acquiring Azure Resource Manager access token for scope %q: %w", armScope, err)
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, targetURL, nil)
		if err != nil {
			return "", fmt.Errorf("creating ARM discovery request: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+token.Token)
		req.Header.Set("User-Agent", userAgent)
		req.Header.Set("Accept", "application/json")

		resp, err := httpClient.Do(req)
		if err != nil {
			return "", fmt.Errorf("querying Azure Resource Manager for SRE Agent %q: %w", agentName, err)
		}

		rawBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
		_ = resp.Body.Close()
		if readErr != nil {
			return "", fmt.Errorf("reading ARM discovery response: %w", readErr)
		}

		requestID := strings.TrimSpace(resp.Header.Get("x-ms-request-id"))
		correlationID := strings.TrimSpace(resp.Header.Get("x-ms-correlation-request-id"))
		logFields := map[string]any{
			"method":     http.MethodGet,
			"path":       req.URL.Path,
			"status":     resp.StatusCode,
			"request_id": requestID,
		}
		if correlationID != "" {
			logFields["correlation_request_id"] = correlationID
		}
		tflog.Debug(ctx, "SRE Agent ARM discovery request completed", logFields)

		if isRetryableStatus(resp.StatusCode) && attempt < len(retryBackoffs) {
			if err := sleepWithContext(ctx, retryBackoffs[attempt]); err != nil {
				return "", err
			}
			continue
		}

		if resp.StatusCode >= 400 {
			return "", &APIError{
				StatusCode:           resp.StatusCode,
				Method:               http.MethodGet,
				URL:                  targetURL,
				Body:                 strings.TrimSpace(string(rawBody)),
				RequestID:            requestID,
				CorrelationRequestID: correlationID,
			}
		}

		var payload struct {
			Properties struct {
				AgentEndpoint string `json:"agentEndpoint"`
			} `json:"properties"`
		}
		if err := json.Unmarshal(rawBody, &payload); err != nil {
			return "", fmt.Errorf("decoding ARM discovery response for SRE Agent %q: %w", agentName, err)
		}

		if strings.TrimSpace(payload.Properties.AgentEndpoint) == "" {
			return "", fmt.Errorf("ARM resource Microsoft.App/agents/%s did not return properties.agentEndpoint", agentName)
		}

		return normalizeEndpoint(payload.Properties.AgentEndpoint)
	}
}
