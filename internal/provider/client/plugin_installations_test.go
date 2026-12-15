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

func samplePluginInstallation(name, marketplaceName, pluginName string, autoUpdate bool) PluginInstallation {
	return PluginInstallation{
		Metadata: PluginInstallationMetadata{
			Name:      name,
			Tags:      []string{"team:sre"},
			CreatedAt: stringPtr("2026-12-15T20:14:45Z"),
			UpdatedAt: stringPtr("2026-12-15T20:14:45Z"),
		},
		Spec: PluginInstallationSpec{
			MarketplaceName: stringPtr(marketplaceName),
			PluginName:      pluginName,
			Description:     stringPtr("Sample plugin description."),
			Version:         stringPtr("0.1.0"),
			Source: &PluginInstallationSource{
				Type: "relative",
				Repo: stringPtr("contoso/sre-plugins"),
				URL:  stringPtr("./plugins/" + pluginName),
			},
			ImportedSkills: []PluginInstallationImportedSkill{
				{
					SkillName:         "triage-check",
					SourceSkillName:   "triage-check",
					SourceSkillSubDir: "skills",
					ImportedAt:        stringPtr("2026-12-15T20:14:45Z"),
				},
			},
			SourceCommit: stringPtr("83857471d6783b43728344f8f142ef8daa5653b0"),
			AutoUpdate:   autoUpdate,
		},
		McpConnectorStatus: &PluginInstallationMcpConnectorStatus{
			KnownStatus:   true,
			Configured:    []string{},
			Missing:       []string{},
			SetupRequired: false,
		},
	}
}

func TestPluginInstallationsClient_ListEnvelopeFormatsAndPagination(t *testing.T) {
	t.Parallel()

	sample := []PluginInstallation{
		samplePluginInstallation("contoso_triage", "contoso", "triage", false),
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
				if r.Method != http.MethodGet || r.URL.Path != "/api/v2/plugins/installations" {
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

			got, err := c.ListPluginInstallations(context.Background())
			if err != nil {
				t.Fatalf("ListPluginInstallations() error: %v", err)
			}
			if len(got) != 1 || got[0].Metadata.Name != "contoso_triage" || got[0].Spec.PluginName != "triage" {
				t.Fatalf("ListPluginInstallations() = %+v, want single contoso_triage", got)
			}
		})
	}

	t.Run("pagination loop rejected", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value":    sample,
				"nextLink": "/api/v2/plugins/installations",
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

		_, err = c.ListPluginInstallations(context.Background())
		if err == nil || !strings.Contains(err.Error(), "loop") {
			t.Fatalf("ListPluginInstallations() err = %v, want pagination loop error", err)
		}
	})

	t.Run("unknown envelope object rejected", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"items":[]}`))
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

		_, err = c.ListPluginInstallations(context.Background())
		if err == nil || !strings.Contains(err.Error(), "neither") {
			t.Fatalf("ListPluginInstallations() err = %v, want strict envelope error", err)
		}
	})
}

func TestPluginInstallationsClient_GetEmptyBodyHTMLAndNotFound(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/plugins/installations/empty":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(" \n "))
		case "/api/v2/plugins/installations/html404":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>SPA</body></html>"))
		default:
			w.Header().Set("Content-Type", "application/problem+json")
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

	if _, err := c.GetPluginInstallation(context.Background(), "empty"); err == nil || !strings.Contains(err.Error(), "empty response body") {
		t.Fatalf("GetPluginInstallation(empty) err = %v, want empty response body error", err)
	}
	if _, err := c.GetPluginInstallation(context.Background(), "html404"); !errors.Is(err, ErrRouteUnavailable) || IsNotFound(err) {
		t.Fatalf("GetPluginInstallation(html404) err = %v, want ErrRouteUnavailable", err)
	}
	if _, err := c.GetPluginInstallation(context.Background(), "missing"); !IsNotFound(err) || !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetPluginInstallation(missing) err = %v, want ErrNotFound", err)
	}
}

func TestPluginInstallationsClient_InstallWaitUpdateAndDelete(t *testing.T) {
	t.Parallel()

	var stored *PluginInstallation
	var mpPollCount atomic.Int32
	var postCount atomic.Int32
	var putCount atomic.Int32
	var deleteCount atomic.Int32
	var lastPutBody map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/extendedAgent/pluginMarketplaces/contoso":
			n := mpPollCount.Add(1)
			status := "Cloning"
			if n >= 2 {
				status = "Ready"
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(PluginMarketplaceEnvelope{
				Name: "contoso",
				Type: "Marketplace",
				Properties: PluginMarketplaceProperties{
					SourceType:  "github",
					SourceURL:   "contoso/sre-plugins",
					CloneStatus: status,
				},
			})

		case r.Method == http.MethodPost && r.URL.Path == "/api/v2/plugins/marketplaces/contoso/plugins/triage/install":
			postCount.Add(1)
			var req PluginInstallRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			autoUpdate := req.AutoUpdate != nil && *req.AutoUpdate
			inst := samplePluginInstallation("contoso_triage", "contoso", "triage", autoUpdate)
			stored = &inst
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(PluginInstallResult{
				Success:          true,
				InstallationName: "contoso_triage",
				SkillCount:       1,
				ImportedSkills: []PluginInstallSkillInfo{
					{SkillName: "triage-check", SourceSkillName: "triage-check", SourceSkillSubDir: "skills"},
				},
			})

		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/plugins/installations/contoso_triage":
			if stored == nil {
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(stored)

		case r.Method == http.MethodPut && r.URL.Path == "/api/v2/plugins/installations/contoso_triage":
			putCount.Add(1)
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			lastPutBody = body
			specMap, _ := body["spec"].(map[string]any)
			if stored != nil && specMap != nil {
				if au, ok := specMap["autoUpdate"].(bool); ok {
					stored.Spec.AutoUpdate = au
				}
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"metadata": stored.Metadata,
				"spec":     stored.Spec,
			})

		case r.Method == http.MethodDelete && r.URL.Path == "/api/v2/plugins/installations/contoso_triage":
			n := deleteCount.Add(1)
			stored = nil
			if n == 1 {
				w.WriteHeader(http.StatusAccepted)
				return
			}
			w.WriteHeader(http.StatusNoContent)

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

	installed, err := c.InstallMarketplacePlugin(context.Background(), "contoso", "triage", false)
	if err != nil {
		t.Fatalf("InstallMarketplacePlugin() error: %v", err)
	}
	if mpPollCount.Load() < 2 {
		t.Fatalf("expected marketplace readiness polling (>=2 GETs), got %d", mpPollCount.Load())
	}
	if installed.Metadata.Name != "contoso_triage" || installed.Spec.AutoUpdate || installed.Spec.SourceCommit == nil {
		t.Fatalf("unexpected installed record: %+v", installed)
	}

	// Pre-flight check must reject duplicate install without issuing another POST.
	beforePosts := postCount.Load()
	_, err = c.InstallMarketplacePlugin(context.Background(), "contoso", "triage", false)
	if !IsAlreadyExists(err) {
		t.Fatalf("duplicate InstallMarketplacePlugin() err = %v, want ErrAlreadyExists", err)
	}
	if postCount.Load() != beforePosts {
		t.Fatalf("duplicate InstallMarketplacePlugin() issued POST despite existing installation")
	}

	// Update autoUpdate in place, verifying tags and source identity are preserved.
	updated, err := c.UpdatePluginInstallationAutoUpdate(context.Background(), "contoso_triage", true)
	if err != nil {
		t.Fatalf("UpdatePluginInstallationAutoUpdate() error: %v", err)
	}
	if !updated.Spec.AutoUpdate {
		t.Fatalf("expected updated AutoUpdate=true, got false")
	}
	if putCount.Load() != 1 {
		t.Fatalf("putCount = %d, want 1", putCount.Load())
	}
	metaMap, _ := lastPutBody["metadata"].(map[string]any)
	if tags, ok := metaMap["tags"].([]any); !ok || len(tags) != 1 || tags[0] != "team:sre" {
		t.Fatalf("PUT payload did not preserve metadata.tags: %v", lastPutBody)
	}
	if _, hasStatus := lastPutBody["mcpConnectorStatus"]; hasStatus {
		t.Fatalf("PUT payload leaked top-level mcpConnectorStatus: %v", lastPutBody)
	}

	// Delete returns 202 then 204 idempotently.
	if err := c.DeletePluginInstallation(context.Background(), "contoso_triage"); err != nil {
		t.Fatalf("first DeletePluginInstallation() error: %v", err)
	}
	if err := c.DeletePluginInstallation(context.Background(), "contoso_triage"); err != nil {
		t.Fatalf("second DeletePluginInstallation() error: %v", err)
	}
}

func TestPluginInstallationsClient_InstallFailureAndMarketplaceFailed(t *testing.T) {
	t.Parallel()

	t.Run("marketplace clone failed aborts before install", func(t *testing.T) {
		t.Parallel()
		var postCalled atomic.Bool
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/plugins/installations/broken_plug":
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/extendedAgent/pluginMarketplaces/broken":
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(PluginMarketplaceEnvelope{
					Name:       "broken",
					Type:       "Marketplace",
					Properties: PluginMarketplaceProperties{CloneStatus: "Failed"},
				})
			case r.Method == http.MethodPost:
				postCalled.Store(true)
				w.WriteHeader(http.StatusBadRequest)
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

		_, err = c.InstallMarketplacePlugin(context.Background(), "broken", "plug", false)
		if err == nil || !strings.Contains(err.Error(), "clone failed") {
			t.Fatalf("InstallMarketplacePlugin() err = %v, want clone failed error", err)
		}
		if postCalled.Load() {
			t.Fatal("POST install should not be called when marketplace cloneStatus is Failed")
		}
	})

	t.Run("install result success false returns error", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/api/v2/plugins/installations/contoso_noskills":
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
			case r.Method == http.MethodPost && r.URL.Path == "/api/v2/plugins/marketplaces/contoso/plugins/noskills/install":
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(PluginInstallResult{
					Success: false,
					Error:   stringPtr("No skills found for this plugin"),
				})
			default:
				w.Header().Set("Content-Type", "application/problem+json")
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

		_, err = c.InstallMarketplacePlugin(context.Background(), "contoso", "noskills", false)
		if err == nil || !strings.Contains(err.Error(), "No skills found for this plugin") {
			t.Fatalf("InstallMarketplacePlugin() err = %v, want server error message", err)
		}
	})

	t.Run("path traversal rejected", func(t *testing.T) {
		t.Parallel()
		c, err := New(Options{
			Endpoint:      "https://example.azuresre.ai",
			TokenScope:    "https://azuresre.dev/.default",
			RetryBackoffs: []time.Duration{time.Millisecond},
			Credential:    &staticCredential{token: "t"},
		})
		if err != nil {
			t.Fatalf("New() error: %v", err)
		}
		if _, err := c.GetPluginInstallation(context.Background(), "../bad"); err == nil {
			t.Fatal("expected path traversal error from GetPluginInstallation")
		}
		if _, err := c.InstallMarketplacePlugin(context.Background(), "a/b", "plug", false); err == nil {
			t.Fatal("expected path traversal error from InstallMarketplacePlugin marketplace")
		}
		if _, err := c.InstallMarketplacePlugin(context.Background(), "mkt", "../plug", false); err == nil {
			t.Fatal("expected path traversal error from InstallMarketplacePlugin plugin")
		}
		if err := c.DeletePluginInstallation(context.Background(), fmt.Sprintf("a%sb", "\\")); err == nil {
			t.Fatal("expected path traversal error from DeletePluginInstallation")
		}
	})
}

func TestPluginInstallationsClient_UpdateAutoUpdateOmitsMcpServers(t *testing.T) {
	t.Parallel()

	stored := samplePluginInstallation("contoso_triage", "contoso", "triage", false)
	serverSideMcpServers := map[string]any{
		"pagerduty": map[string]any{"url": "https://mcp.example.com/pagerduty"},
	}
	var lastPutSpec map[string]any

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/plugins/installations/contoso_triage" {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet:
			// Simulate the real GET wire shape where spec.mcpServers is nulled across the wire boundary.
			raw, err := json.Marshal(stored)
			if err != nil {
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			var wire map[string]any
			_ = json.Unmarshal(raw, &wire)
			specMap := wire["spec"].(map[string]any)
			specMap["mcpServers"] = nil
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(wire)

		case http.MethodPut:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			lastPutSpec, _ = body["spec"].(map[string]any)
			if au, ok := lastPutSpec["autoUpdate"].(bool); ok {
				stored.Spec.AutoUpdate = au
			}
			// Simulate server-side preservation of stored mcpServers regardless of PUT input.
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"metadata": stored.Metadata,
				"spec":     stored.Spec,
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

	updated, err := c.UpdatePluginInstallationAutoUpdate(context.Background(), "contoso_triage", true)
	if err != nil {
		t.Fatalf("UpdatePluginInstallationAutoUpdate() error: %v", err)
	}
	if !updated.Spec.AutoUpdate {
		t.Fatalf("expected updated AutoUpdate=true, got false")
	}
	if _, hasMcp := lastPutSpec["mcpServers"]; hasMcp {
		t.Fatalf("expected PUT spec to omit server-managed mcpServers key, got %v", lastPutSpec)
	}
	if len(serverSideMcpServers) != 1 {
		t.Fatalf("expected server-side mcpServers snapshot to remain intact")
	}
}
