// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import "context"

const pluginMarketplacesBasePath = "/api/v2/extendedAgent/pluginMarketplaces"

// PluginMarketplaceEnvelope represents the top-level plugin marketplace envelope on the SRE Agent data plane.
type PluginMarketplaceEnvelope = ExtensionEnvelope[PluginMarketplaceProperties]

// PluginMarketplaceOwner holds optional owner metadata for a connected plugin marketplace.
type PluginMarketplaceOwner struct {
	Name  string  `json:"name"`
	Email *string `json:"email,omitempty"`
}

// PluginMarketplaceCredentials holds optional per-marketplace Git credential override settings.
// On PUT, omitting Credentials (nil) preserves any stored PAT; sending AuthMethod="host-default"
// explicitly clears a stored PAT; sending AuthMethod="pat" with a non-empty PAT sets or rotates it.
// On GET, the server always redacts PAT (empty/omitted).
type PluginMarketplaceCredentials struct {
	AuthMethod string `json:"authMethod"`
	PAT        string `json:"pat,omitempty"`
}

// PluginMarketplaceAuthenticationConnection holds read-only host connection health metadata
// returned by the server for a plugin marketplace.
type PluginMarketplaceAuthenticationConnection struct {
	ScopeKey      string  `json:"scopeKey,omitempty"`
	AuthType      string  `json:"authType,omitempty"`
	ClientID      *string `json:"clientId,omitempty"`
	IsHealthy     *bool   `json:"isHealthy,omitempty"`
	LastError     *string `json:"lastError,omitempty"`
	LastCheckedAt *string `json:"lastCheckedAt,omitempty"`
	Provider      string  `json:"provider,omitempty"`
}

// PluginMarketplaceAuthentication holds read-only authentication status returned by the server
// for a plugin marketplace.
type PluginMarketplaceAuthentication struct {
	Mode       string                                     `json:"mode,omitempty"`
	Connection *PluginMarketplaceAuthenticationConnection `json:"connection,omitempty"`
}

// PluginMarketplaceProperties holds the configuration, read-only runtime status, and optional
// ownership markers of a connected plugin marketplace.
type PluginMarketplaceProperties struct {
	SourceType  string                        `json:"sourceType"`
	SourceURL   string                        `json:"sourceUrl"`
	Description *string                       `json:"description,omitempty"`
	Owner       *PluginMarketplaceOwner       `json:"owner,omitempty"`
	Credentials *PluginMarketplaceCredentials `json:"credentials,omitempty"`

	// Server-owned read-only runtime fields. Modeled here so Update's unmodeled-property merge
	// does not copy stale async clone or connection health state back into outgoing PUT payloads,
	// while still allowing data sources to surface point-in-time status.
	CloneStatus      string                           `json:"cloneStatus,omitempty"`
	CloneOperationID string                           `json:"cloneOperationId,omitempty"`
	CloneError       *string                          `json:"cloneError,omitempty"`
	Authentication   *PluginMarketplaceAuthentication `json:"authentication,omitempty"`

	OwnershipFields
}

func (c *Client) pluginMarketplaces() extensionClient[PluginMarketplaceProperties] {
	return extensionClient[PluginMarketplaceProperties]{
		c:        c,
		basePath: pluginMarketplacesBasePath,
		wireType: "Marketplace",
		noun:     "plugin marketplace",
		plural:   "plugin marketplaces",
	}
}

// ListPluginMarketplaces returns all plugin marketplaces configured on the SRE Agent instance.
func (c *Client) ListPluginMarketplaces(ctx context.Context) ([]PluginMarketplaceEnvelope, error) {
	return c.pluginMarketplaces().List(ctx)
}

// GetPluginMarketplace fetches a single plugin marketplace by name. Returns ErrNotFound (IsNotFound) on a non-HTML HTTP 404.
func (c *Client) GetPluginMarketplace(ctx context.Context, name string) (*PluginMarketplaceEnvelope, error) {
	return c.pluginMarketplaces().Get(ctx, name)
}

// CreatePluginMarketplace creates a new plugin marketplace after a pre-flight GET returns 404. Returns ErrAlreadyExists if found.
func (c *Client) CreatePluginMarketplace(ctx context.Context, name string, props PluginMarketplaceProperties) (*PluginMarketplaceEnvelope, error) {
	return c.pluginMarketplaces().Create(ctx, name, props)
}

// UpdatePluginMarketplace replaces a plugin marketplace via PUT while preserving unmodeled server properties (such as credentials).
func (c *Client) UpdatePluginMarketplace(ctx context.Context, name string, props PluginMarketplaceProperties) (*PluginMarketplaceEnvelope, error) {
	return c.pluginMarketplaces().Update(ctx, name, props)
}

// PutPluginMarketplace creates or replaces a plugin marketplace via PUT /api/v2/extendedAgent/pluginMarketplaces/{name}.
func (c *Client) PutPluginMarketplace(ctx context.Context, name string, props PluginMarketplaceProperties) (*PluginMarketplaceEnvelope, error) {
	return c.pluginMarketplaces().Put(ctx, name, props)
}

// DeletePluginMarketplace removes a plugin marketplace by name. HTTP 404 Not Found is treated as idempotent success.
func (c *Client) DeletePluginMarketplace(ctx context.Context, name string) error {
	return c.pluginMarketplaces().Delete(ctx, name)
}
