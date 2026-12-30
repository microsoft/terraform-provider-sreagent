// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestScheduledTasksClient_ListEnvelopeFormats(t *testing.T) {
	t.Parallel()

	sample := []ScheduledTaskEnvelope{
		{
			Name: "daily-health-digest",
			Type: "ScheduledTask",
			Properties: ScheduledTaskProperties{
				Description:    stringPtr("Summarize overnight Azure resource health alerts."),
				CronExpression: "0 9 * * 1-5",
				AgentPrompt:    "Review resource health events from the last 24 hours.",
				AgentMode:      "review",
				Status:         "Active",
				StartTime:      stringPtr("2026-07-01T00:00:00Z"),
				CreatedBy:      "api",
			},
		},
	}

	cases := []struct {
		name string
		body any
	}{
		{name: "bare array", body: sample},
		{name: "value envelope", body: map[string]any{"value": sample}},
		{name: "values envelope", body: map[string]any{"values": sample}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v2/extendedAgent/scheduledtasks" || r.URL.RawQuery != "" {
					t.Errorf("unexpected request %s %s?%s", r.Method, r.URL.Path, r.URL.RawQuery)
					http.NotFound(w, r)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(tc.body)
			}))
			t.Cleanup(srv.Close)

			c, err := New(Options{
				Endpoint:      srv.URL,
				TokenScope:    "https://azuresre.dev/.default",
				RetryBackoffs: []time.Duration{time.Millisecond},
				Credential:    &staticCredential{token: "t"},
			})
			if err != nil {
				t.Fatalf("New() error: %v", err)
			}

			got, err := c.ListScheduledTasks(context.Background())
			if err != nil {
				t.Fatalf("ListScheduledTasks() error: %v", err)
			}
			if len(got) != 1 || got[0].Name != "daily-health-digest" || got[0].Properties.CronExpression != "0 9 * * 1-5" {
				t.Fatalf("ListScheduledTasks() = %+v, want single daily-health-digest task", got)
			}
		})
	}
}

func TestScheduledTasksClient_ListNextLinkPaginationAndGuards(t *testing.T) {
	t.Parallel()

	t.Run("multi-page nextLink", func(t *testing.T) {
		t.Parallel()
		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Query().Get("page") {
			case "":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value":    []ScheduledTaskEnvelope{{Name: "task-1", Properties: ScheduledTaskProperties{CronExpression: "0 9 * * *"}}},
					"nextLink": "/api/v2/extendedAgent/scheduledtasks?page=2",
				})
			case "2":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value":    []ScheduledTaskEnvelope{{Name: "task-2", Properties: ScheduledTaskProperties{CronExpression: "0 10 * * *"}}},
					"nextLink": srv.URL + "/api/v2/extendedAgent/scheduledtasks?page=3",
				})
			case "3":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value": []ScheduledTaskEnvelope{{Name: "task-3", Properties: ScheduledTaskProperties{CronExpression: "0 11 * * *"}}},
				})
			default:
				http.NotFound(w, r)
			}
		}))
		t.Cleanup(srv.Close)

		c, err := New(Options{
			Endpoint:      srv.URL,
			TokenScope:    "https://azuresre.dev/.default",
			RetryBackoffs: []time.Duration{time.Millisecond},
			Credential:    &staticCredential{token: "t"},
		})
		if err != nil {
			t.Fatalf("New() error: %v", err)
		}

		got, err := c.ListScheduledTasks(context.Background())
		if err != nil {
			t.Fatalf("ListScheduledTasks() error: %v", err)
		}
		if len(got) != 3 || got[0].Name != "task-1" || got[1].Name != "task-2" || got[2].Name != "task-3" {
			t.Fatalf("ListScheduledTasks() = %+v, want 3 scheduled tasks across 3 pages", got)
		}
	})

	t.Run("pagination loop rejected", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value":    []ScheduledTaskEnvelope{{Name: "loop"}},
				"nextLink": "/api/v2/extendedAgent/scheduledtasks",
			})
		}))
		t.Cleanup(srv.Close)

		c, err := New(Options{
			Endpoint:      srv.URL,
			TokenScope:    "https://azuresre.dev/.default",
			RetryBackoffs: []time.Duration{time.Millisecond},
			Credential:    &staticCredential{token: "t"},
		})
		if err != nil {
			t.Fatalf("New() error: %v", err)
		}

		_, err = c.ListScheduledTasks(context.Background())
		if err == nil || !strings.Contains(err.Error(), "loop") {
			t.Fatalf("ListScheduledTasks() err = %v, want pagination loop error", err)
		}
	})

	t.Run("page limit rejected", func(t *testing.T) {
		t.Parallel()
		var page atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			n := page.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value":    []ScheduledTaskEnvelope{{Name: fmt.Sprintf("task-%d", n)}},
				"nextLink": fmt.Sprintf("/api/v2/extendedAgent/scheduledtasks?page=%d", n+1),
			})
		}))
		t.Cleanup(srv.Close)

		c, err := New(Options{
			Endpoint:      srv.URL,
			TokenScope:    "https://azuresre.dev/.default",
			RetryBackoffs: []time.Duration{time.Millisecond},
			Credential:    &staticCredential{token: "t"},
		})
		if err != nil {
			t.Fatalf("New() error: %v", err)
		}

		_, err = c.ListScheduledTasks(context.Background())
		if err == nil || !strings.Contains(err.Error(), "maximum page limit") {
			t.Fatalf("ListScheduledTasks() err = %v, want maximum page limit error", err)
		}
	})
}

func TestScheduledTasksClient_GetEmptyBodyHTMLAndOwnership(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/extendedAgent/scheduledtasks/empty":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("  \n\t "))
		case "/api/v2/extendedAgent/scheduledtasks/html404":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>SPA fallback</body></html>"))
		case "/api/v2/extendedAgent/scheduledtasks/plugin-task":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"name": "plugin-task",
				"type": "ScheduledTask",
				"properties": {
					"cronExpression": "0 9 * * *",
					"agentPrompt": "Summarize findings.",
					"status": "Active",
					"agentMode": "review",
					"sourcePluginInstallation": "contoso/sre-plugin@1.0.0",
					"workspacePath": "/workspace/tasks/plugin-task",
					"sourceCodeRepo": "https://github.com/contoso/sre-tasks"
				}
			}`))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
		}
	}))
	t.Cleanup(srv.Close)

	c, err := New(Options{
		Endpoint:      srv.URL,
		TokenScope:    "https://azuresre.dev/.default",
		RetryBackoffs: []time.Duration{time.Millisecond},
		Credential:    &staticCredential{token: "t"},
	})
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}

	if _, err := c.GetScheduledTask(context.Background(), "empty"); err == nil || !strings.Contains(err.Error(), "empty response body") {
		t.Fatalf("GetScheduledTask(empty) err = %v, want empty response body error", err)
	}

	if _, err := c.GetScheduledTask(context.Background(), "html404"); !errors.Is(err, ErrRouteUnavailable) || IsNotFound(err) {
		t.Fatalf("GetScheduledTask(html404) err = %v, want ErrRouteUnavailable (and not IsNotFound)", err)
	}

	if _, err := c.GetScheduledTask(context.Background(), "missing"); !IsNotFound(err) || !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetScheduledTask(missing) err = %v, want ErrNotFound", err)
	}

	env, err := c.GetScheduledTask(context.Background(), "plugin-task")
	if err != nil {
		t.Fatalf("GetScheduledTask(plugin-task) error: %v", err)
	}
	if env.Properties.SourcePluginInstallation != "contoso/sre-plugin@1.0.0" {
		t.Fatalf("SourcePluginInstallation = %q, want contoso/sre-plugin@1.0.0", env.Properties.SourcePluginInstallation)
	}
	if env.Properties.WorkspacePath != "/workspace/tasks/plugin-task" {
		t.Fatalf("WorkspacePath = %q, want /workspace/tasks/plugin-task", env.Properties.WorkspacePath)
	}
	if env.Properties.SourceCodeRepo != "https://github.com/contoso/sre-tasks" {
		t.Fatalf("SourceCodeRepo = %q, want https://github.com/contoso/sre-tasks", env.Properties.SourceCodeRepo)
	}
}

func TestScheduledTasksClient_CRUDAndIdempotentDelete(t *testing.T) {
	t.Parallel()

	var putPayload ScheduledTaskEnvelope
	var deleteCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			t.Errorf("unexpected query params %q on data-plane scheduled task route", r.URL.RawQuery)
		}
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/api/v2/extendedAgent/scheduledtasks/daily-health-digest":
			if err := json.NewDecoder(r.Body).Decode(&putPayload); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			putPayload.Properties.CreatedBy = "api"
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(putPayload)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/extendedAgent/scheduledtasks/daily-health-digest":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(putPayload)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v2/extendedAgent/scheduledtasks/daily-health-digest":
			n := deleteCalls.Add(1)
			if n == 1 {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	c, err := New(Options{
		Endpoint:      srv.URL,
		TokenScope:    "https://azuresre.dev/.default",
		RetryBackoffs: []time.Duration{time.Millisecond},
		Credential:    &staticCredential{token: "t"},
	})
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}

	created, err := c.PutScheduledTask(context.Background(), "daily-health-digest", ScheduledTaskProperties{
		Description:         stringPtr("Daily health digest"),
		CronExpression:      "0 9 * * 1-5",
		AgentPrompt:         "Summarize overnight alerts.",
		Agent:               stringPtr("incident-investigator"),
		AgentMode:           "review",
		Status:              "Paused",
		StartTime:           stringPtr("2099-01-01T00:00:00Z"),
		EndTime:             stringPtr("2099-12-31T23:59:59Z"),
		MaxExecutions:       int64Ptr(10),
		NotificationChannel: stringPtr("ops-digest"),
		ModelTier:           stringPtr("GeneralPurpose"),
	})
	if err != nil {
		t.Fatalf("PutScheduledTask() error: %v", err)
	}
	if putPayload.Type != "ScheduledTask" || putPayload.Name != "daily-health-digest" {
		t.Fatalf("unexpected PUT payload envelope: %+v", putPayload)
	}
	if created.Properties.Status != "Paused" || created.Properties.CreatedBy != "api" {
		t.Fatalf("unexpected created envelope: %+v", created)
	}

	fetched, err := c.GetScheduledTask(context.Background(), "daily-health-digest")
	if err != nil {
		t.Fatalf("GetScheduledTask() error: %v", err)
	}
	if fetched.Properties.MaxExecutions == nil || *fetched.Properties.MaxExecutions != 10 {
		t.Fatalf("unexpected fetched maxExecutions: %v", fetched.Properties.MaxExecutions)
	}
	if fetched.Properties.Agent == nil || *fetched.Properties.Agent != "incident-investigator" {
		t.Fatalf("unexpected fetched agent: %v", fetched.Properties.Agent)
	}

	if err := c.DeleteScheduledTask(context.Background(), "daily-health-digest"); err != nil {
		t.Fatalf("first DeleteScheduledTask() error: %v", err)
	}
	if err := c.DeleteScheduledTask(context.Background(), "daily-health-digest"); err != nil {
		t.Fatalf("second DeleteScheduledTask() (404) should be idempotent, got: %v", err)
	}
}
