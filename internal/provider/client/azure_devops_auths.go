// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"unicode"
)

const azureDevOpsAuthsBasePath = "/api/v2/azuredevops/orgs"

// AzureDevOpsAuthScope identifies the Azure DevOps organization covered by a stored credential.
type AzureDevOpsAuthScope struct {
	OrganizationName string `json:"organizationName"`
}

// AzureDevOpsAuth represents a stored Azure DevOps organization credential returned by
// GET /api/v2/azuredevops/orgs and GET /api/v2/azuredevops/orgs/{org}.
type AzureDevOpsAuth struct {
	Name              string                `json:"name"`
	AuthType          string                `json:"authType"`
	Identity          *string               `json:"identity,omitempty"`
	FederatedClientID *string               `json:"federatedClientId,omitempty"`
	FederatedTenantID *string               `json:"federatedTenantId,omitempty"`
	ExpiresOn         *string               `json:"expiresOn,omitempty"`
	IsHealthy         *bool                 `json:"isHealthy,omitempty"`
	LastError         *string               `json:"lastError,omitempty"`
	LastCheckedAt     *string               `json:"lastCheckedAt,omitempty"`
	Scope             *AzureDevOpsAuthScope `json:"scope,omitempty"`

	OwnershipFields
}

// AzureDevOpsAuthUpsertRequest represents the PUT /api/v2/azuredevops/orgs/{org} request body.
type AzureDevOpsAuthUpsertRequest struct {
	AuthType          string                `json:"authType"`
	PAT               string                `json:"pat,omitempty"`
	Identity          *string               `json:"identity,omitempty"`
	FederatedClientID *string               `json:"federatedClientId,omitempty"`
	FederatedTenantID *string               `json:"federatedTenantId,omitempty"`
	Scope             *AzureDevOpsAuthScope `json:"scope,omitempty"`
}

// AzureDevOpsAuthUpsertResult carries the refetched Azure DevOps auth view and any non-fatal
// server warning returned by PUT /api/v2/azuredevops/orgs/{org}.
type AzureDevOpsAuthUpsertResult struct {
	Auth    *AzureDevOpsAuth
	Warning string
}

type azureDevOpsUpsertWireResponse struct {
	Message string `json:"message,omitempty"`
	Success bool   `json:"success,omitempty"`
	Warning string `json:"warning,omitempty"`
}

func azureDevOpsOrgItemPath(name string) (string, error) {
	if err := validateExtensionPathSegment(name, "Azure DevOps auth"); err != nil {
		return "", err
	}
	return azureDevOpsAuthsBasePath + "/" + url.PathEscape(name), nil
}

func azureDevOpsOrgDeletePath(name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("organization name is required")
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return "", fmt.Errorf("organization name %q must not contain control characters", name)
		}
	}
	// Legacy stored org entries containing '/' cannot be addressed via a single path segment
	// because Kestrel keeps %2F encoded. Use the query-string delete route for those names.
	if strings.Contains(name, "/") {
		return azureDevOpsAuthsBasePath + "?org=" + url.QueryEscape(name), nil
	}
	return azureDevOpsOrgItemPath(name)
}

// ListAzureDevOpsAuths returns all Azure DevOps organization credentials stored on the SRE Agent instance.
func (c *Client) ListAzureDevOpsAuths(ctx context.Context) ([]AzureDevOpsAuth, error) {
	currentURL := c.endpoint + azureDevOpsAuthsBasePath
	seen := make(map[string]struct{})
	all := make([]AzureDevOpsAuth, 0)

	for page := 0; page < maxExtensionListPages; page++ {
		if _, visited := seen[currentURL]; visited {
			return nil, fmt.Errorf("listing Azure DevOps auths detected pagination loop at %q", currentURL)
		}
		seen[currentURL] = struct{}{}

		raw, err := c.doRawURL(ctx, http.MethodGet, currentURL, nil)
		if err != nil {
			return nil, err
		}

		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
			return all, nil
		}

		if trimmed[0] == '[' {
			var items []AzureDevOpsAuth
			if err := json.Unmarshal(trimmed, &items); err != nil {
				return nil, fmt.Errorf("decoding Azure DevOps auths list array: %w", err)
			}
			all = append(all, items...)
			return all, nil
		}

		var rawObj map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &rawObj); err != nil {
			return nil, fmt.Errorf("decoding Azure DevOps auths list envelope: %w", err)
		}

		rawItems, hasItems := rawObj["values"]
		if !hasItems {
			rawItems, hasItems = rawObj["value"]
		}
		if !hasItems {
			return nil, fmt.Errorf("decoding Azure DevOps auths list envelope: response object contains neither \"value\" nor \"values\"")
		}

		if itemBytes := bytes.TrimSpace(rawItems); len(itemBytes) > 0 && !bytes.Equal(itemBytes, []byte("null")) {
			var items []AzureDevOpsAuth
			if err := json.Unmarshal(itemBytes, &items); err != nil {
				return nil, fmt.Errorf("decoding Azure DevOps auths list items: %w", err)
			}
			all = append(all, items...)
		}

		var next string
		if rawNext, ok := rawObj["nextLink"]; ok {
			if nextBytes := bytes.TrimSpace(rawNext); len(nextBytes) > 0 && !bytes.Equal(nextBytes, []byte("null")) {
				if err := json.Unmarshal(nextBytes, &next); err != nil {
					return nil, fmt.Errorf("decoding Azure DevOps auths list nextLink: %w", err)
				}
			}
		}

		next = strings.TrimSpace(next)
		if next == "" {
			return all, nil
		}

		resolvedNext, err := c.resolveNextURL(currentURL, next)
		if err != nil {
			return nil, err
		}
		currentURL = resolvedNext
	}

	return nil, fmt.Errorf("listing Azure DevOps auths exceeded maximum page limit (%d)", maxExtensionListPages)
}

// GetAzureDevOpsAuth fetches a single Azure DevOps organization credential by organization name.
// Returns ErrNotFound (IsNotFound) on a non-HTML HTTP 404.
func (c *Client) GetAzureDevOpsAuth(ctx context.Context, name string) (*AzureDevOpsAuth, error) {
	path, err := azureDevOpsOrgItemPath(name)
	if err != nil {
		return nil, err
	}

	raw, err := c.doRaw(ctx, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}

	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("GET %s returned an empty response body", path)
	}

	var auth AzureDevOpsAuth
	if err := json.Unmarshal(trimmed, &auth); err != nil {
		return nil, fmt.Errorf("decoding GET Azure DevOps auth response for %q: %w", name, err)
	}
	if strings.TrimSpace(auth.Name) == "" {
		auth.Name = name
	}
	return &auth, nil
}

// CreateAzureDevOpsAuth creates a new Azure DevOps organization credential after a pre-flight GET returns 404.
// Returns ErrAlreadyExists if found.
func (c *Client) CreateAzureDevOpsAuth(ctx context.Context, name string, req AzureDevOpsAuthUpsertRequest) (*AzureDevOpsAuthUpsertResult, error) {
	if _, err := c.GetAzureDevOpsAuth(ctx, name); err == nil {
		return nil, fmt.Errorf("%w: Azure DevOps auth %q", ErrAlreadyExists, name)
	} else if !IsNotFound(err) {
		return nil, err
	}

	return c.putAzureDevOpsAuth(ctx, name, req)
}

// UpdateAzureDevOpsAuth updates an existing Azure DevOps organization credential via PUT and refetches the stored view.
func (c *Client) UpdateAzureDevOpsAuth(ctx context.Context, name string, req AzureDevOpsAuthUpsertRequest) (*AzureDevOpsAuthUpsertResult, error) {
	return c.putAzureDevOpsAuth(ctx, name, req)
}

func (c *Client) putAzureDevOpsAuth(ctx context.Context, name string, req AzureDevOpsAuthUpsertRequest) (*AzureDevOpsAuthUpsertResult, error) {
	path, err := azureDevOpsOrgItemPath(name)
	if err != nil {
		return nil, err
	}

	raw, err := c.doRaw(ctx, http.MethodPut, path, req)
	if err != nil {
		return nil, err
	}

	var warning string
	if trimmed := bytes.TrimSpace(raw); len(trimmed) > 0 {
		var wireResp azureDevOpsUpsertWireResponse
		if json.Unmarshal(trimmed, &wireResp) == nil {
			warning = strings.TrimSpace(wireResp.Warning)
		}
	}

	refetched, err := c.GetAzureDevOpsAuth(ctx, name)
	if err != nil {
		return nil, err
	}
	return &AzureDevOpsAuthUpsertResult{
		Auth:    refetched,
		Warning: warning,
	}, nil
}

// DeleteAzureDevOpsAuth removes an Azure DevOps organization credential by name.
// Uses DELETE /api/v2/azuredevops/orgs?org={name} when name contains '/', and path form otherwise.
// HTTP 404 Not Found is treated as idempotent success.
func (c *Client) DeleteAzureDevOpsAuth(ctx context.Context, name string) error {
	path, err := azureDevOpsOrgDeletePath(name)
	if err != nil {
		return err
	}

	if err := c.DoJSON(ctx, http.MethodDelete, path, nil, nil); err != nil {
		if IsNotFound(err) {
			return nil
		}
		return err
	}
	return nil
}
