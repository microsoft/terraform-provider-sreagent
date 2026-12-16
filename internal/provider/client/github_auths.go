// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import "context"

const githubAuthsBasePath = "/api/v2/extendedAgent/githubAuths"

// GitHubAuthEnvelope represents the top-level GitHub authentication envelope on the SRE Agent data plane.
type GitHubAuthEnvelope = ExtensionEnvelope[GitHubAuthProperties]

// GitHubAuthScope identifies the host, optional organization/user, and optional repository
// covered by a GitHub authentication credential.
type GitHubAuthScope struct {
	GitHubDomain       string  `json:"githubDomain"`
	OrganizationOrUser *string `json:"organizationOrUser,omitempty"`
	RepositoryName     *string `json:"repositoryName,omitempty"`
}

// GitHubAuthProperties holds the configuration, read-only runtime health metadata, and optional
// ownership markers of a GitHub authentication credential.
type GitHubAuthProperties struct {
	AuthType                  string           `json:"authType"`
	PAT                       string           `json:"pat,omitempty"`
	ClientID                  *string          `json:"clientId,omitempty"`
	PrivateKeySecretURI       *string          `json:"privateKeySecretUri,omitempty"`
	KeyVaultManagedIdentityID *string          `json:"keyVaultManagedIdentityId,omitempty"`
	Scope                     *GitHubAuthScope `json:"scope,omitempty"`

	// Server-owned read-only fields returned on GET. Modeled here with omitempty so Update's
	// unmodeled-property merge does not echo stale runtime metadata back into outgoing PUT payloads.
	ScopeKey      string  `json:"name,omitempty"`
	ExpiresOn     *string `json:"expiresOn,omitempty"`
	IsHealthy     *bool   `json:"isHealthy,omitempty"`
	LastError     *string `json:"lastError,omitempty"`
	LastCheckedAt *string `json:"lastCheckedAt,omitempty"`

	OwnershipFields
}

func (c *Client) githubAuths() extensionClient[GitHubAuthProperties] {
	return extensionClient[GitHubAuthProperties]{
		c:        c,
		basePath: githubAuthsBasePath,
		wireType: "GitHubAuth",
		noun:     "GitHub auth",
		plural:   "GitHub auths",
	}
}

// ListGitHubAuths returns all GitHub authentication configurations stored on the SRE Agent instance.
func (c *Client) ListGitHubAuths(ctx context.Context) ([]GitHubAuthEnvelope, error) {
	return c.githubAuths().List(ctx)
}

// GetGitHubAuth fetches a single GitHub authentication configuration by canonical resource name.
// Returns ErrNotFound (IsNotFound) on a non-HTML HTTP 404.
func (c *Client) GetGitHubAuth(ctx context.Context, name string) (*GitHubAuthEnvelope, error) {
	return c.githubAuths().Get(ctx, name)
}

// CreateGitHubAuth creates a new GitHub authentication configuration after a pre-flight GET returns 404.
// Returns ErrAlreadyExists if found.
func (c *Client) CreateGitHubAuth(ctx context.Context, name string, props GitHubAuthProperties) (*GitHubAuthEnvelope, error) {
	return c.githubAuths().Create(ctx, name, props)
}

// UpdateGitHubAuth updates a GitHub authentication configuration via PUT while preserving unmodeled server keys.
func (c *Client) UpdateGitHubAuth(ctx context.Context, name string, props GitHubAuthProperties) (*GitHubAuthEnvelope, error) {
	return c.githubAuths().Update(ctx, name, props)
}

// PutGitHubAuth creates or replaces a GitHub authentication configuration via PUT /api/v2/extendedAgent/githubAuths/{name}.
func (c *Client) PutGitHubAuth(ctx context.Context, name string, props GitHubAuthProperties) (*GitHubAuthEnvelope, error) {
	return c.githubAuths().Put(ctx, name, props)
}

// DeleteGitHubAuth removes a GitHub authentication configuration by name. HTTP 404 Not Found is treated as idempotent success.
func (c *Client) DeleteGitHubAuth(ctx context.Context, name string) error {
	return c.githubAuths().Delete(ctx, name)
}
