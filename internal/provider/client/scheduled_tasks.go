// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import "context"

const scheduledTasksBasePath = "/api/v2/extendedAgent/scheduledtasks"

// ScheduledTaskEnvelope represents the top-level scheduled task resource envelope on the SRE Agent data plane.
type ScheduledTaskEnvelope = ExtensionEnvelope[ScheduledTaskProperties]

// ScheduledTaskProperties holds the configuration, server lifecycle status, and optional ownership markers of a scheduled task.
type ScheduledTaskProperties struct {
	Description         *string `json:"description,omitempty"`
	CronExpression      string  `json:"cronExpression"`
	StartTime           *string `json:"startTime,omitempty"`
	EndTime             *string `json:"endTime,omitempty"`
	AgentPrompt         string  `json:"agentPrompt"`
	Agent               *string `json:"agent,omitempty"`
	ThreadID            *string `json:"threadId"` // PUT preserves an omitted threadId and clears it on null.
	CreatedBy           string  `json:"createdBy,omitempty"`
	Status              string  `json:"status,omitempty"`
	MaxExecutions       *int64  `json:"maxExecutions,omitempty"`
	NotificationChannel *string `json:"notificationChannel,omitempty"`
	AgentMode           string  `json:"agentMode,omitempty"`
	ModelTier           *string `json:"modelTier,omitempty"`
	OwnershipFields
}

func (c *Client) scheduledTasks() extensionClient[ScheduledTaskProperties] {
	return extensionClient[ScheduledTaskProperties]{
		c:        c,
		basePath: scheduledTasksBasePath,
		wireType: "ScheduledTask",
		noun:     "scheduled task",
		plural:   "scheduled tasks",
	}
}

// ListScheduledTasks returns all scheduled tasks configured on the SRE Agent instance.
func (c *Client) ListScheduledTasks(ctx context.Context) ([]ScheduledTaskEnvelope, error) {
	return c.scheduledTasks().List(ctx)
}

// GetScheduledTask fetches a single scheduled task by name. Returns ErrNotFound (IsNotFound) on a non-HTML HTTP 404.
func (c *Client) GetScheduledTask(ctx context.Context, name string) (*ScheduledTaskEnvelope, error) {
	return c.scheduledTasks().Get(ctx, name)
}

// CreateScheduledTask creates a new scheduled task after a pre-flight GET returns 404. Returns ErrAlreadyExists if found.
func (c *Client) CreateScheduledTask(ctx context.Context, name string, props ScheduledTaskProperties) (*ScheduledTaskEnvelope, error) {
	return c.scheduledTasks().Create(ctx, name, props)
}

// UpdateScheduledTask replaces a scheduled task via PUT while preserving unmodeled server properties.
func (c *Client) UpdateScheduledTask(ctx context.Context, name string, props ScheduledTaskProperties) (*ScheduledTaskEnvelope, error) {
	return c.scheduledTasks().Update(ctx, name, props)
}

// PutScheduledTask creates or replaces a scheduled task via PUT /api/v2/extendedAgent/scheduledtasks/{name}.
func (c *Client) PutScheduledTask(ctx context.Context, name string, props ScheduledTaskProperties) (*ScheduledTaskEnvelope, error) {
	return c.scheduledTasks().Put(ctx, name, props)
}

// DeleteScheduledTask removes a scheduled task by name. HTTP 404 Not Found is treated as idempotent success.
func (c *Client) DeleteScheduledTask(ctx context.Context, name string) error {
	return c.scheduledTasks().Delete(ctx, name)
}
