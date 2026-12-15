// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import "context"

const commonPromptsBasePath = "/api/v2/extendedAgent/commonprompts"

// CommonPromptEnvelope represents the top-level common prompt envelope on the SRE Agent data plane.
type CommonPromptEnvelope = ExtensionEnvelope[CommonPromptProperties]

// CommonPromptProperties holds the configuration and optional ownership markers of a common prompt.
type CommonPromptProperties struct {
	Prompt string `json:"prompt"`

	OwnershipFields
}

func (c *Client) commonPrompts() extensionClient[CommonPromptProperties] {
	return extensionClient[CommonPromptProperties]{
		c:        c,
		basePath: commonPromptsBasePath,
		wireType: "CommonPrompt",
		noun:     "common prompt",
		plural:   "common prompts",
	}
}

// ListCommonPrompts returns all common prompts configured on the SRE Agent instance.
func (c *Client) ListCommonPrompts(ctx context.Context) ([]CommonPromptEnvelope, error) {
	return c.commonPrompts().List(ctx)
}

// GetCommonPrompt fetches a single common prompt by name. Returns ErrNotFound (IsNotFound) on a non-HTML HTTP 404.
func (c *Client) GetCommonPrompt(ctx context.Context, name string) (*CommonPromptEnvelope, error) {
	return c.commonPrompts().Get(ctx, name)
}

// CreateCommonPrompt creates a new common prompt after a pre-flight GET returns 404. Returns ErrAlreadyExists if found.
func (c *Client) CreateCommonPrompt(ctx context.Context, name string, props CommonPromptProperties) (*CommonPromptEnvelope, error) {
	return c.commonPrompts().Create(ctx, name, props)
}

// UpdateCommonPrompt replaces a common prompt via PUT while preserving unmodeled server properties.
func (c *Client) UpdateCommonPrompt(ctx context.Context, name string, props CommonPromptProperties) (*CommonPromptEnvelope, error) {
	return c.commonPrompts().Update(ctx, name, props)
}

// PutCommonPrompt creates or replaces a common prompt via PUT /api/v2/extendedAgent/commonprompts/{name}.
func (c *Client) PutCommonPrompt(ctx context.Context, name string, props CommonPromptProperties) (*CommonPromptEnvelope, error) {
	return c.commonPrompts().Put(ctx, name, props)
}

// DeleteCommonPrompt removes a common prompt by name. HTTP 404 Not Found is treated as idempotent success.
func (c *Client) DeleteCommonPrompt(ctx context.Context, name string) error {
	return c.commonPrompts().Delete(ctx, name)
}
