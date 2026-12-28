// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
)

const azureDevOpsSettingsPath = "/api/v2/azuredevops/config"

// AzureDevOpsSettings holds the switches for each group of built-in Azure DevOps tools.
type AzureDevOpsSettings struct {
	Code      bool `json:"code"`
	WorkItems bool `json:"workItems"`
	Pipelines bool `json:"pipelines"`
	Search    bool `json:"search"`
	TestPlans bool `json:"testPlans"`
	Wiki      bool `json:"wiki"`
	OwnershipFields
}

// DefaultAzureDevOpsSettings returns the settings of an agent that was never configured: every group is on.
func DefaultAzureDevOpsSettings() AzureDevOpsSettings {
	return AzureDevOpsSettings{Code: true, WorkItems: true, Pipelines: true, Search: true, TestPlans: true, Wiki: true}
}

// GetAzureDevOpsSettings fetches the agent-wide Azure DevOps tool settings.
func (c *Client) GetAzureDevOpsSettings(ctx context.Context) (*AzureDevOpsSettings, error) {
	raw, err := c.doRaw(ctx, http.MethodGet, azureDevOpsSettingsPath, nil)
	if err != nil {
		return nil, err
	}
	return decodeAzureDevOpsSettings(raw, http.MethodGet)
}

// CreateAzureDevOpsSettings only adopts settings with every group enabled.
func (c *Client) CreateAzureDevOpsSettings(ctx context.Context, settings AzureDevOpsSettings) (*AzureDevOpsSettings, error) {
	return c.putAzureDevOpsSettings(ctx, settings, true)
}

// UpdateAzureDevOpsSettings replaces all six switches and keeps unmodeled server keys.
func (c *Client) UpdateAzureDevOpsSettings(ctx context.Context, settings AzureDevOpsSettings) (*AzureDevOpsSettings, error) {
	return c.putAzureDevOpsSettings(ctx, settings, false)
}

func (c *Client) putAzureDevOpsSettings(ctx context.Context, settings AzureDevOpsSettings, create bool) (*AzureDevOpsSettings, error) {
	existing, err := c.doRaw(ctx, http.MethodGet, azureDevOpsSettingsPath, nil)
	if err != nil {
		return nil, err
	}
	current, err := decodeAzureDevOpsSettings(existing, http.MethodGet)
	if err != nil {
		return nil, err
	}
	if len(current.Detail()) != 0 {
		return nil, fmt.Errorf("the Azure DevOps settings are externally managed")
	}
	if create && *current != DefaultAzureDevOpsSettings() {
		return nil, fmt.Errorf("%w: Azure DevOps tool groups are disabled", ErrAlreadyExists)
	}
	payload, err := mergeUnmodeledProperties(slices.Concat([]byte(`{"properties":`), existing, []byte(`}`)), settings)
	if err != nil {
		return nil, fmt.Errorf("merging unmodeled Azure DevOps settings: %w", err)
	}
	raw, err := c.doRaw(ctx, http.MethodPut, azureDevOpsSettingsPath, payload)
	if err != nil {
		return nil, err
	}
	return decodeAzureDevOpsSettings(raw, http.MethodPut)
}

func decodeAzureDevOpsSettings(raw []byte, method string) (*AzureDevOpsSettings, error) {
	var settings AzureDevOpsSettings
	if err := json.Unmarshal(raw, &settings); err != nil {
		return nil, fmt.Errorf("decoding %s Azure DevOps settings response: %w", method, err)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(raw, &fields); err != nil {
		return nil, fmt.Errorf("decoding %s Azure DevOps settings fields: %w", method, err)
	}
	for _, key := range []string{"code", "workItems", "pipelines", "search", "testPlans", "wiki"} {
		if value := fields[key]; value == nil || string(value) == "null" {
			return nil, fmt.Errorf("decoding %s Azure DevOps settings response: missing or null %q", method, key)
		}
	}
	return &settings, nil
}
