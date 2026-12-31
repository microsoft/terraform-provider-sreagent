// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
)

const toolsBasePath = "/api/v2/extendedAgent/tools"

// ErrToolTypeMismatch is returned when UpdateTool encounters an existing tool whose stored
// properties.type does not match the tool family being updated.
var ErrToolTypeMismatch = errors.New("SRE Agent tool type mismatch")

// IsToolTypeMismatch reports whether err indicates a cross-type tool update conflict.
func IsToolTypeMismatch(err error) bool {
	return errors.Is(err, ErrToolTypeMismatch)
}

// Polymorphic properties.type discriminators used by /api/v2/extendedAgent/tools.
const (
	ToolTypeLink           = "LinkTool"
	ToolTypePythonFunction = "PythonFunctionTool"
	ToolTypePythonLegacy   = "PythonTool"
	ToolTypeKusto          = "KustoTool"
)

// IsLinkToolType reports whether toolType identifies a LinkTool.
func IsLinkToolType(toolType string) bool {
	return toolType == ToolTypeLink
}

// IsPythonToolType reports whether toolType identifies a PythonFunctionTool or legacy PythonTool.
func IsPythonToolType(toolType string) bool {
	return toolType == ToolTypePythonFunction || toolType == ToolTypePythonLegacy
}

// IsKustoToolType reports whether toolType identifies a KustoTool.
func IsKustoToolType(toolType string) bool {
	return toolType == ToolTypeKusto
}

func toolTypesCompatible(existingType, targetType string) bool {
	switch {
	case IsLinkToolType(targetType):
		return IsLinkToolType(existingType)
	case IsPythonToolType(targetType):
		return IsPythonToolType(existingType)
	case IsKustoToolType(targetType):
		return IsKustoToolType(existingType)
	default:
		return existingType == targetType
	}
}

var (
	linkToolModeledKeys = map[string]struct{}{
		"type":        {},
		"description": {},
		"toolmode":    {},
		"parameters":  {},
		"template":    {},
	}
	pythonToolModeledKeys = map[string]struct{}{
		"type":           {},
		"description":    {},
		"toolmode":       {},
		"parameters":     {},
		"functioncode":   {},
		"timeoutseconds": {},
		"dependencies":   {},
		"authenabled":    {},
		"authscopes":     {},
	}
	kustoToolModeledKeys = map[string]struct{}{
		"type":        {},
		"description": {},
		"toolmode":    {},
		"parameters":  {},
		"connector":   {},
		"clusteruri":  {},
		"database":    {},
		"query":       {},
	}
)

// ToolEnvelope represents the top-level extended agent tool envelope on the SRE Agent data plane.
type ToolEnvelope = ExtensionEnvelope[ToolProperties]

// ToolParameter describes an input parameter accepted by an extended agent tool.
type ToolParameter struct {
	Name        string  `json:"name"`
	Type        *string `json:"type,omitempty"`
	Description *string `json:"description,omitempty"`
	Required    bool    `json:"required"`
}

// ToolProperties holds the shared and type-specific configuration of an extended agent tool
// alongside optional server ownership markers. Unmodeled keys for the active tool type
// (such as connector on LinkTool/PythonFunctionTool, or mode/clusterHint/attributes on KustoTool)
// are preserved automatically on UpdateTool.
type ToolProperties struct {
	Type           string          `json:"type"`
	Description    *string         `json:"description,omitempty"`
	ToolMode       *string         `json:"toolMode,omitempty"`
	Parameters     []ToolParameter `json:"parameters,omitempty"`
	Template       *string         `json:"template,omitempty"`
	FunctionCode   *string         `json:"functionCode,omitempty"`
	TimeoutSeconds *int64          `json:"timeoutSeconds,omitempty"`
	Dependencies   []string        `json:"dependencies,omitempty"`
	AuthEnabled    *bool           `json:"authEnabled,omitempty"`
	AuthScopes     []string        `json:"authScopes,omitempty"`
	Connector      *string         `json:"connector,omitempty"`
	ClusterURI     *string         `json:"clusterUri,omitempty"`
	Database       *string         `json:"database,omitempty"`
	Query          *string         `json:"query,omitempty"`
	OwnershipFields
}

func (c *Client) tools() extensionClient[ToolProperties] {
	return extensionClient[ToolProperties]{
		c:        c,
		basePath: toolsBasePath,
		wireType: "ExtendedAgentTool",
		noun:     "tool",
		plural:   "tools",
		normalize: func(p ToolProperties) ToolProperties {
			if p.Type == ToolTypePythonLegacy {
				p.Type = ToolTypePythonFunction
			}
			if len(p.Parameters) == 0 {
				p.Parameters = nil
			}
			if len(p.Dependencies) == 0 {
				p.Dependencies = nil
			}
			if len(p.AuthScopes) == 0 {
				p.AuthScopes = nil
			}
			return p
		},
		validateExisting: func(name string, rawExisting []byte, normalized ToolProperties) error {
			var existing struct {
				Properties struct {
					Type string `json:"type"`
				} `json:"properties"`
			}
			if err := json.Unmarshal(bytes.TrimSpace(rawExisting), &existing); err != nil {
				return fmt.Errorf("decoding existing tool type for %q: %w", name, err)
			}
			if !toolTypesCompatible(existing.Properties.Type, normalized.Type) {
				return fmt.Errorf("%w: existing tool %q has type %q, cannot update as %q", ErrToolTypeMismatch, name, existing.Properties.Type, normalized.Type)
			}
			return nil
		},
		mergeExisting: mergeToolParameters,
		modeledKeys: func(p ToolProperties) map[string]struct{} {
			switch {
			case IsLinkToolType(p.Type):
				return linkToolModeledKeys
			case IsPythonToolType(p.Type):
				return pythonToolModeledKeys
			case IsKustoToolType(p.Type):
				return kustoToolModeledKeys
			default:
				return modeledJSONKeysForType(reflect.TypeOf(p))
			}
		},
	}
}

var toolParameterModeledKeys = modeledJSONKeysForType(reflect.TypeFor[ToolParameter]())

// mergeToolParameters copies keys the provider does not model (such as a fixed value) from each
// existing parameter to the outgoing parameter with the same name.
func mergeToolParameters(rawExisting []byte, outProps map[string]json.RawMessage) error {
	var existing struct {
		Properties struct {
			Parameters []map[string]json.RawMessage `json:"parameters"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(bytes.TrimSpace(rawExisting), &existing); err != nil {
		return fmt.Errorf("decoding existing parameters: %w", err)
	}
	rawOutgoing, ok := outProps["parameters"]
	if !ok || len(existing.Properties.Parameters) == 0 {
		return nil
	}
	var outgoing []map[string]json.RawMessage
	if err := json.Unmarshal(rawOutgoing, &outgoing); err != nil {
		return fmt.Errorf("decoding outgoing parameters: %w", err)
	}

	byName := make(map[string]map[string]json.RawMessage, len(existing.Properties.Parameters))
	for _, param := range existing.Properties.Parameters {
		byName[string(param["name"])] = param
	}
	for _, param := range outgoing {
		for k, v := range byName[string(param["name"])] {
			if _, modeled := toolParameterModeledKeys[strings.ToLower(k)]; !modeled {
				param[k] = v
			}
		}
	}

	merged, err := json.Marshal(outgoing)
	if err != nil {
		return fmt.Errorf("encoding merged parameters: %w", err)
	}
	outProps["parameters"] = merged
	return nil
}

// ListTools returns all extended agent tools of all types configured on the SRE Agent instance.
func (c *Client) ListTools(ctx context.Context) ([]ToolEnvelope, error) {
	return c.tools().List(ctx)
}

// GetTool fetches a single extended agent tool by name. Returns ErrNotFound (IsNotFound) on a non-HTML HTTP 404.
func (c *Client) GetTool(ctx context.Context, name string) (*ToolEnvelope, error) {
	return c.tools().Get(ctx, name)
}

// CreateTool creates a new extended agent tool after a pre-flight GET returns 404. Returns ErrAlreadyExists if found.
func (c *Client) CreateTool(ctx context.Context, name string, props ToolProperties) (*ToolEnvelope, error) {
	return c.tools().Create(ctx, name, props)
}

// UpdateTool replaces an extended agent tool via PUT while preserving unmodeled server properties.
func (c *Client) UpdateTool(ctx context.Context, name string, props ToolProperties) (*ToolEnvelope, error) {
	return c.tools().Update(ctx, name, props)
}

// PutTool creates or replaces an extended agent tool via PUT /api/v2/extendedAgent/tools/{name}.
func (c *Client) PutTool(ctx context.Context, name string, props ToolProperties) (*ToolEnvelope, error) {
	return c.tools().Put(ctx, name, props)
}

// DeleteTool removes an extended agent tool by name. HTTP 404 Not Found is treated as idempotent success.
func (c *Client) DeleteTool(ctx context.Context, name string) error {
	return c.tools().Delete(ctx, name)
}
