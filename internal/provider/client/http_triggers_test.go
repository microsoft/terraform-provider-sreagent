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

func TestHTTPTriggersClient_ListEnvelopeFormats(t *testing.T) {
	t.Parallel()

	sample := []HTTPTriggerEnvelope{
		{
			Name: "alert-webhook",
			Type: "HttpTrigger",
			Properties: HTTPTriggerProperties{
				Name:           "alert-webhook",
				Description:    stringPtr("Investigate inbound alert payloads."),
				AgentPrompt:    stringPtr("Analyze the attached alert payload."),
				AgentMode:      "review",
				ModelTier:      stringPtr("GeneralPurpose"),
				CreatedBy:      "api",
				CreatedAt:      "2026-07-01T00:00:00Z",
				TriggerEnabled: boolPtr(true),
				TriggerURL:     "https://agent.azuresre.ai/api/v1/httptriggers/trigger/alert-webhook",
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
				if r.Method != http.MethodGet || r.URL.Path != "/api/v2/extendedAgent/httpTriggers" || r.URL.RawQuery != "" {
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

			got, err := c.ListHTTPTriggers(context.Background())
			if err != nil {
				t.Fatalf("ListHTTPTriggers() error: %v", err)
			}
			if len(got) != 1 || got[0].Name != "alert-webhook" || got[0].Properties.TriggerURL != "https://agent.azuresre.ai/api/v1/httptriggers/trigger/alert-webhook" {
				t.Fatalf("ListHTTPTriggers() = %+v, want single alert-webhook trigger", got)
			}
		})
	}
}

func TestHTTPTriggersClient_ListNextLinkPaginationAndGuards(t *testing.T) {
	t.Parallel()

	t.Run("multi-page nextLink", func(t *testing.T) {
		t.Parallel()
		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Query().Get("page") {
			case "":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value":    []HTTPTriggerEnvelope{{Name: "trigger-1", Properties: HTTPTriggerProperties{AgentMode: "review"}}},
					"nextLink": "/api/v2/extendedAgent/httpTriggers?page=2",
				})
			case "2":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value":    []HTTPTriggerEnvelope{{Name: "trigger-2", Properties: HTTPTriggerProperties{AgentMode: "autonomous"}}},
					"nextLink": srv.URL + "/api/v2/extendedAgent/httpTriggers?page=3",
				})
			case "3":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value": []HTTPTriggerEnvelope{{Name: "trigger-3", Properties: HTTPTriggerProperties{AgentMode: "readonly"}}},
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

		got, err := c.ListHTTPTriggers(context.Background())
		if err != nil {
			t.Fatalf("ListHTTPTriggers() error: %v", err)
		}
		if len(got) != 3 || got[0].Name != "trigger-1" || got[1].Name != "trigger-2" || got[2].Name != "trigger-3" {
			t.Fatalf("ListHTTPTriggers() = %+v, want 3 triggers across 3 pages", got)
		}
	})

	t.Run("pagination loop rejected", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value":    []HTTPTriggerEnvelope{{Name: "loop"}},
				"nextLink": "/api/v2/extendedAgent/httpTriggers",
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

		_, err = c.ListHTTPTriggers(context.Background())
		if err == nil || !strings.Contains(err.Error(), "loop") {
			t.Fatalf("ListHTTPTriggers() err = %v, want pagination loop error", err)
		}
	})

	t.Run("page limit rejected", func(t *testing.T) {
		t.Parallel()
		var page atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			n := page.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value":    []HTTPTriggerEnvelope{{Name: fmt.Sprintf("trigger-%d", n)}},
				"nextLink": fmt.Sprintf("/api/v2/extendedAgent/httpTriggers?page=%d", n+1),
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

		_, err = c.ListHTTPTriggers(context.Background())
		if err == nil || !strings.Contains(err.Error(), "maximum page limit") {
			t.Fatalf("ListHTTPTriggers() err = %v, want maximum page limit error", err)
		}
	})
}

func TestHTTPTriggersClient_GetEmptyBodyHTMLAndOwnership(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/extendedAgent/httpTriggers/empty":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("  \n\t "))
		case "/api/v2/extendedAgent/httpTriggers/html404":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>SPA fallback</body></html>"))
		case "/api/v2/extendedAgent/httpTriggers/plugin-trigger":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"name": "plugin-trigger",
				"type": "HttpTrigger",
				"properties": {
					"agentPrompt": "Summarize alert.",
					"agentMode": "review",
					"triggerEnabled": true,
					"triggerUrl": "https://agent.azuresre.ai/api/v1/httptriggers/trigger/plugin-trigger",
					"sourcePluginInstallation": "contoso/sre-plugin@1.0.0",
					"workspacePath": "/workspace/triggers/plugin-trigger",
					"sourceCodeRepo": "https://github.com/contoso/sre-triggers"
				}
			}`))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"HTTP trigger missing not found"}`))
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

	if _, err := c.GetHTTPTrigger(context.Background(), "empty"); err == nil || !strings.Contains(err.Error(), "empty response body") {
		t.Fatalf("GetHTTPTrigger(empty) err = %v, want empty response body error", err)
	}

	if _, err := c.GetHTTPTrigger(context.Background(), "html404"); !errors.Is(err, ErrRouteUnavailable) || IsNotFound(err) {
		t.Fatalf("GetHTTPTrigger(html404) err = %v, want ErrRouteUnavailable (and not IsNotFound)", err)
	}

	if _, err := c.GetHTTPTrigger(context.Background(), "missing"); !IsNotFound(err) || !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetHTTPTrigger(missing) err = %v, want ErrNotFound", err)
	}

	env, err := c.GetHTTPTrigger(context.Background(), "plugin-trigger")
	if err != nil {
		t.Fatalf("GetHTTPTrigger(plugin-trigger) error: %v", err)
	}
	if env.Properties.SourcePluginInstallation != "contoso/sre-plugin@1.0.0" {
		t.Fatalf("SourcePluginInstallation = %q, want contoso/sre-plugin@1.0.0", env.Properties.SourcePluginInstallation)
	}
	if env.Properties.WorkspacePath != "/workspace/triggers/plugin-trigger" {
		t.Fatalf("WorkspacePath = %q, want /workspace/triggers/plugin-trigger", env.Properties.WorkspacePath)
	}
	if env.Properties.SourceCodeRepo != "https://github.com/contoso/sre-triggers" {
		t.Fatalf("SourceCodeRepo = %q, want https://github.com/contoso/sre-triggers", env.Properties.SourceCodeRepo)
	}
}

func TestHTTPTriggersClient_CRUDFollowUpGetAndIdempotentDelete(t *testing.T) {
	t.Parallel()

	var putPayload HTTPTriggerEnvelope
	var getCalls atomic.Int32
	var deleteCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			t.Errorf("unexpected query params %q on data-plane HTTP trigger route", r.URL.RawQuery)
		}
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/api/v2/extendedAgent/httpTriggers/alert-webhook":
			if err := json.NewDecoder(r.Body).Decode(&putPayload); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			// Simulate live server PUT acknowledgement without properties.
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"triggerId": "alert-webhook",
				"message":   "HTTP trigger created successfully",
			})
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/extendedAgent/httpTriggers/alert-webhook":
			getCalls.Add(1)
			resp := putPayload
			resp.Properties.Name = "alert-webhook"
			resp.Properties.ID = "alert-webhook"
			resp.Properties.CreatedBy = "api"
			resp.Properties.CreatedAt = "2026-07-01T00:00:00Z"
			resp.Properties.TriggerEnabled = boolPtr(true)
			resp.Properties.TriggerURL = "https://agent.azuresre.ai/api/v1/httptriggers/trigger/alert-webhook"
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v2/extendedAgent/httpTriggers/alert-webhook":
			n := deleteCalls.Add(1)
			if n == 1 {
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{"message": "HTTP trigger deleted successfully"})
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"HTTP trigger alert-webhook not found"}`))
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

	created, err := c.PutHTTPTrigger(context.Background(), "alert-webhook", HTTPTriggerProperties{
		Description: stringPtr("Inbound alert webhook"),
		AgentPrompt: stringPtr("Investigate the attached alert payload."),
		Agent:       stringPtr("incident-investigator"),
		AgentMode:   "review",
		ModelTier:   stringPtr("GeneralPurpose"),
		ThreadID:    stringPtr("11111111-2222-3333-4444-555555555555"),
	})
	if err != nil {
		t.Fatalf("PutHTTPTrigger() error: %v", err)
	}
	if putPayload.Type != "HttpTrigger" || putPayload.Name != "alert-webhook" {
		t.Fatalf("unexpected PUT payload envelope: %+v", putPayload)
	}
	if getCalls.Load() != 1 {
		t.Fatalf("expected 1 follow-up GET after acknowledgement PUT, got %d", getCalls.Load())
	}
	if created.Properties.TriggerURL != "https://agent.azuresre.ai/api/v1/httptriggers/trigger/alert-webhook" {
		t.Fatalf("unexpected TriggerURL: %q", created.Properties.TriggerURL)
	}
	if created.Properties.TriggerEnabled == nil || !*created.Properties.TriggerEnabled {
		t.Fatalf("unexpected TriggerEnabled: %v", created.Properties.TriggerEnabled)
	}
	if created.Properties.CreatedBy != "api" || created.Properties.CreatedAt != "2026-07-01T00:00:00Z" {
		t.Fatalf("unexpected created metadata: by=%q at=%q", created.Properties.CreatedBy, created.Properties.CreatedAt)
	}

	fetched, err := c.GetHTTPTrigger(context.Background(), "alert-webhook")
	if err != nil {
		t.Fatalf("GetHTTPTrigger() error: %v", err)
	}
	if fetched.Properties.ThreadID == nil || *fetched.Properties.ThreadID != "11111111-2222-3333-4444-555555555555" {
		t.Fatalf("unexpected fetched threadId: %v", fetched.Properties.ThreadID)
	}

	if err := c.DeleteHTTPTrigger(context.Background(), "alert-webhook"); err != nil {
		t.Fatalf("first DeleteHTTPTrigger() error: %v", err)
	}
	if err := c.DeleteHTTPTrigger(context.Background(), "alert-webhook"); err != nil {
		t.Fatalf("second DeleteHTTPTrigger() (404) should be idempotent, got: %v", err)
	}
}
