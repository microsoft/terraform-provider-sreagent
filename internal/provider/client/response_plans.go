// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
)

const responsePlansBasePath = "/api/v2/incidentManagement/incidentFilters"

// ResponsePlanEnvelope represents the top-level incident filter (response plan) envelope on the SRE Agent data plane.
type ResponsePlanEnvelope = ExtensionEnvelope[ResponsePlanProperties]

// StringOrIntSlice decodes JSON arrays whose elements may be strings or integers
// (such as numeric owning team identifiers) and always marshals as a string slice.
type StringOrIntSlice []string

// UnmarshalJSON accepts null or a JSON array of strings or integer numbers.
func (s *StringOrIntSlice) UnmarshalJSON(data []byte) error {
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		*s = nil
		return nil
	}

	var rawItems []json.RawMessage
	if err := json.Unmarshal(trimmed, &rawItems); err != nil {
		return err
	}

	out := make([]string, 0, len(rawItems))
	for _, raw := range rawItems {
		item := bytes.TrimSpace(raw)
		if len(item) == 0 || bytes.Equal(item, []byte("null")) {
			continue
		}
		if item[0] == '"' {
			var str string
			if err := json.Unmarshal(item, &str); err != nil {
				return err
			}
			out = append(out, str)
			continue
		}
		var n int64
		if err := json.Unmarshal(item, &n); err != nil {
			return fmt.Errorf("decoding string-or-integer element %s: %w", string(item), err)
		}
		out = append(out, strconv.FormatInt(n, 10))
	}
	*s = out
	return nil
}

// MarshalJSON encodes the slice as a standard JSON string array.
func (s StringOrIntSlice) MarshalJSON() ([]byte, error) {
	if s == nil {
		return []byte("null"), nil
	}
	return json.Marshal([]string(s))
}

// AzMonitorFilterSettings holds Azure Monitor-specific match criteria for a response plan.
type AzMonitorFilterSettings struct {
	TargetResourceType *string `json:"targetResourceType,omitempty"`
	TargetResource     *string `json:"targetResource,omitempty"`
}

// ServiceNowCustomField matches one custom (u_*) ServiceNow incident field by exact value.
type ServiceNowCustomField struct {
	Field string `json:"field"`
	Value string `json:"value"`
}

// ResponsePlanProperties holds the configuration, server defaults, and optional ownership markers of a response plan.
type ResponsePlanProperties struct {
	Name                              string                   `json:"name,omitempty"`
	IncidentPlatform                  string                   `json:"incidentPlatform"`
	HandlingAgent                     string                   `json:"handlingAgent"`
	HandlingAgents                    []string                 `json:"handlingAgents,omitempty"`
	AgentMode                         string                   `json:"agentMode,omitempty"`
	IsEnabled                         *bool                    `json:"isEnabled,omitempty"`
	Priorities                        []string                 `json:"priorities,omitempty"`
	TitleContains                     *string                  `json:"titleContains,omitempty"`
	TitleContainsAll                  []string                 `json:"titleContainsAll,omitempty"`
	TitleContainsAny                  []string                 `json:"titleContainsAny,omitempty"`
	TitleNotContains                  []string                 `json:"titleNotContains,omitempty"`
	IncidentType                      *string                  `json:"incidentType,omitempty"`
	IncidentTypes                     []string                 `json:"incidentTypes,omitempty"`
	ImpactedService                   *string                  `json:"impactedService,omitempty"`
	OwningTeamID                      *string                  `json:"owningTeamId,omitempty"`
	OwningTeamIDs                     StringOrIntSlice         `json:"owningTeamIds,omitempty"`
	AlertID                           *string                  `json:"alertId,omitempty"`
	AzMonitorFilterSettings           *AzMonitorFilterSettings `json:"azMonitorFilterSettings,omitempty"`
	AssignmentGroups                  []string                 `json:"assignmentGroups,omitempty"`
	State                             *string                  `json:"state,omitempty"`
	Category                          *string                  `json:"category,omitempty"`
	Subcategory                       *string                  `json:"subcategory,omitempty"`
	ConfigurationItem                 *string                  `json:"configurationItem,omitempty"`
	CallerID                          *string                  `json:"callerId,omitempty"`
	Location                          *string                  `json:"location,omitempty"`
	Impact                            *string                  `json:"impact,omitempty"`
	Urgency                           *string                  `json:"urgency,omitempty"`
	Severity                          *string                  `json:"severity,omitempty"`
	CustomFields                      []ServiceNowCustomField  `json:"customFields,omitempty"`
	MergeEnabled                      *bool                    `json:"mergeEnabled,omitempty"`
	MergeWindowHours                  *int64                   `json:"mergeWindowHours,omitempty"`
	MaxAutomatedInvestigationAttempts *int64                   `json:"maxAutomatedInvestigationAttempts,omitempty"`
	CreatedAt                         string                   `json:"createdAt,omitempty"`
	OwnershipFields
}

func (c *Client) responsePlans() extensionClient[ResponsePlanProperties] {
	return extensionClient[ResponsePlanProperties]{
		c:        c,
		basePath: responsePlansBasePath,
		wireType: "IncidentFilter",
		noun:     "response plan",
		plural:   "response plans",
	}
}

// ListResponsePlans returns all response plans (incident filters) configured on the SRE Agent instance.
func (c *Client) ListResponsePlans(ctx context.Context) ([]ResponsePlanEnvelope, error) {
	return c.responsePlans().List(ctx)
}

// GetResponsePlan fetches a single response plan by name. Returns ErrNotFound (IsNotFound) on a non-HTML HTTP 404.
func (c *Client) GetResponsePlan(ctx context.Context, name string) (*ResponsePlanEnvelope, error) {
	return c.responsePlans().Get(ctx, name)
}

// CreateResponsePlan creates a new response plan after a pre-flight GET returns 404. Returns ErrAlreadyExists if found.
func (c *Client) CreateResponsePlan(ctx context.Context, name string, props ResponsePlanProperties) (*ResponsePlanEnvelope, error) {
	return c.responsePlans().Create(ctx, name, props)
}

// UpdateResponsePlan replaces a response plan via PUT while preserving unmodeled server properties.
func (c *Client) UpdateResponsePlan(ctx context.Context, name string, props ResponsePlanProperties) (*ResponsePlanEnvelope, error) {
	return c.responsePlans().Update(ctx, name, props)
}

// PutResponsePlan creates or replaces a response plan via PUT /api/v2/incidentManagement/incidentFilters/{name}.
func (c *Client) PutResponsePlan(ctx context.Context, name string, props ResponsePlanProperties) (*ResponsePlanEnvelope, error) {
	return c.responsePlans().Put(ctx, name, props)
}

// DeleteResponsePlan removes a response plan by name. HTTP 404 Not Found is treated as idempotent success.
func (c *Client) DeleteResponsePlan(ctx context.Context, name string) error {
	return c.responsePlans().Delete(ctx, name)
}
