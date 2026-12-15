// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import "context"

const subagentsBasePath = "/api/v2/extendedAgent/agents"

// SubagentEnvelope represents the top-level subagent resource envelope on the SRE Agent data plane.
type SubagentEnvelope = ExtensionEnvelope[SubagentProperties]

// SubagentHooks holds per-subagent lifecycle hook lists keyed by event type under properties.hooks.
type SubagentHooks struct {
	Start       []HookDefinition `json:"Start,omitempty"`
	PreToolUse  []HookDefinition `json:"PreToolUse,omitempty"`
	PostToolUse []HookDefinition `json:"PostToolUse,omitempty"`
	Stop        []HookDefinition `json:"Stop,omitempty"`
}

// IsEmpty reports whether all four lifecycle event hook lists are empty.
func (h *SubagentHooks) IsEmpty() bool {
	if h == nil {
		return true
	}
	return len(h.Start) == 0 &&
		len(h.PreToolUse) == 0 &&
		len(h.PostToolUse) == 0 &&
		len(h.Stop) == 0
}

func normalizeHookDefinitions(in []HookDefinition) []HookDefinition {
	if len(in) == 0 {
		return nil
	}
	out := make([]HookDefinition, len(in))
	copy(out, in)
	for i := range out {
		if len(out[i].Sources) == 0 {
			out[i].Sources = nil
		}
	}
	return out
}

// SubagentProperties holds the configuration and optional server ownership markers of a subagent.
type SubagentProperties struct {
	Instructions           string         `json:"instructions"`
	HandoffDescription     string         `json:"handoffDescription"`
	Tools                  []string       `json:"tools"`
	MCPTools               []string       `json:"mcpTools"`
	CommonTools            []string       `json:"commonTools"`
	CommonPrompts          []string       `json:"commonPrompts"`
	Connectors             []string       `json:"connectors"`
	AllowedSkills          []string       `json:"allowedSkills"`
	AllowParallelToolCalls *bool          `json:"allowParallelToolCalls,omitempty"`
	AllowAsSubagent        *bool          `json:"allowAsSubagent,omitempty"`
	AllowAsTopLevelAgent   *bool          `json:"allowAsTopLevelAgent,omitempty"`
	EnableSkills           *bool          `json:"enableSkills,omitempty"`
	LLMModelName           *string        `json:"llmModelName"`
	Temperature            *float64       `json:"temperature"`
	Hooks                  *SubagentHooks `json:"hooks"`
	OwnershipFields
	IsBuiltIn *bool `json:"isBuiltIn,omitempty"`
	IsSystem  *bool `json:"isSystem,omitempty"`
}

// Detail returns human-readable markers for any populated external, built-in, or system ownership fields.
func (p SubagentProperties) Detail() []string {
	reasons := p.OwnershipFields.Detail()
	if p.IsBuiltIn != nil && *p.IsBuiltIn {
		reasons = append(reasons, "isBuiltIn=true")
	}
	if p.IsSystem != nil && *p.IsSystem {
		reasons = append(reasons, "isSystem=true")
	}
	return reasons
}

func (c *Client) subagents() extensionClient[SubagentProperties] {
	return extensionClient[SubagentProperties]{
		c:        c,
		basePath: subagentsBasePath,
		wireType: "ExtendedAgent",
		noun:     "subagent",
		plural:   "subagents",
		normalize: func(p SubagentProperties) SubagentProperties {
			if p.Tools == nil {
				p.Tools = []string{}
			}
			if p.MCPTools == nil {
				p.MCPTools = []string{}
			}
			if p.CommonTools == nil {
				p.CommonTools = []string{}
			}
			if p.CommonPrompts == nil {
				p.CommonPrompts = []string{}
			}
			if p.Connectors == nil {
				p.Connectors = []string{}
			}
			if p.AllowedSkills == nil {
				p.AllowedSkills = []string{}
			}
			if p.Hooks != nil {
				if p.Hooks.IsEmpty() {
					p.Hooks = nil
				} else {
					normalized := SubagentHooks{
						Start:       normalizeHookDefinitions(p.Hooks.Start),
						PreToolUse:  normalizeHookDefinitions(p.Hooks.PreToolUse),
						PostToolUse: normalizeHookDefinitions(p.Hooks.PostToolUse),
						Stop:        normalizeHookDefinitions(p.Hooks.Stop),
					}
					p.Hooks = &normalized
				}
			}
			return p
		},
	}
}

// ListSubagents returns all subagents configured on the SRE Agent instance.
func (c *Client) ListSubagents(ctx context.Context) ([]SubagentEnvelope, error) {
	return c.subagents().List(ctx)
}

// GetSubagent fetches a single subagent by name. Returns ErrNotFound (IsNotFound) on a non-HTML HTTP 404.
func (c *Client) GetSubagent(ctx context.Context, name string) (*SubagentEnvelope, error) {
	return c.subagents().Get(ctx, name)
}

// CreateSubagent creates a new subagent after a pre-flight GET returns 404. Returns ErrAlreadyExists if found.
func (c *Client) CreateSubagent(ctx context.Context, name string, props SubagentProperties) (*SubagentEnvelope, error) {
	return c.subagents().Create(ctx, name, props)
}

// UpdateSubagent replaces a subagent via PUT while preserving unmodeled server properties.
func (c *Client) UpdateSubagent(ctx context.Context, name string, props SubagentProperties) (*SubagentEnvelope, error) {
	return c.subagents().Update(ctx, name, props)
}

// PutSubagent creates or replaces a subagent via PUT /api/v2/extendedAgent/agents/{name}.
func (c *Client) PutSubagent(ctx context.Context, name string, props SubagentProperties) (*SubagentEnvelope, error) {
	return c.subagents().Put(ctx, name, props)
}

// DeleteSubagent removes a subagent by name. HTTP 404 Not Found is treated as idempotent success.
func (c *Client) DeleteSubagent(ctx context.Context, name string) error {
	return c.subagents().Delete(ctx, name)
}
