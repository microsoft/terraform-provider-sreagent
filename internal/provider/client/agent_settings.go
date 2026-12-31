// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"sort"
	"strings"
)

const (
	// AgentSettingsSingletonName is the fixed name of the singleton global settings object.
	AgentSettingsSingletonName = "default"
	agentSettingsPath          = "/api/v2/extendedAgent/globalSettings/default"
	agentSettingsWireType      = "GlobalSettings"
	toolSettingsBasePath       = "/api/v2/extendedAgent/toolSettings"
	toolInventoriesBasePath    = "/api/v2/extendedAgent/toolInventories"
)

// ToolSettingsScope identifies a scoped tool-settings collection on the data plane.
const (
	ToolSettingsScopeBuiltin = "builtin"
	ToolSettingsScopeMCP     = "mcp"
	ToolSettingsScopeCustom  = "custom"
)

// AgentSettingsEnvelope represents the singleton globalSettings/default envelope on the SRE Agent data plane.
type AgentSettingsEnvelope = ExtensionEnvelope[AgentSettingsProperties]

// AgentSettingsProperties holds the configuration of the agent-wide globalSettings/default object.
type AgentSettingsProperties struct {
	CustomInstructions        string                     `json:"customInstructions"`
	ToolPermissions           *ToolPermissions           `json:"toolPermissions,omitempty"`
	ToolStatuses              []StatusEntry              `json:"toolStatuses"`
	SkillStatuses             []StatusEntry              `json:"skillStatuses"`
	ApprovalExpirationSetting *ApprovalExpirationSetting `json:"approvalExpirationSetting,omitempty"`
	OwnershipFields
}

// ToolPermissions holds allow, ask, and deny tool permission lists.
// The server requires all three arrays to be present whenever toolPermissions is sent.
type ToolPermissions struct {
	Allow []string `json:"allow"`
	Ask   []string `json:"ask"`
	Deny  []string `json:"deny"`
}

// StatusEntry represents a single tool or skill enabled/disabled entry on the data plane.
type StatusEntry struct {
	Name    string `json:"name"`
	Enabled bool   `json:"enabled"`
}

// ApprovalExpirationSetting controls automatic expiration of pending tool-approval prompts.
type ApprovalExpirationSetting struct {
	Enabled                     bool   `json:"enabled"`
	ApprovalExpirationInMinutes *int64 `json:"approvalExpirationInMinutes"`
}

// AgentSettingsUpdate describes the desired modeled settings and status overrides for a
// read-modify-write PUT to /api/v2/extendedAgent/globalSettings/default.
type AgentSettingsUpdate struct {
	CustomInstructions        string
	ToolPermissions           ToolPermissions
	ApprovalExpirationSetting ApprovalExpirationSetting
	ToolStatusOverrides       map[string]bool
	SkillStatusOverrides      map[string]bool
}

// GetAgentSettings fetches the singleton globalSettings/default object from the data plane.
// Returns ErrNotFound on a confirmed non-HTML 404 and ErrRouteUnavailable on an HTML response.
func (c *Client) GetAgentSettings(ctx context.Context) (*AgentSettingsEnvelope, error) {
	raw, err := c.doRaw(ctx, http.MethodGet, agentSettingsPath, nil)
	if err != nil {
		return nil, err
	}

	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("GET %s returned an empty response body", agentSettingsPath)
	}

	var env AgentSettingsEnvelope
	if err := json.Unmarshal(trimmed, &env); err != nil {
		return nil, fmt.Errorf("decoding GET agent settings response: %w", err)
	}
	if strings.TrimSpace(env.Name) == "" {
		env.Name = AgentSettingsSingletonName
	}
	return &env, nil
}

// BuiltinToolDefaults returns whether each built-in tool is enabled by default, keyed by lowercase tool name.
// globalSettings/default lists only the tools whose status differs from this default.
func (c *Client) BuiltinToolDefaults(ctx context.Context) (map[string]bool, error) {
	return c.ToolInventoryDefaults(ctx, ToolSettingsScopeBuiltin)
}

func validateToolSettingsScope(scope string) error {
	switch scope {
	case ToolSettingsScopeBuiltin, ToolSettingsScopeMCP, ToolSettingsScopeCustom:
		return nil
	default:
		return fmt.Errorf("invalid tool settings scope %q: must be one of builtin, mcp, or custom", scope)
	}
}

// ToolInventoryDefaults returns whether each tool in the given scope (builtin, mcp, or custom) is enabled by
// default, keyed by lowercase tool name.
func (c *Client) ToolInventoryDefaults(ctx context.Context, scope string) (map[string]bool, error) {
	if err := validateToolSettingsScope(scope); err != nil {
		return nil, err
	}
	invPath := toolInventoriesBasePath + "/" + scope
	var inventory struct {
		Properties struct {
			Tools []struct {
				Name        string `json:"name"`
				DefaultMode string `json:"defaultMode"`
			} `json:"tools"`
		} `json:"properties"`
	}
	raw, err := c.doRaw(ctx, http.MethodGet, invPath, nil)
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(bytes.TrimSpace(raw), &inventory); err != nil {
		return nil, fmt.Errorf("decoding GET %s tool inventory response: %w", scope, err)
	}
	if inventory.Properties.Tools == nil {
		return nil, fmt.Errorf("GET %s returned no properties.tools array", invPath)
	}
	defaults := make(map[string]bool, len(inventory.Properties.Tools))
	for _, tool := range inventory.Properties.Tools {
		name := strings.ToLower(tool.Name)
		if strings.TrimSpace(name) == "" {
			return nil, fmt.Errorf("GET %s returned a tool without a name", invPath)
		}
		switch strings.ToLower(tool.DefaultMode) {
		case "enabled", "always":
			defaults[name] = true
		case "disabled":
			defaults[name] = false
		default:
			return nil, fmt.Errorf("GET %s returned an unknown defaultMode for tool %q", invPath, tool.Name)
		}
	}
	return defaults, nil
}

type toolSettingsPayload struct {
	Properties toolSettingsProperties `json:"properties"`
}

type toolSettingsProperties struct {
	Overrides []toolSettingsOverride `json:"overrides"`
}

type toolSettingsOverride struct {
	Name       string `json:"name"`
	Enablement string `json:"enablement,omitempty"`
}

func decodeToolSettingsOverrides(raw []byte, path string) ([]StatusEntry, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("%s returned an empty response body", path)
	}
	var payload toolSettingsPayload
	if err := json.Unmarshal(trimmed, &payload); err != nil {
		return nil, fmt.Errorf("decoding %s response: %w", path, err)
	}
	out := make([]StatusEntry, 0, len(payload.Properties.Overrides))
	for _, ov := range payload.Properties.Overrides {
		if strings.TrimSpace(ov.Name) == "" {
			continue
		}
		switch strings.ToLower(ov.Enablement) {
		case "enabled":
			out = append(out, StatusEntry{Name: ov.Name, Enabled: true})
		case "disabled":
			out = append(out, StatusEntry{Name: ov.Name, Enabled: false})
		}
	}
	return out, nil
}

// GetToolSettingsOverrides reads explicit enablement overrides from GET /api/v2/extendedAgent/toolSettings/{scope}.
// Permission-only overrides without an enablement field are omitted.
func (c *Client) GetToolSettingsOverrides(ctx context.Context, scope string) ([]StatusEntry, error) {
	if err := validateToolSettingsScope(scope); err != nil {
		return nil, err
	}
	p := toolSettingsBasePath + "/" + scope
	raw, err := c.doRaw(ctx, http.MethodGet, p, nil)
	if err != nil {
		return nil, err
	}
	return decodeToolSettingsOverrides(raw, "GET "+p)
}

// PatchToolSettingsEnablement merges enablement overrides via PATCH /api/v2/extendedAgent/toolSettings/{scope}.
// Omitted tools and existing permission overrides are preserved by the server.
func (c *Client) PatchToolSettingsEnablement(ctx context.Context, scope string, overrides map[string]bool) ([]StatusEntry, error) {
	if err := validateToolSettingsScope(scope); err != nil {
		return nil, err
	}
	if len(overrides) == 0 {
		return nil, nil
	}
	names := make([]string, 0, len(overrides))
	for name := range overrides {
		names = append(names, name)
	}
	sort.Strings(names)

	items := make([]toolSettingsOverride, 0, len(names))
	for _, name := range names {
		enablement := "disabled"
		if overrides[name] {
			enablement = "enabled"
		}
		items = append(items, toolSettingsOverride{
			Name:       name,
			Enablement: enablement,
		})
	}

	p := toolSettingsBasePath + "/" + scope
	raw, err := c.doRaw(ctx, http.MethodPatch, p, toolSettingsPayload{
		Properties: toolSettingsProperties{Overrides: items},
	})
	if err != nil {
		return nil, err
	}
	return decodeToolSettingsOverrides(raw, "PATCH "+p)
}

// GetAgentSettingsRaw fetches the raw JSON response body of GET /api/v2/extendedAgent/globalSettings/default.
func (c *Client) GetAgentSettingsRaw(ctx context.Context) (json.RawMessage, error) {
	raw, err := c.doRaw(ctx, http.MethodGet, agentSettingsPath, nil)
	if err != nil {
		return nil, err
	}

	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, fmt.Errorf("GET %s returned an empty response body", agentSettingsPath)
	}
	return json.RawMessage(append([]byte(nil), trimmed...)), nil
}

// PutAgentSettingsRaw writes a raw JSON payload directly to PUT /api/v2/extendedAgent/globalSettings/default.
// Any top-level "tags" key (returned as null by GET but rejected by PUT) is stripped before sending.
func (c *Client) PutAgentSettingsRaw(ctx context.Context, payload json.RawMessage) error {
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(bytes.TrimSpace(payload), &envelope); err == nil {
		if _, hasTags := envelope["tags"]; hasTags {
			delete(envelope, "tags")
			cleaned, marshalErr := json.Marshal(envelope)
			if marshalErr != nil {
				return fmt.Errorf("encoding cleaned agent settings payload: %w", marshalErr)
			}
			payload = json.RawMessage(cleaned)
		}
	}
	_, err := c.doRaw(ctx, http.MethodPut, agentSettingsPath, payload)
	return err
}

// UpdateAgentSettings performs a read-modify-write PUT against /api/v2/extendedAgent/globalSettings/default.
// It preserves unmodeled top-level properties (excluding ownership and read-only metadata) and
// merges ToolStatusOverrides and SkillStatusOverrides onto the server's existing status entries
// so server-seeded tools and skills are never dropped. Any error on the pre-PUT GET, including
// HTTP 404, aborts without issuing PUT so a transient 404 can never wipe server-seeded statuses.
func (c *Client) UpdateAgentSettings(ctx context.Context, update AgentSettingsUpdate) (*AgentSettingsEnvelope, error) {
	rawExisting, err := c.doRaw(ctx, http.MethodGet, agentSettingsPath, nil)
	if err != nil {
		return nil, err
	}

	trimmedExisting := bytes.TrimSpace(rawExisting)
	if len(trimmedExisting) == 0 {
		return nil, fmt.Errorf("GET %s before PUT returned an empty response body", agentSettingsPath)
	}

	var existingEnv AgentSettingsEnvelope
	if err := json.Unmarshal(trimmedExisting, &existingEnv); err != nil {
		return nil, fmt.Errorf("decoding existing agent settings before PUT: %w", err)
	}

	tp := normalizeToolPermissions(update.ToolPermissions)
	aes := update.ApprovalExpirationSetting
	props := AgentSettingsProperties{
		CustomInstructions:        update.CustomInstructions,
		ToolPermissions:           &tp,
		ToolStatuses:              mergeStatusEntries(existingEnv.Properties.ToolStatuses, update.ToolStatusOverrides),
		SkillStatuses:             mergeStatusEntries(existingEnv.Properties.SkillStatuses, update.SkillStatusOverrides),
		ApprovalExpirationSetting: &aes,
	}

	typedPayload := AgentSettingsEnvelope{
		Name:       AgentSettingsSingletonName,
		Type:       agentSettingsWireType,
		Properties: props,
	}

	mergedProps, err := mergeUnmodeledProperties(trimmedExisting, props)
	if err != nil {
		return nil, fmt.Errorf("merging unmodeled agent settings properties: %w", err)
	}
	reqPayload := rawExtensionEnvelope{
		Name:       AgentSettingsSingletonName,
		Type:       agentSettingsWireType,
		Properties: mergedProps,
	}

	raw, err := c.doRaw(ctx, http.MethodPut, agentSettingsPath, reqPayload)
	if err != nil {
		return nil, err
	}

	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return &typedPayload, nil
	}

	var respEnv AgentSettingsEnvelope
	if err := json.Unmarshal(trimmed, &respEnv); err != nil {
		return nil, fmt.Errorf("decoding PUT agent settings response: %w", err)
	}
	if strings.TrimSpace(respEnv.Name) == "" {
		respEnv.Name = AgentSettingsSingletonName
	}
	return &respEnv, nil
}

func normalizeToolPermissions(tp ToolPermissions) ToolPermissions {
	allow := tp.Allow
	if allow == nil {
		allow = []string{}
	}
	ask := tp.Ask
	if ask == nil {
		ask = []string{}
	}
	deny := tp.Deny
	if deny == nil {
		deny = []string{}
	}
	return ToolPermissions{
		Allow: allow,
		Ask:   ask,
		Deny:  deny,
	}
}

// Match names without regard to case, but keep the spelling returned by the server.
func mergeStatusEntries(existing []StatusEntry, overrides map[string]bool) []StatusEntry {
	merged := make([]StatusEntry, len(existing))
	copy(merged, existing)

	if len(overrides) == 0 {
		return merged
	}

	index := make(map[string]int, len(merged))
	for i, entry := range merged {
		index[strings.ToLower(entry.Name)] = i
	}

	keys := make([]string, 0, len(overrides))
	for k := range overrides {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	for _, name := range keys {
		enabled := overrides[name]
		key := strings.ToLower(name)
		if idx, ok := index[key]; ok {
			merged[idx].Enabled = enabled
		} else {
			index[key] = len(merged)
			merged = append(merged, StatusEntry{
				Name:    name,
				Enabled: enabled,
			})
		}
	}

	return merged
}
