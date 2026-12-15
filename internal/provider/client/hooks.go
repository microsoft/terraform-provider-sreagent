// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import "context"

const hooksBasePath = "/api/v2/extendedAgent/hooks"

// HookEnvelope represents the top-level global hook resource envelope on the SRE Agent data plane.
type HookEnvelope = ExtensionEnvelope[HookProperties]

// HookProperties holds the configuration and optional server ownership markers of a global hook.
type HookProperties struct {
	EventType      string         `json:"eventType"`
	ActivationMode string         `json:"activationMode,omitempty"`
	Description    *string        `json:"description,omitempty"`
	Hook           HookDefinition `json:"hook"`
	OwnershipFields
}

// HookDefinition holds the execution definition nested under properties.hook.
type HookDefinition struct {
	Type          string   `json:"type"`
	Prompt        *string  `json:"prompt,omitempty"`
	Command       *string  `json:"command,omitempty"`
	Script        *string  `json:"script,omitempty"`
	Matcher       *string  `json:"matcher,omitempty"`
	FailMode      *string  `json:"failMode,omitempty"`
	Timeout       *int64   `json:"timeout,omitempty"`
	MaxRejections *int64   `json:"maxRejections,omitempty"`
	Model         *string  `json:"model,omitempty"`
	Sources       []string `json:"sources,omitempty"`
}

func (c *Client) hooks() extensionClient[HookProperties] {
	return extensionClient[HookProperties]{
		c:        c,
		basePath: hooksBasePath,
		wireType: "GlobalHook",
		noun:     "hook",
		plural:   "hooks",
		normalize: func(p HookProperties) HookProperties {
			if len(p.Hook.Sources) == 0 {
				p.Hook.Sources = nil
			}
			return p
		},
	}
}

// ListHooks returns all global hooks configured on the SRE Agent instance.
func (c *Client) ListHooks(ctx context.Context) ([]HookEnvelope, error) {
	return c.hooks().List(ctx)
}

// GetHook fetches a single global hook by name. Returns ErrNotFound (IsNotFound) on a non-HTML HTTP 404.
func (c *Client) GetHook(ctx context.Context, name string) (*HookEnvelope, error) {
	return c.hooks().Get(ctx, name)
}

// CreateHook creates a new global hook after a pre-flight GET returns 404. Returns ErrAlreadyExists if found.
func (c *Client) CreateHook(ctx context.Context, name string, props HookProperties) (*HookEnvelope, error) {
	return c.hooks().Create(ctx, name, props)
}

// UpdateHook replaces a global hook via PUT while preserving unmodeled server properties.
func (c *Client) UpdateHook(ctx context.Context, name string, props HookProperties) (*HookEnvelope, error) {
	return c.hooks().Update(ctx, name, props)
}

// PutHook creates or replaces a global hook via PUT /api/v2/extendedAgent/hooks/{name}.
func (c *Client) PutHook(ctx context.Context, name string, props HookProperties) (*HookEnvelope, error) {
	return c.hooks().Put(ctx, name, props)
}

// DeleteHook removes a global hook by name. HTTP 404 Not Found is treated as idempotent success.
func (c *Client) DeleteHook(ctx context.Context, name string) error {
	return c.hooks().Delete(ctx, name)
}
