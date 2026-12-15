// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import "context"

const httpTriggersBasePath = "/api/v2/extendedAgent/httpTriggers"

// HTTPTriggerEnvelope represents the top-level HTTP trigger resource envelope on the SRE Agent data plane.
type HTTPTriggerEnvelope = ExtensionEnvelope[HTTPTriggerProperties]

// HTTPTriggerProperties holds the configuration, server-computed metadata, and optional ownership markers of an HTTP trigger.
type HTTPTriggerProperties struct {
	Name           string  `json:"name,omitempty"`
	Description    *string `json:"description,omitempty"`
	AgentPrompt    *string `json:"agentPrompt,omitempty"`
	Agent          *string `json:"agent,omitempty"`
	AgentMode      string  `json:"agentMode,omitempty"`
	ModelTier      *string `json:"modelTier,omitempty"`
	ThreadID       *string `json:"threadId,omitempty"`
	ID             string  `json:"id,omitempty"`
	CreatedBy      string  `json:"createdBy,omitempty"`
	CreatedAt      string  `json:"createdAt,omitempty"`
	TriggerEnabled *bool   `json:"triggerEnabled,omitempty"`
	TriggerURL     string  `json:"triggerUrl,omitempty"`
	OwnershipFields
}

func (c *Client) httpTriggers() extensionClient[HTTPTriggerProperties] {
	return extensionClient[HTTPTriggerProperties]{
		c:               c,
		basePath:        httpTriggersBasePath,
		wireType:        "HttpTrigger",
		noun:            "HTTP trigger",
		plural:          "HTTP triggers",
		refetchAfterPut: true,
	}
}

// ListHTTPTriggers returns all HTTP triggers configured on the SRE Agent instance.
func (c *Client) ListHTTPTriggers(ctx context.Context) ([]HTTPTriggerEnvelope, error) {
	return c.httpTriggers().List(ctx)
}

// GetHTTPTrigger fetches a single HTTP trigger by name. Returns ErrNotFound (IsNotFound) on a non-HTML HTTP 404.
func (c *Client) GetHTTPTrigger(ctx context.Context, name string) (*HTTPTriggerEnvelope, error) {
	return c.httpTriggers().Get(ctx, name)
}

// CreateHTTPTrigger creates a new HTTP trigger after a pre-flight GET returns 404, then re-fetches via GET.
func (c *Client) CreateHTTPTrigger(ctx context.Context, name string, props HTTPTriggerProperties) (*HTTPTriggerEnvelope, error) {
	return c.httpTriggers().Create(ctx, name, props)
}

// UpdateHTTPTrigger replaces an HTTP trigger via PUT while preserving unmodeled server properties, then re-fetches via GET.
func (c *Client) UpdateHTTPTrigger(ctx context.Context, name string, props HTTPTriggerProperties) (*HTTPTriggerEnvelope, error) {
	return c.httpTriggers().Update(ctx, name, props)
}

// PutHTTPTrigger creates or replaces an HTTP trigger via PUT /api/v2/extendedAgent/httpTriggers/{name}
// and re-fetches the stored envelope via GET because PUT returns an acknowledgement object.
func (c *Client) PutHTTPTrigger(ctx context.Context, name string, props HTTPTriggerProperties) (*HTTPTriggerEnvelope, error) {
	return c.httpTriggers().Put(ctx, name, props)
}

// DeleteHTTPTrigger removes an HTTP trigger by name. HTTP 404 Not Found is treated as idempotent success.
func (c *Client) DeleteHTTPTrigger(ctx context.Context, name string) error {
	return c.httpTriggers().Delete(ctx, name)
}
