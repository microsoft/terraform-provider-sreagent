// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"context"
	"strings"
)

const (
	a2aIncomingConnectionsBasePath = "/api/v2/extendedAgent/a2aIncomingConnections"
	a2aIncomingConnectionWireType  = "A2AIncomingConnection"
)

// A2AIncomingConnectionEnvelope represents a named incoming A2A connection envelope on the data plane.
type A2AIncomingConnectionEnvelope = ExtensionEnvelope[A2AIncomingConnectionProperties]

// A2AManagedIdentityReference identifies an optional Azure managed identity resource for an A2A caller.
type A2AManagedIdentityReference struct {
	Type       string `json:"type"`
	ResourceID string `json:"resourceId"`
}

// A2ACaller identifies an approved Microsoft Entra caller principal for incoming A2A requests.
type A2ACaller struct {
	TenantID                 string                       `json:"tenantId"`
	ObjectID                 string                       `json:"objectId"`
	ManagedIdentityReference *A2AManagedIdentityReference `json:"managedIdentityReference,omitempty"`
}

// A2AIncomingConnectionProperties holds the configuration of an approved incoming A2A caller.
type A2AIncomingConnectionProperties struct {
	Caller            A2ACaller `json:"caller"`
	Handler           string    `json:"handler"`
	CallerDisplayName *string   `json:"callerDisplayName,omitempty"`
	Enabled           bool      `json:"enabled"`
	OwnershipFields
}

// A2ACallerKey formats the canonical incoming A2A caller key (<tenant_id>_<object_id>) in lowercase.
func A2ACallerKey(tenantID, objectID string) string {
	return strings.ToLower(strings.TrimSpace(tenantID)) + "_" + strings.ToLower(strings.TrimSpace(objectID))
}

func (c *Client) a2aIncomingConnections() extensionClient[A2AIncomingConnectionProperties] {
	return extensionClient[A2AIncomingConnectionProperties]{
		c:        c,
		basePath: a2aIncomingConnectionsBasePath,
		wireType: a2aIncomingConnectionWireType,
		noun:     "A2A incoming connection",
		plural:   "A2A incoming connections",
	}
}

// ListA2AIncomingConnections returns all incoming A2A connections on the SRE Agent instance.
func (c *Client) ListA2AIncomingConnections(ctx context.Context) ([]A2AIncomingConnectionEnvelope, error) {
	return c.a2aIncomingConnections().List(ctx)
}

// GetA2AIncomingConnection fetches a single incoming A2A connection by canonical caller key.
// Returns ErrNotFound (IsNotFound) on a non-HTML HTTP 404.
func (c *Client) GetA2AIncomingConnection(ctx context.Context, callerKey string) (*A2AIncomingConnectionEnvelope, error) {
	return c.a2aIncomingConnections().Get(ctx, callerKey)
}

// CreateA2AIncomingConnection creates a new incoming A2A connection after a pre-flight GET returns 404.
// Returns ErrAlreadyExists if an incoming connection for the caller key already exists.
func (c *Client) CreateA2AIncomingConnection(ctx context.Context, callerKey string, props A2AIncomingConnectionProperties) (*A2AIncomingConnectionEnvelope, error) {
	return c.a2aIncomingConnections().Create(ctx, callerKey, props)
}

// UpdateA2AIncomingConnection updates an existing incoming A2A connection via PUT while preserving unmodeled keys.
func (c *Client) UpdateA2AIncomingConnection(ctx context.Context, callerKey string, props A2AIncomingConnectionProperties) (*A2AIncomingConnectionEnvelope, error) {
	return c.a2aIncomingConnections().Update(ctx, callerKey, props)
}

// DeleteA2AIncomingConnection removes an incoming A2A connection by caller key.
// HTTP 404 Not Found is treated as idempotent success.
func (c *Client) DeleteA2AIncomingConnection(ctx context.Context, callerKey string) error {
	return c.a2aIncomingConnections().Delete(ctx, callerKey)
}
