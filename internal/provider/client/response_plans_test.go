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

func TestResponsePlansClient_ListEnvelopeFormats(t *testing.T) {
	t.Parallel()

	sample := []ResponsePlanEnvelope{
		{
			Name: "sev1-api-alerts",
			Type: "IncidentFilter",
			Properties: ResponsePlanProperties{
				Name:                              "Sev1 API Alerts",
				IncidentPlatform:                  "AzMonitor",
				HandlingAgent:                     "incident-investigator",
				AgentMode:                         "review",
				IsEnabled:                         boolPtr(true),
				Priorities:                        []string{"Sev0", "Sev1"},
				TitleContains:                     stringPtr("api-gateway"),
				MergeEnabled:                      boolPtr(true),
				MergeWindowHours:                  int64Ptr(3),
				MaxAutomatedInvestigationAttempts: int64Ptr(3),
				InvestigationStartDelaySeconds:    int64Ptr(0),
				CreatedAt:                         "2026-07-01T00:00:00Z",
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
				if r.Method != http.MethodGet || r.URL.Path != "/api/v2/incidentManagement/incidentFilters" || r.URL.RawQuery != "" {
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

			got, err := c.ListResponsePlans(context.Background())
			if err != nil {
				t.Fatalf("ListResponsePlans() error: %v", err)
			}
			if len(got) != 1 || got[0].Name != "sev1-api-alerts" || got[0].Properties.Name != "Sev1 API Alerts" {
				t.Fatalf("ListResponsePlans() = %+v, want single sev1-api-alerts plan", got)
			}
		})
	}
}

func TestResponsePlansClient_ListNextLinkPaginationAndGuards(t *testing.T) {
	t.Parallel()

	t.Run("multi-page nextLink", func(t *testing.T) {
		t.Parallel()
		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Query().Get("page") {
			case "":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value":    []ResponsePlanEnvelope{{Name: "plan-1", Properties: ResponsePlanProperties{IncidentPlatform: "AzMonitor", HandlingAgent: "meta_agent"}}},
					"nextLink": "/api/v2/incidentManagement/incidentFilters?page=2",
				})
			case "2":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value":    []ResponsePlanEnvelope{{Name: "plan-2", Properties: ResponsePlanProperties{IncidentPlatform: "PagerDuty", HandlingAgent: "meta_agent"}}},
					"nextLink": srv.URL + "/api/v2/incidentManagement/incidentFilters?page=3",
				})
			case "3":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value": []ResponsePlanEnvelope{{Name: "plan-3", Properties: ResponsePlanProperties{IncidentPlatform: "ServiceNow", HandlingAgent: "meta_agent"}}},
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

		got, err := c.ListResponsePlans(context.Background())
		if err != nil {
			t.Fatalf("ListResponsePlans() error: %v", err)
		}
		if len(got) != 3 || got[0].Name != "plan-1" || got[1].Name != "plan-2" || got[2].Name != "plan-3" {
			t.Fatalf("ListResponsePlans() = %+v, want 3 plans across 3 pages", got)
		}
	})

	t.Run("pagination loop rejected", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value":    []ResponsePlanEnvelope{{Name: "loop"}},
				"nextLink": "/api/v2/incidentManagement/incidentFilters",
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

		_, err = c.ListResponsePlans(context.Background())
		if err == nil || !strings.Contains(err.Error(), "loop") {
			t.Fatalf("ListResponsePlans() err = %v, want pagination loop error", err)
		}
	})

	t.Run("page limit rejected", func(t *testing.T) {
		t.Parallel()
		var page atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			n := page.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value":    []ResponsePlanEnvelope{{Name: fmt.Sprintf("plan-%d", n)}},
				"nextLink": fmt.Sprintf("/api/v2/incidentManagement/incidentFilters?page=%d", n+1),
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

		_, err = c.ListResponsePlans(context.Background())
		if err == nil || !strings.Contains(err.Error(), "maximum page limit") {
			t.Fatalf("ListResponsePlans() err = %v, want maximum page limit error", err)
		}
	})
}

func TestResponsePlansClient_GetEmptyBodyHTMLNumericTeamsAndOwnership(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/incidentManagement/incidentFilters/empty":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(" \n\t "))
		case "/api/v2/incidentManagement/incidentFilters/html404":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>SPA fallback</body></html>"))
		case "/api/v2/incidentManagement/incidentFilters/plugin-plan":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"name": "plugin-plan",
				"type": "IncidentFilter",
				"properties": {
					"name": "Plugin Plan",
					"incidentPlatform": "AzMonitor",
					"handlingAgent": "meta_agent",
					"isEnabled": true,
					"owningTeamIds": [1001, "team-alpha"],
					"sourcePluginInstallation": "contoso/sre-plugin@1.0.0",
					"workspacePath": "/workspace/plans/plugin-plan",
					"sourceCodeRepo": "https://github.com/contoso/sre-plans"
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

	if _, err := c.GetResponsePlan(context.Background(), "empty"); err == nil || !strings.Contains(err.Error(), "empty response body") {
		t.Fatalf("GetResponsePlan(empty) err = %v, want empty response body error", err)
	}

	if _, err := c.GetResponsePlan(context.Background(), "html404"); !errors.Is(err, ErrRouteUnavailable) || IsNotFound(err) {
		t.Fatalf("GetResponsePlan(html404) err = %v, want ErrRouteUnavailable (and not IsNotFound)", err)
	}

	if _, err := c.GetResponsePlan(context.Background(), "missing"); !IsNotFound(err) || !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetResponsePlan(missing) err = %v, want ErrNotFound", err)
	}

	env, err := c.GetResponsePlan(context.Background(), "plugin-plan")
	if err != nil {
		t.Fatalf("GetResponsePlan(plugin-plan) error: %v", err)
	}
	if len(env.Properties.OwningTeamIDs) != 2 || env.Properties.OwningTeamIDs[0] != "1001" || env.Properties.OwningTeamIDs[1] != "team-alpha" {
		t.Fatalf("OwningTeamIDs = %+v, want [1001 team-alpha]", env.Properties.OwningTeamIDs)
	}
	if env.Properties.SourcePluginInstallation != "contoso/sre-plugin@1.0.0" {
		t.Fatalf("SourcePluginInstallation = %q, want contoso/sre-plugin@1.0.0", env.Properties.SourcePluginInstallation)
	}
	if env.Properties.WorkspacePath != "/workspace/plans/plugin-plan" {
		t.Fatalf("WorkspacePath = %q, want /workspace/plans/plugin-plan", env.Properties.WorkspacePath)
	}
	if env.Properties.SourceCodeRepo != "https://github.com/contoso/sre-plans" {
		t.Fatalf("SourceCodeRepo = %q, want https://github.com/contoso/sre-plans", env.Properties.SourceCodeRepo)
	}
}

func TestResponsePlansClient_CRUDAndIdempotentDelete(t *testing.T) {
	t.Parallel()

	var putPayload ResponsePlanEnvelope
	var deleteCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			t.Errorf("unexpected query params %q on data-plane response plan route", r.URL.RawQuery)
		}
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/api/v2/incidentManagement/incidentFilters/sev1-api-alerts":
			if err := json.NewDecoder(r.Body).Decode(&putPayload); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			resp := putPayload
			resp.Properties.CreatedAt = "2026-07-01T00:00:00Z"
			if resp.Properties.MergeEnabled == nil {
				resp.Properties.MergeEnabled = boolPtr(true)
			}
			if resp.Properties.MergeWindowHours == nil {
				resp.Properties.MergeWindowHours = int64Ptr(3)
			}
			if resp.Properties.MaxAutomatedInvestigationAttempts == nil {
				resp.Properties.MaxAutomatedInvestigationAttempts = int64Ptr(3)
			}
			if resp.Properties.InvestigationStartDelaySeconds == nil {
				resp.Properties.InvestigationStartDelaySeconds = int64Ptr(0)
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/incidentManagement/incidentFilters/sev1-api-alerts":
			resp := putPayload
			resp.Properties.CreatedAt = "2026-07-01T00:00:00Z"
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(resp)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v2/incidentManagement/incidentFilters/sev1-api-alerts":
			n := deleteCalls.Add(1)
			if n == 1 {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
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

	created, err := c.PutResponsePlan(context.Background(), "sev1-api-alerts", ResponsePlanProperties{
		Name:             "Sev1 API Alerts",
		IncidentPlatform: "AzMonitor",
		HandlingAgent:    "incident-investigator",
		AgentMode:        "review",
		IsEnabled:        boolPtr(true),
		Priorities:       []string{"Sev0", "Sev1"},
		TitleContains:    stringPtr("api-gateway"),
		AzMonitorFilterSettings: &AzMonitorFilterSettings{
			TargetResourceType: stringPtr("Microsoft.App/containerApps"),
		},
	})
	if err != nil {
		t.Fatalf("PutResponsePlan() error: %v", err)
	}
	if putPayload.Type != "IncidentFilter" || putPayload.Name != "sev1-api-alerts" || putPayload.Properties.Name != "Sev1 API Alerts" {
		t.Fatalf("unexpected PUT payload envelope: %+v", putPayload)
	}
	if created.Properties.CreatedAt != "2026-07-01T00:00:00Z" {
		t.Fatalf("unexpected CreatedAt: %q", created.Properties.CreatedAt)
	}
	if created.Properties.MergeWindowHours == nil || *created.Properties.MergeWindowHours != 3 {
		t.Fatalf("unexpected default MergeWindowHours: %v", created.Properties.MergeWindowHours)
	}

	fetched, err := c.GetResponsePlan(context.Background(), "sev1-api-alerts")
	if err != nil {
		t.Fatalf("GetResponsePlan() error: %v", err)
	}
	if fetched.Properties.AzMonitorFilterSettings == nil || fetched.Properties.AzMonitorFilterSettings.TargetResourceType == nil || *fetched.Properties.AzMonitorFilterSettings.TargetResourceType != "Microsoft.App/containerApps" {
		t.Fatalf("unexpected AzMonitorFilterSettings: %+v", fetched.Properties.AzMonitorFilterSettings)
	}

	if err := c.DeleteResponsePlan(context.Background(), "sev1-api-alerts"); err != nil {
		t.Fatalf("first DeleteResponsePlan() error: %v", err)
	}
	if err := c.DeleteResponsePlan(context.Background(), "sev1-api-alerts"); err != nil {
		t.Fatalf("second DeleteResponsePlan() (404) should be idempotent, got: %v", err)
	}
}
