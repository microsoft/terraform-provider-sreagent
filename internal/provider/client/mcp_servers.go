// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"
)

// ErrMCPServerExternallyOwned prevents writes if ownership changed after refresh.
var ErrMCPServerExternallyOwned = errors.New("MCP server is externally managed")

const (
	connectorsBasePath     = "/api/v2/extendedAgent/connectors"
	mcpDataConnectorType   = "Mcp"
	mcpDeletePollInterval  = 500 * time.Millisecond
	mcpDeletePollMaxChecks = 60
)

// mcpReservedKeys are the lowercase extendedProperties keys that configure an MCP connector.
// The server treats every other key as an HTTP header.
var mcpReservedKeys = map[string]struct{}{
	"type":                       {},
	"endpoint":                   {},
	"command":                    {},
	"args":                       {},
	"envs":                       {},
	"authtype":                   {},
	"bearertoken":                {},
	"armscope":                   {},
	"scopes":                     {},
	"dcrclientname":              {},
	"oauthclientid":              {},
	"oauthclientsecret":          {},
	"oauthcorrelationid":         {},
	"customheaders":              {},
	"oauthconnectionpartnertype": {},
	"partnertype":                {},
	"organization":               {},
	"toolsvisibletometaagent":    {},
	"selectedtools":              {},
	"usemanagedidentityasfic":    {},
	"federatedclientid":          {},
	"federatedtenantid":          {},
	"requireapprovaltools":       {},
	"sourceplugininstallation":   {},
}

// mcpUnmodeledKeys are the reserved keys that sreagent_mcp_server doesn't expose. Update copies them
// forward. The server returns a masked value as null and restores the stored value when it gets null back.
var mcpUnmodeledKeys = map[string]struct{}{
	"customheaders":              {},
	"oauthcorrelationid":         {},
	"oauthconnectionpartnertype": {},
	"partnertype":                {},
	"organization":               {},
	"selectedtools":              {},
	"usemanagedidentityasfic":    {},
	"federatedclientid":          {},
	"federatedtenantid":          {},
}

// IsReservedMCPKey reports whether the server reserves name for a connector setting, so it can't be a header.
func IsReservedMCPKey(name string) bool {
	_, reserved := mcpReservedKeys[strings.ToLower(name)]
	return reserved
}

// MCPServerEnvelope represents the top-level MCP connector envelope on the SRE Agent data plane.
type MCPServerEnvelope = ExtensionEnvelope[MCPServerProperties]

// MCPServerProperties holds the configuration and optional ownership markers of an MCP connector.
type MCPServerProperties struct {
	DataConnectorType  string                     `json:"dataConnectorType"`
	Identity           string                     `json:"identity,omitempty"`
	ExtendedProperties map[string]json.RawMessage `json:"extendedProperties"`
	Source             string                     `json:"source,omitempty"`

	OwnershipFields
}

// Has reports whether the connector has the extended property key, ignoring case. The value can be masked.
func (p MCPServerProperties) Has(key string) bool {
	_, ok := p.lookup(key)
	return ok
}

func (p MCPServerProperties) lookup(key string) (json.RawMessage, bool) {
	for k, v := range p.ExtendedProperties {
		if strings.EqualFold(k, key) {
			return v, true
		}
	}
	return nil, false
}

// StringValue returns the string stored under key, or an empty string when it is absent, masked, or not a string.
func (p MCPServerProperties) StringValue(key string) string {
	raw, _ := p.lookup(key)
	var value string
	if json.Unmarshal(raw, &value) != nil {
		return ""
	}
	return value
}

// StringList returns the array stored under key. A space-separated string is accepted because other clients
// store OAuth scopes that way.
func (p MCPServerProperties) StringList(key string) []string {
	raw, _ := p.lookup(key)
	var values []string
	if json.Unmarshal(raw, &values) == nil {
		return values
	}
	return strings.Fields(p.StringValue(key))
}

// HeaderNames returns the names of the custom HTTP headers. The server never returns header values.
func (p MCPServerProperties) HeaderNames() []string {
	var names []string
	for k := range p.ExtendedProperties {
		if !IsReservedMCPKey(k) {
			names = append(names, k)
		}
	}
	return names
}

// Detail returns human-readable markers when something other than Terraform owns the connector.
func (p MCPServerProperties) Detail() []string {
	owner := p.OwnershipFields
	if owner.SourcePluginInstallation == "" {
		owner.SourcePluginInstallation = p.StringValue("sourcePluginInstallation")
	}
	reasons := owner.Detail()
	if p.Source != "" && !strings.EqualFold(p.Source, "Agent") {
		reasons = append(reasons, fmt.Sprintf("source=%q", p.Source))
	}
	return reasons
}

func (c *Client) mcpServers() extensionClient[MCPServerProperties] {
	return extensionClient[MCPServerProperties]{
		c:               c,
		basePath:        connectorsBasePath,
		wireType:        "AgentConnector",
		noun:            "MCP server",
		plural:          "MCP servers",
		requireExisting: true,
		normalize: func(props MCPServerProperties) MCPServerProperties {
			props.DataConnectorType = mcpDataConnectorType
			return props
		},
		validateExisting: prepareMCPUpdate,
	}
}

// Validate and merge from the same GET that supplies unmodeled top-level properties.
// UpdateMCPServer owns the outgoing map, so the merge cannot change the caller's settings.
func prepareMCPUpdate(name string, raw []byte, outgoing MCPServerProperties) error {
	var existing MCPServerEnvelope
	if err := json.Unmarshal(raw, &existing); err != nil {
		return fmt.Errorf("decoding existing MCP server %q: %w", name, err)
	}
	if err := requireMCPConnector(name, existing.Properties.DataConnectorType); err != nil {
		return err
	}
	if len(existing.Properties.Detail()) != 0 {
		return ErrMCPServerExternallyOwned
	}
	for key, value := range existing.Properties.ExtendedProperties {
		if _, keep := mcpUnmodeledKeys[strings.ToLower(key)]; keep && !outgoing.Has(key) {
			outgoing.ExtendedProperties[key] = value
		}
	}
	return nil
}

// Connector errors can echo credentials from the request. Keep the status and
// request IDs, including the distinction between empty and nonempty 404s.
func mcpServerError(err error) error {
	var apiErr *APIError
	if errors.As(err, &apiErr) && apiErr.Body != "" {
		safe := *apiErr
		safe.Body = "[redacted]"
		return &safe
	}
	return err
}

func requireMCPConnector(name, connectorType string) error {
	if !strings.EqualFold(connectorType, mcpDataConnectorType) {
		return fmt.Errorf("connector %q has the type %q, not %q", name, connectorType, mcpDataConnectorType)
	}
	return nil
}

// GetMCPServer fetches a single MCP connector by name. Returns ErrNotFound (IsNotFound) on a non-HTML HTTP 404,
// and a plain error when the name belongs to a connector of another type.
func (c *Client) GetMCPServer(ctx context.Context, name string) (*MCPServerEnvelope, error) {
	env, err := c.mcpServers().Get(ctx, name)
	if err != nil {
		return nil, mcpServerError(err)
	}
	if err := requireMCPConnector(name, env.Properties.DataConnectorType); err != nil {
		return nil, err
	}
	return env, nil
}

// CreateMCPServer creates a new MCP connector after a pre-flight GET returns 404. Returns ErrAlreadyExists when
// a connector of any type has the name.
func (c *Client) CreateMCPServer(ctx context.Context, name string, props MCPServerProperties) (*MCPServerEnvelope, error) {
	env, err := c.mcpServers().Create(ctx, name, props)
	return env, mcpServerError(err)
}

// UpdateMCPServer replaces an MCP connector via PUT. It keeps connector settings that the provider doesn't model
// and drops headers that aren't in props.
func (c *Client) UpdateMCPServer(ctx context.Context, name string, props MCPServerProperties) (*MCPServerEnvelope, error) {
	merged := make(map[string]json.RawMessage, len(props.ExtendedProperties))
	maps.Copy(merged, props.ExtendedProperties)
	props.ExtendedProperties = merged
	env, err := c.mcpServers().Update(ctx, name, props)
	return env, mcpServerError(err)
}

// DeleteMCPServer removes an MCP connector by name and waits until the server stops returning it, so that a
// connector with the same name can be created right away. HTTP 404 Not Found is treated as idempotent success.
func (c *Client) DeleteMCPServer(ctx context.Context, name string) error {
	existing, err := c.GetMCPServer(ctx, name)
	if err != nil {
		if IsNotFound(err) {
			return nil
		}
		return err
	}
	if len(existing.Properties.Detail()) != 0 {
		return ErrMCPServerExternallyOwned
	}
	if err := c.mcpServers().Delete(ctx, name); err != nil {
		return mcpServerError(err)
	}
	for i := 0; i < mcpDeletePollMaxChecks; i++ {
		if _, err := c.mcpServers().Get(ctx, name); IsNotFound(err) {
			return nil
		} else if err != nil {
			return mcpServerError(err)
		}
		if err := sleepWithContext(ctx, mcpDeletePollInterval); err != nil {
			return err
		}
	}
	return fmt.Errorf("MCP server %q still exists after it was deleted", name)
}
