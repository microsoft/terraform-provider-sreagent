// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
)

const (
	builtinAgentsBasePath = "/api/v2/extendedAgent/builtInAgents"
	builtinAgentWireType  = "BuiltInAgent"
)

// BuiltinAgentEnvelope represents an agent that ships with the product, as returned by the SRE Agent data plane.
type BuiltinAgentEnvelope = ExtensionEnvelope[BuiltinAgentProperties]

// BuiltinAgentProperties holds the shipped definition of a built-in agent and its current settings.
type BuiltinAgentProperties struct {
	DisplayName          string  `json:"displayName"`
	Description          string  `json:"description"`
	Instructions         string  `json:"instructions"`
	CustomInstructions   *string `json:"customInstructions"`
	AllowAsTopLevelAgent bool    `json:"allowAsTopLevelAgent"`
	AllowAsSubagent      bool    `json:"allowAsSubagent"`

	OwnershipFields
}

// BuiltinAgentSettings distinguishes an omitted PATCH field (nil) from a reset
// (a pointer to nil, encoded as null) and a new value.
type BuiltinAgentSettings struct {
	CustomInstructions   **string `json:"customInstructions,omitempty"`
	AllowAsTopLevelAgent **bool   `json:"allowAsTopLevelAgent,omitempty"`
	AllowAsSubagent      **bool   `json:"allowAsSubagent,omitempty"`
}

func (c *Client) builtinAgents() extensionClient[BuiltinAgentProperties] {
	return extensionClient[BuiltinAgentProperties]{
		c:        c,
		basePath: builtinAgentsBasePath,
		wireType: builtinAgentWireType,
		noun:     "built-in agent",
		plural:   "built-in agents",
	}
}

// GetBuiltinAgent fetches a single built-in agent by name. Returns ErrNotFound (IsNotFound) on a non-HTML HTTP 404.
func (c *Client) GetBuiltinAgent(ctx context.Context, name string) (*BuiltinAgentEnvelope, error) {
	env, err := c.builtinAgents().Get(ctx, name)
	return env, builtinAgentError(err)
}

// API errors can echo the agent's instructions.
func builtinAgentError(err error) error {
	if apiErr, ok := errors.AsType[*APIError](err); ok {
		safe := *apiErr
		safe.Body = ""
		return &safe
	}
	return err
}

func (c *Client) writableBuiltinAgent(ctx context.Context, name string) (*BuiltinAgentEnvelope, error) {
	env, err := c.GetBuiltinAgent(ctx, name)
	if err != nil {
		return nil, err
	}
	if len(env.Properties.Detail()) != 0 {
		return nil, fmt.Errorf("built-in agent %q is externally managed", name)
	}
	return env, nil
}

// CreateBuiltinAgent adopts an existing built-in agent only from a known baseline.
func (c *Client) CreateBuiltinAgent(ctx context.Context, name string, settings BuiltinAgentSettings) (*BuiltinAgentEnvelope, error) {
	return c.patchBuiltinAgent(ctx, name, settings, true)
}

// UpdateBuiltinAgent uses PATCH because PUT would reset omitted settings.
func (c *Client) UpdateBuiltinAgent(ctx context.Context, name string, settings BuiltinAgentSettings) (*BuiltinAgentEnvelope, error) {
	return c.patchBuiltinAgent(ctx, name, settings, false)
}

func (c *Client) patchBuiltinAgent(ctx context.Context, name string, settings BuiltinAgentSettings, create bool) (*BuiltinAgentEnvelope, error) {
	existing, err := c.writableBuiltinAgent(ctx, name)
	if err != nil {
		return nil, err
	}
	p := existing.Properties
	if create && (p.CustomInstructions != nil || !p.AllowAsTopLevelAgent || p.AllowAsSubagent) {
		return nil, fmt.Errorf("%w: built-in agent %q has existing settings", ErrAlreadyExists, name)
	}
	if settings == (BuiltinAgentSettings{}) {
		return existing, nil
	}
	payload := ExtensionEnvelope[BuiltinAgentSettings]{Name: name, Type: builtinAgentWireType, Properties: settings}
	var env BuiltinAgentEnvelope
	if err := c.DoJSON(ctx, http.MethodPatch, builtinAgentsBasePath+"/"+url.PathEscape(name), payload, &env); err != nil {
		return nil, builtinAgentError(err)
	}
	return &env, nil
}

// ResetBuiltinAgent restores the shipped settings of a built-in agent. The agent itself is never deleted.
func (c *Client) ResetBuiltinAgent(ctx context.Context, name string) error {
	if _, err := c.writableBuiltinAgent(ctx, name); IsNotFound(err) {
		return nil
	} else if err != nil {
		return err
	}
	return builtinAgentError(c.builtinAgents().Delete(ctx, name))
}
