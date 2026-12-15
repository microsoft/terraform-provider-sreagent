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
)

const (
	a2aOutgoingConnectionsBasePath = "/api/v2/extendedAgent/a2aOutgoingConnections"
	a2aOutgoingConnectionWireType  = "A2AOutgoingConnection"
	// A2AOutgoingAuthKindManagedIdentity is the only supported authentication kind for outgoing A2A connections.
	A2AOutgoingAuthKindManagedIdentity = "managedIdentity"
)

// A2AOutgoingConnectionEnvelope represents a named outgoing A2A connection envelope on the data plane.
type A2AOutgoingConnectionEnvelope = ExtensionEnvelope[A2AOutgoingConnectionProperties]

// A2AManagedIdentitySelector identifies a specific managed identity used for outgoing A2A calls.
type A2AManagedIdentitySelector struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// A2AOutgoingConnectionAuthentication holds authentication settings for an outgoing A2A connection.
type A2AOutgoingConnectionAuthentication struct {
	Kind     string                      `json:"kind"`
	Identity *A2AManagedIdentitySelector `json:"identity,omitempty"`
}

// A2AOutgoingConnectionProperties holds the configuration of an outgoing A2A connection.
// The server enforces JsonUnmappedMemberHandling.Disallow on this payload, so only modeled
// fields are serialized on PUT.
type A2AOutgoingConnectionProperties struct {
	Name           string                               `json:"name"`
	Description    string                               `json:"description"`
	AgentCardURL   string                               `json:"agentCardUrl"`
	Enabled        bool                                 `json:"enabled"`
	Authentication *A2AOutgoingConnectionAuthentication `json:"authentication,omitempty"`
}

func a2aOutgoingConnectionPath(name string) (string, error) {
	if err := validateExtensionPathSegment(name, "A2A outgoing connection"); err != nil {
		return "", err
	}
	return a2aOutgoingConnectionsBasePath + "/" + url.PathEscape(name), nil
}

// ListA2AOutgoingConnections returns all outgoing A2A connections on the SRE Agent instance.
func (c *Client) ListA2AOutgoingConnections(ctx context.Context) ([]A2AOutgoingConnectionEnvelope, error) {
	currentURL := c.endpoint + a2aOutgoingConnectionsBasePath
	seen := make(map[string]struct{})
	all := make([]A2AOutgoingConnectionEnvelope, 0)

	for page := 0; page < maxExtensionListPages; page++ {
		if _, visited := seen[currentURL]; visited {
			return nil, fmt.Errorf("A2A outgoing connections list pagination loop detected at %q", currentURL)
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
			var items []A2AOutgoingConnectionEnvelope
			if err := json.Unmarshal(trimmed, &items); err != nil {
				return nil, fmt.Errorf("decoding A2A outgoing connections list array: %w", err)
			}
			all = append(all, items...)
			return all, nil
		}

		var rawObj map[string]json.RawMessage
		if err := json.Unmarshal(trimmed, &rawObj); err != nil {
			return nil, fmt.Errorf("decoding A2A outgoing connections list envelope: %w", err)
		}

		rawItems, hasValue := rawObj["value"]
		if !hasValue {
			rawItems, hasValue = rawObj["values"]
		}
		if !hasValue {
			return nil, fmt.Errorf("decoding A2A outgoing connections list envelope: response object contains neither \"value\" nor \"values\"")
		}

		if itemBytes := bytes.TrimSpace(rawItems); len(itemBytes) > 0 && !bytes.Equal(itemBytes, []byte("null")) {
			var items []A2AOutgoingConnectionEnvelope
			if err := json.Unmarshal(itemBytes, &items); err != nil {
				return nil, fmt.Errorf("decoding A2A outgoing connections list items: %w", err)
			}
			all = append(all, items...)
		}

		var next string
		if rawNext, ok := rawObj["nextLink"]; ok {
			if nextBytes := bytes.TrimSpace(rawNext); len(nextBytes) > 0 && !bytes.Equal(nextBytes, []byte("null")) {
				if err := json.Unmarshal(nextBytes, &next); err != nil {
					return nil, fmt.Errorf("decoding A2A outgoing connections list nextLink: %w", err)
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

	return nil, fmt.Errorf("A2A outgoing connections list exceeded maximum page limit (%d)", maxExtensionListPages)
}

// GetA2AOutgoingConnection fetches a single outgoing A2A connection by name.
// Returns ErrNotFound (IsNotFound) on a non-HTML HTTP 404.
func (c *Client) GetA2AOutgoingConnection(ctx context.Context, name string) (*A2AOutgoingConnectionEnvelope, error) {
	p, err := a2aOutgoingConnectionPath(name)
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

	var env A2AOutgoingConnectionEnvelope
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return nil, fmt.Errorf("decoding GET A2A outgoing connection response for %q: %w", name, err)
	}
	if strings.TrimSpace(env.Name) == "" {
		env.Name = name
	}
	if strings.TrimSpace(env.Properties.Name) == "" {
		env.Properties.Name = env.Name
	}
	return &env, nil
}

// CreateA2AOutgoingConnection creates a new outgoing A2A connection after a pre-flight GET returns 404.
// Returns ErrAlreadyExists if a connection with that name already exists.
func (c *Client) CreateA2AOutgoingConnection(ctx context.Context, name string, props A2AOutgoingConnectionProperties) (*A2AOutgoingConnectionEnvelope, error) {
	if _, err := c.GetA2AOutgoingConnection(ctx, name); err == nil {
		return nil, fmt.Errorf("%w: A2A outgoing connection %q", ErrAlreadyExists, name)
	} else if !IsNotFound(err) {
		return nil, err
	}

	return c.putA2AOutgoingConnection(ctx, name, props)
}

// UpdateA2AOutgoingConnection updates an existing outgoing A2A connection via PUT.
// Because the server disallows unmapped JSON properties on A2AOutgoingConnectionProperties,
// only the exact modeled struct is sent.
func (c *Client) UpdateA2AOutgoingConnection(ctx context.Context, name string, props A2AOutgoingConnectionProperties) (*A2AOutgoingConnectionEnvelope, error) {
	return c.putA2AOutgoingConnection(ctx, name, props)
}

func (c *Client) putA2AOutgoingConnection(ctx context.Context, name string, props A2AOutgoingConnectionProperties) (*A2AOutgoingConnectionEnvelope, error) {
	p, err := a2aOutgoingConnectionPath(name)
	if err != nil {
		return nil, err
	}

	props.Name = name
	if props.Authentication == nil {
		props.Authentication = &A2AOutgoingConnectionAuthentication{
			Kind: A2AOutgoingAuthKindManagedIdentity,
		}
	}

	reqEnv := A2AOutgoingConnectionEnvelope{
		Name:       name,
		Type:       a2aOutgoingConnectionWireType,
		Properties: props,
	}

	raw, err := c.doRaw(ctx, http.MethodPut, p, reqEnv)
	if err != nil {
		return nil, err
	}

	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return &reqEnv, nil
	}

	var respEnv A2AOutgoingConnectionEnvelope
	if err := json.Unmarshal(trimmed, &respEnv); err != nil {
		return nil, fmt.Errorf("decoding PUT A2A outgoing connection response for %q: %w", name, err)
	}
	if strings.TrimSpace(respEnv.Name) == "" {
		respEnv.Name = name
	}
	if strings.TrimSpace(respEnv.Properties.Name) == "" {
		respEnv.Properties.Name = respEnv.Name
	}
	return &respEnv, nil
}

// DeleteA2AOutgoingConnection deletes an outgoing A2A connection by name.
// HTTP 404 Not Found is treated as idempotent success.
func (c *Client) DeleteA2AOutgoingConnection(ctx context.Context, name string) error {
	p, err := a2aOutgoingConnectionPath(name)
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
