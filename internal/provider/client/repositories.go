// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import "context"

const repositoriesBasePath = "/api/v2/repos"

// RepositoryEnvelope represents the top-level code repository resource envelope on the SRE Agent data plane.
type RepositoryEnvelope = ExtensionEnvelope[RepositoryProperties]

// RepositoryFeedCredential holds package feed credential configuration for a code repository.
// GET /api/v2/repos/{name} always omits feedCredentials for security.
type RepositoryFeedCredential struct {
	OrgName    string  `json:"orgName"`
	FeedURL    string  `json:"feedUrl"`
	FeedType   string  `json:"feedType"`
	SourceName *string `json:"sourceName,omitempty"`
	PAT        string  `json:"pat"`
}

// RepositoryProperties holds the configuration, read-only runtime status, and optional ownership markers
// of a connected code repository.
type RepositoryProperties struct {
	URL                 string   `json:"url"`
	Description         *string  `json:"description,omitempty"`
	Type                string   `json:"type,omitempty"`
	Branch              *string  `json:"branch,omitempty"`
	SparseCheckoutPaths []string `json:"sparseCheckoutPaths"`
	AutoRegisterSkills  *bool    `json:"autoRegisterSkills,omitempty"`

	// Pointer to slice distinguishes omitted (nil -> preserve stored feed credentials on server)
	// from explicit empty slice (&[]RepositoryFeedCredential{} -> clear stored feed credentials).
	FeedCredentials *[]RepositoryFeedCredential `json:"feedCredentials,omitempty"`

	// Server-owned read-only runtime fields. Modeled here so Update's unmodeled-property merge
	// does not copy stale async clone state back into outgoing PUT payloads, while still allowing
	// data sources to surface point-in-time sync status.
	CloneStatus        string  `json:"cloneStatus,omitempty"`
	LocalPath          *string `json:"localPath,omitempty"`
	LatestCommit       *string `json:"latestCommit,omitempty"`
	LastSuccessfulSync *string `json:"lastSuccessfulSync,omitempty"`
	ErrorMessage       *string `json:"errorMessage,omitempty"`
	ScanStatus         string  `json:"scanStatus,omitempty"`
	ScanPullRequestURL *string `json:"scanPullRequestUrl,omitempty"`
	Connection         any     `json:"connection,omitempty"`

	OwnershipFields
}

func (c *Client) repositories() extensionClient[RepositoryProperties] {
	return extensionClient[RepositoryProperties]{
		c:        c,
		basePath: repositoriesBasePath,
		wireType: "CodeRepo",
		noun:     "repository",
		plural:   "repositories",
		normalize: func(p RepositoryProperties) RepositoryProperties {
			if p.SparseCheckoutPaths == nil {
				p.SparseCheckoutPaths = []string{}
			}
			return p
		},
	}
}

// ListRepositories returns all code repositories configured on the SRE Agent instance.
func (c *Client) ListRepositories(ctx context.Context) ([]RepositoryEnvelope, error) {
	return c.repositories().List(ctx)
}

// GetRepository fetches a single code repository by name. Returns ErrNotFound (IsNotFound) on a non-HTML HTTP 404.
func (c *Client) GetRepository(ctx context.Context, name string) (*RepositoryEnvelope, error) {
	return c.repositories().Get(ctx, name)
}

// CreateRepository creates a new code repository after a pre-flight GET returns 404. Returns ErrAlreadyExists if found.
func (c *Client) CreateRepository(ctx context.Context, name string, props RepositoryProperties) (*RepositoryEnvelope, error) {
	return c.repositories().Create(ctx, name, props)
}

// UpdateRepository replaces a code repository via PUT while preserving unmodeled server properties (such as feedCredentials).
func (c *Client) UpdateRepository(ctx context.Context, name string, props RepositoryProperties) (*RepositoryEnvelope, error) {
	return c.repositories().Update(ctx, name, props)
}

// PutRepository creates or replaces a code repository via PUT /api/v2/repos/{name}.
func (c *Client) PutRepository(ctx context.Context, name string, props RepositoryProperties) (*RepositoryEnvelope, error) {
	return c.repositories().Put(ctx, name, props)
}

// DeleteRepository removes a code repository by name. HTTP 404 Not Found is treated as idempotent success.
func (c *Client) DeleteRepository(ctx context.Context, name string) error {
	return c.repositories().Delete(ctx, name)
}
