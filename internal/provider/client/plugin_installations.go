// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	pluginInstallationsBasePath       = "/api/v2/plugins/installations"
	pluginMarketplacesInstallBasePath = "/api/v2/plugins/marketplaces"
	defaultMarketplaceReadyTimeout    = 2 * time.Minute
	defaultMarketplacePollInterval    = 2 * time.Second
)

// PluginInstallRequest is the POST payload for installing a plugin from a marketplace.
type PluginInstallRequest struct {
	AutoUpdate *bool `json:"autoUpdate,omitempty"`
}

// PluginInstallSkillInfo describes a skill reported in PluginInstallResult.
type PluginInstallSkillInfo struct {
	SkillName         string `json:"skillName"`
	SourceSkillName   string `json:"sourceSkillName"`
	SourceSkillSubDir string `json:"sourceSkillSubDir"`
}

// PluginInstallResult is the response returned by POST /api/v2/plugins/marketplaces/{marketplace}/plugins/{plugin}/install.
type PluginInstallResult struct {
	Success          bool                     `json:"success"`
	Error            *string                  `json:"error,omitempty"`
	Skipped          bool                     `json:"skipped"`
	InstallationName string                   `json:"installationName"`
	SkillCount       int                      `json:"skillCount"`
	ImportedSkills   []PluginInstallSkillInfo `json:"importedSkills"`
}

// PluginInstallationMetadata holds metadata for a plugin installation document.
type PluginInstallationMetadata struct {
	Name      string   `json:"name"`
	Tags      []string `json:"tags,omitempty"`
	CreatedAt *string  `json:"createdAt,omitempty"`
	UpdatedAt *string  `json:"updatedAt,omitempty"`
}

// PluginInstallationSource holds the resolved source snapshot of an installed plugin.
type PluginInstallationSource struct {
	Type string  `json:"type"`
	Repo *string `json:"repo,omitempty"`
	URL  *string `json:"url,omitempty"`
	Ref  *string `json:"ref,omitempty"`
	Sha  *string `json:"sha,omitempty"`
}

// PluginInstallationImportedSkill describes a skill materialized by a plugin installation.
type PluginInstallationImportedSkill struct {
	SkillName         string  `json:"skillName"`
	SourceSkillName   string  `json:"sourceSkillName"`
	SourceSkillSubDir string  `json:"sourceSkillSubDir"`
	ImportedAt        *string `json:"importedAt,omitempty"`
}

// PluginInstallationMcpConnectorStatus holds the server-computed MCP connector association summary.
type PluginInstallationMcpConnectorStatus struct {
	KnownStatus   bool     `json:"knownStatus"`
	Configured    []string `json:"configured"`
	Missing       []string `json:"missing"`
	SetupRequired bool     `json:"setupRequired"`
}

// PluginInstallationSpec holds the specification and materialized inventory of a plugin installation.
type PluginInstallationSpec struct {
	MarketplaceName  *string                           `json:"marketplaceName,omitempty"`
	PluginName       string                            `json:"pluginName"`
	Description      *string                           `json:"description,omitempty"`
	Version          *string                           `json:"version,omitempty"`
	Source           *PluginInstallationSource         `json:"source,omitempty"`
	ImportedSkills   []PluginInstallationImportedSkill `json:"importedSkills,omitempty"`
	SourceCommit     *string                           `json:"sourceCommit,omitempty"`
	AutoUpdate       bool                              `json:"autoUpdate"`
	LastAutoUpdateAt *string                           `json:"lastAutoUpdateAt,omitempty"`
	AutoUpdateError  *string                           `json:"autoUpdateError,omitempty"`
	AutoUpdateRef    *string                           `json:"autoUpdateRef,omitempty"`
}

// PluginInstallation represents the GET /api/v2/plugins/installations/{name} response shape.
type PluginInstallation struct {
	Metadata           PluginInstallationMetadata            `json:"metadata"`
	Spec               PluginInstallationSpec                `json:"spec"`
	McpConnectorStatus *PluginInstallationMcpConnectorStatus `json:"mcpConnectorStatus,omitempty"`
}

// PluginInstallationName computes the server-generated installation identifier for a marketplace plugin.
func PluginInstallationName(marketplaceName, pluginName string) string {
	return marketplaceName + "_" + pluginName
}

func pluginInstallationPath(name string) (string, error) {
	if err := validateExtensionPathSegment(name, "plugin installation"); err != nil {
		return "", err
	}
	return pluginInstallationsBasePath + "/" + url.PathEscape(name), nil
}

// ListPluginInstallations returns all plugin installations on the SRE Agent instance.
func (c *Client) ListPluginInstallations(ctx context.Context) ([]PluginInstallation, error) {
	currentURL := c.endpoint + pluginInstallationsBasePath
	seen := make(map[string]struct{})
	all := make([]PluginInstallation, 0)

	for page := 0; page < maxExtensionListPages; page++ {
		if _, visited := seen[currentURL]; visited {
			return nil, fmt.Errorf("plugin installations list pagination loop detected at %q", currentURL)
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
			var items []PluginInstallation
			if err := json.Unmarshal(trimmed, &items); err != nil {
				return nil, fmt.Errorf("decoding plugin installations list array: %w", err)
			}
			all = append(all, items...)
			return all, nil
		}

		var rawObj map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &rawObj); err != nil {
			return nil, fmt.Errorf("decoding plugin installations list envelope: %w", err)
		}

		rawItems, hasValue := rawObj["value"]
		if !hasValue {
			rawItems, hasValue = rawObj["values"]
		}
		if !hasValue {
			return nil, fmt.Errorf("decoding plugin installations list envelope: response object contains neither \"value\" nor \"values\"")
		}

		if itemBytes := bytes.TrimSpace(rawItems); len(itemBytes) > 0 && !bytes.Equal(itemBytes, []byte("null")) {
			var items []PluginInstallation
			if err := json.Unmarshal(itemBytes, &items); err != nil {
				return nil, fmt.Errorf("decoding plugin installations list items: %w", err)
			}
			all = append(all, items...)
		}

		var next string
		if rawNext, ok := rawObj["nextLink"]; ok {
			if nextBytes := bytes.TrimSpace(rawNext); len(nextBytes) > 0 && !bytes.Equal(nextBytes, []byte("null")) {
				if err := json.Unmarshal(nextBytes, &next); err != nil {
					return nil, fmt.Errorf("decoding plugin installations list nextLink: %w", err)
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

	return nil, fmt.Errorf("plugin installations list exceeded maximum page limit (%d)", maxExtensionListPages)
}

// GetPluginInstallation fetches a single plugin installation by name.
// Returns ErrNotFound (IsNotFound) on a non-HTML HTTP 404.
func (c *Client) GetPluginInstallation(ctx context.Context, name string) (*PluginInstallation, error) {
	p, err := pluginInstallationPath(name)
	if err != nil {
		return nil, err
	}

	raw, err := c.doRaw(ctx, http.MethodGet, p, nil)
	if err != nil {
		return nil, err
	}

	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("GET %s returned an empty response body", p)
	}

	var inst PluginInstallation
	if err := json.Unmarshal(trimmed, &inst); err != nil {
		return nil, fmt.Errorf("decoding GET plugin installation response for %q: %w", name, err)
	}
	if strings.TrimSpace(inst.Metadata.Name) == "" {
		inst.Metadata.Name = name
	}
	return &inst, nil
}

// InstallMarketplacePlugin runs the real server install pipeline via
// POST /api/v2/plugins/marketplaces/{marketplaceName}/plugins/{pluginName}/install
// after verifying the installation does not already exist and waiting for any in-progress
// marketplace clone to finish. Returns the full freshly read PluginInstallation.
func (c *Client) InstallMarketplacePlugin(ctx context.Context, marketplaceName, pluginName string, autoUpdate bool) (*PluginInstallation, error) {
	if err := validateExtensionPathSegment(marketplaceName, "plugin marketplace"); err != nil {
		return nil, err
	}
	if err := validateExtensionPathSegment(pluginName, "plugin"); err != nil {
		return nil, err
	}

	expectedName := PluginInstallationName(marketplaceName, pluginName)
	if _, err := c.GetPluginInstallation(ctx, expectedName); err == nil {
		return nil, fmt.Errorf("%w: plugin installation %q", ErrAlreadyExists, expectedName)
	} else if !IsNotFound(err) {
		return nil, err
	}

	if err := c.waitForMarketplaceReady(ctx, marketplaceName); err != nil {
		return nil, err
	}

	installPath := fmt.Sprintf("%s/%s/plugins/%s/install",
		pluginMarketplacesInstallBasePath,
		url.PathEscape(marketplaceName),
		url.PathEscape(pluginName),
	)

	raw, err := c.doRaw(ctx, http.MethodPost, installPath, PluginInstallRequest{
		AutoUpdate: &autoUpdate,
	})
	if err != nil {
		return nil, err
	}

	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("POST %s returned an empty response body", installPath)
	}

	var result PluginInstallResult
	if err := json.Unmarshal(trimmed, &result); err != nil {
		return nil, fmt.Errorf("decoding POST %s response: %w", installPath, err)
	}
	if !result.Success {
		msg := "plugin installation failed"
		if result.Error != nil && strings.TrimSpace(*result.Error) != "" {
			msg = strings.TrimSpace(*result.Error)
		}
		return nil, fmt.Errorf("installing plugin %q from marketplace %q: %s", pluginName, marketplaceName, msg)
	}

	installationName := strings.TrimSpace(result.InstallationName)
	if installationName == "" {
		installationName = expectedName
	}

	return c.GetPluginInstallation(ctx, installationName)
}

func (c *Client) waitForMarketplaceReady(ctx context.Context, marketplaceName string) error {
	pollInterval := defaultMarketplacePollInterval
	if len(c.retryBackoffs) > 0 && c.retryBackoffs[0] < 100*time.Millisecond {
		pollInterval = 5 * time.Millisecond
	}

	deadline := time.Now().Add(defaultMarketplaceReadyTimeout)
	for {
		mp, err := c.GetPluginMarketplace(ctx, marketplaceName)
		if err != nil {
			// Fall through to POST .../install on 404 or route unavailable so the install
			// endpoint returns the authoritative error (and lightweight mock tests do not
			// have to stub the marketplace route unless testing clone readiness).
			if IsNotFound(err) || errors.Is(err, ErrRouteUnavailable) {
				return nil
			}
			return err
		}

		status := strings.TrimSpace(mp.Properties.CloneStatus)
		if status == "" || strings.EqualFold(status, "Ready") {
			return nil
		}
		if strings.EqualFold(status, "Failed") {
			return fmt.Errorf("plugin marketplace %q clone failed (cloneStatus: %s)", marketplaceName, status)
		}
		if !strings.EqualFold(status, "Cloning") {
			return nil
		}

		if time.Now().After(deadline) {
			return fmt.Errorf("timed out waiting for plugin marketplace %q clone to reach Ready (last cloneStatus: %s)", marketplaceName, status)
		}

		if err := sleepWithContext(ctx, pollInterval); err != nil {
			return err
		}
	}
}

// UpdatePluginInstallationAutoUpdate updates the autoUpdate preference of an existing plugin
// installation in place via read-modify-write PUT /api/v2/plugins/installations/{name},
// preserving stored metadata and spec fields, and re-reads the updated installation.
func (c *Client) UpdatePluginInstallationAutoUpdate(ctx context.Context, name string, autoUpdate bool) (*PluginInstallation, error) {
	p, err := pluginInstallationPath(name)
	if err != nil {
		return nil, err
	}

	rawExisting, err := c.doRaw(ctx, http.MethodGet, p, nil)
	if err != nil {
		return nil, err
	}

	trimmedExisting := bytes.TrimSpace(rawExisting)
	if len(trimmedExisting) == 0 {
		return nil, fmt.Errorf("GET %s before PUT returned an empty response body", p)
	}

	var existingDoc struct {
		Metadata map[string]json.RawMessage `json:"metadata"`
		Spec     map[string]json.RawMessage `json:"spec"`
	}
	if err := json.Unmarshal(trimmedExisting, &existingDoc); err != nil {
		return nil, fmt.Errorf("decoding existing plugin installation %q before PUT: %w", name, err)
	}
	if existingDoc.Metadata == nil {
		existingDoc.Metadata = make(map[string]json.RawMessage)
	}
	if existingDoc.Spec == nil {
		existingDoc.Spec = make(map[string]json.RawMessage)
	}

	nameJSON, err := json.Marshal(name)
	if err != nil {
		return nil, fmt.Errorf("encoding installation name %q: %w", name, err)
	}
	existingDoc.Metadata["name"] = nameJSON

	autoUpdateJSON, err := json.Marshal(autoUpdate)
	if err != nil {
		return nil, fmt.Errorf("encoding autoUpdate for %q: %w", name, err)
	}
	existingDoc.Spec["autoUpdate"] = autoUpdateJSON
	// mcpServers is server-managed: GET responses omit/null it across the wire boundary and
	// PUT /api/v2/plugins/installations/{name} unconditionally preserves the stored server-side
	// mcpServers snapshot on update, so omit it from the round-tripped PUT body.
	delete(existingDoc.Spec, "mcpServers")

	putPayload := map[string]any{
		"metadata": existingDoc.Metadata,
		"spec":     existingDoc.Spec,
	}

	if _, err := c.doRaw(ctx, http.MethodPut, p, putPayload); err != nil {
		return nil, err
	}

	return c.GetPluginInstallation(ctx, name)
}

// DeletePluginInstallation uninstalls a plugin installation by name via
// DELETE /api/v2/plugins/installations/{name}. HTTP 202, 204, and 404 are treated as success.
func (c *Client) DeletePluginInstallation(ctx context.Context, name string) error {
	p, err := pluginInstallationPath(name)
	if err != nil {
		return err
	}

	if err := c.DoJSON(ctx, http.MethodDelete, p, nil, nil); err != nil {
		if IsNotFound(err) {
			return nil
		}
		return err
	}
	return nil
}
