// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestBuiltinToolDefaultsRejectsIncompleteInventory(t *testing.T) {
	t.Parallel()

	for name, body := range map[string]string{
		"no tools": `{"properties":{}}`,
		"no name":  `{"properties":{"tools":[{"defaultMode":"enabled"}]}}`,
		"no mode":  `{"properties":{"tools":[{"name":"SearchIncidents"}]}}`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(body))
			}))
			t.Cleanup(srv.Close)
			if _, err := mustTestClient(t, srv.URL).BuiltinToolDefaults(context.Background()); err == nil {
				t.Fatal("expected incomplete inventory to fail instead of guessing a default")
			}
		})
	}
}

func TestAgentSettingsClient_GetEmptyHTML404AndOwnership(t *testing.T) {
	t.Parallel()

	t.Run("empty 200 body rejected", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != agentSettingsPath {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("  \n "))
		}))
		t.Cleanup(srv.Close)

		c := mustTestClient(t, srv.URL)
		if _, err := c.GetAgentSettings(context.Background()); err == nil || !strings.Contains(err.Error(), "empty response body") {
			t.Fatalf("GetAgentSettings() err = %v, want empty response body error", err)
		}
	})

	t.Run("HTML 200 and HTML 404 return ErrRouteUnavailable", func(t *testing.T) {
		t.Parallel()
		for _, code := range []int{http.StatusOK, http.StatusNotFound} {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "text/html; charset=utf-8")
				w.WriteHeader(code)
				_, _ = w.Write([]byte("<!DOCTYPE html><html><body>SPA</body></html>"))
			}))
			t.Cleanup(srv.Close)

			c := mustTestClient(t, srv.URL)
			_, err := c.GetAgentSettings(context.Background())
			if !errors.Is(err, ErrRouteUnavailable) || IsNotFound(err) {
				t.Fatalf("status %d: GetAgentSettings() err = %v, want ErrRouteUnavailable (and not IsNotFound)", code, err)
			}
		}
	})

	t.Run("JSON 404 returns ErrNotFound", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
		}))
		t.Cleanup(srv.Close)

		c := mustTestClient(t, srv.URL)
		if _, err := c.GetAgentSettings(context.Background()); !IsNotFound(err) || !errors.Is(err, ErrNotFound) {
			t.Fatalf("GetAgentSettings() err = %v, want ErrNotFound", err)
		}
	})

	t.Run("decodes full payload and ownership markers", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != agentSettingsPath {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"name": "default",
				"type": "GlobalSettings",
				"properties": {
					"customInstructions": "Always cite runbook sections.",
					"toolPermissions": {"allow": ["kusto-query"], "ask": [], "deny": ["run-shell"]},
					"toolStatuses": [{"name": "MitigateIncident", "enabled": true}],
					"skillStatuses": [{"name": "servicenow_incident_management", "enabled": false}],
					"approvalExpirationSetting": {"enabled": true, "approvalExpirationInMinutes": 45},
					"sourcePluginInstallation": "contoso/plugin@1.0.0"
				}
			}`))
		}))
		t.Cleanup(srv.Close)

		c := mustTestClient(t, srv.URL)
		env, err := c.GetAgentSettings(context.Background())
		if err != nil {
			t.Fatalf("GetAgentSettings() error: %v", err)
		}
		if env.Name != "default" || env.Properties.CustomInstructions != "Always cite runbook sections." {
			t.Fatalf("unexpected envelope: %+v", env)
		}
		if env.Properties.ToolPermissions == nil || len(env.Properties.ToolPermissions.Allow) != 1 || len(env.Properties.ToolPermissions.Deny) != 1 {
			t.Fatalf("unexpected toolPermissions: %+v", env.Properties.ToolPermissions)
		}
		if env.Properties.ApprovalExpirationSetting == nil || !env.Properties.ApprovalExpirationSetting.Enabled || env.Properties.ApprovalExpirationSetting.ApprovalExpirationInMinutes == nil || *env.Properties.ApprovalExpirationSetting.ApprovalExpirationInMinutes != 45 {
			t.Fatalf("unexpected approvalExpirationSetting: %+v", env.Properties.ApprovalExpirationSetting)
		}
		if env.Properties.SourcePluginInstallation != "contoso/plugin@1.0.0" {
			t.Fatalf("SourcePluginInstallation = %q, want contoso/plugin@1.0.0", env.Properties.SourcePluginInstallation)
		}
	})
}

func TestAgentSettingsClient_UpdateRMWPreservesUnmodeledAndSeededStatuses(t *testing.T) {
	t.Parallel()

	var capturedRaw map[string]json.RawMessage
	var capturedProps map[string]json.RawMessage

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != agentSettingsPath {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write([]byte(`{
				"name": "default",
				"type": "GlobalSettings",
				"properties": {
					"customInstructions": "old",
					"toolPermissions": {"allow": [], "ask": [], "deny": []},
					"toolStatuses": [
						{"name": "MitigateIncident", "enabled": true},
						{"name": "ResolveIncident", "enabled": true}
					],
					"skillStatuses": [
						{"name": "servicenow_incident_management", "enabled": true}
					],
					"approvalExpirationSetting": {"enabled": false, "approvalExpirationInMinutes": null},
					"portalExtraSetting": {"mode": "strict"},
					"sourcePluginInstallation": "should-not-be-copied",
					"createdAt": "2026-01-01T00:00:00Z"
				}
			}`))
		case http.MethodPut:
			body := &bytes.Buffer{}
			_, _ = body.ReadFrom(r.Body)
			if err := json.Unmarshal(body.Bytes(), &capturedRaw); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if err := json.Unmarshal(capturedRaw["properties"], &capturedProps); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			_, _ = w.Write(body.Bytes())
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)

	c := mustTestClient(t, srv.URL)
	mins := int64(30)
	updated, err := c.UpdateAgentSettings(context.Background(), AgentSettingsUpdate{
		CustomInstructions: "New instructions.",
		ToolPermissions: ToolPermissions{
			Allow: []string{"kusto-query"},
			// Ask and Deny deliberately nil to verify normalization to [].
		},
		ApprovalExpirationSetting: ApprovalExpirationSetting{
			Enabled:                     true,
			ApprovalExpirationInMinutes: &mins,
		},
		ToolStatusOverrides: map[string]bool{
			"mitigateincident": false,
			"CustomTool":       true,
		},
		SkillStatusOverrides: map[string]bool{
			"custom-skill": false,
		},
	})
	if err != nil {
		t.Fatalf("UpdateAgentSettings() error: %v", err)
	}

	// Verify toolPermissions has all three arrays explicitly present (never null or omitted).
	var tpMap map[string]json.RawMessage
	if err := json.Unmarshal(capturedProps["toolPermissions"], &tpMap); err != nil {
		t.Fatalf("decoding captured toolPermissions: %v", err)
	}
	for _, key := range []string{"allow", "ask", "deny"} {
		val, ok := tpMap[key]
		if !ok {
			t.Fatalf("toolPermissions missing required key %q", key)
		}
		if bytes.Equal(bytes.TrimSpace(val), []byte("null")) {
			t.Fatalf("toolPermissions.%s must be [] not null", key)
		}
	}
	if string(bytes.TrimSpace(tpMap["ask"])) != "[]" || string(bytes.TrimSpace(tpMap["deny"])) != "[]" {
		t.Fatalf("expected empty arrays for ask and deny, got ask=%s deny=%s", tpMap["ask"], tpMap["deny"])
	}

	// Verify unmodeled property preserved and ownership/read-only metadata excluded.
	if _, ok := capturedProps["portalExtraSetting"]; !ok {
		t.Fatal("expected unmodeled portalExtraSetting to be preserved on PUT")
	}
	if _, ok := capturedProps["sourcePluginInstallation"]; ok {
		t.Fatal("ownership marker sourcePluginInstallation must not be copied forward on PUT")
	}
	if _, ok := capturedProps["createdAt"]; ok {
		t.Fatal("read-only createdAt must not be copied forward on PUT")
	}

	// Verify server-seeded toolStatuses and skillStatuses preserved alongside overrides.
	if len(updated.Properties.ToolStatuses) != 3 {
		t.Fatalf("ToolStatuses len = %d (%+v), want 3", len(updated.Properties.ToolStatuses), updated.Properties.ToolStatuses)
	}
	if updated.Properties.ToolStatuses[0] != (StatusEntry{Name: "MitigateIncident", Enabled: false}) {
		t.Fatalf("ToolStatuses[0] = %+v, want MitigateIncident=false", updated.Properties.ToolStatuses[0])
	}
	if updated.Properties.ToolStatuses[1] != (StatusEntry{Name: "ResolveIncident", Enabled: true}) {
		t.Fatalf("ToolStatuses[1] = %+v, want server-seeded ResolveIncident=true preserved", updated.Properties.ToolStatuses[1])
	}
	if updated.Properties.ToolStatuses[2] != (StatusEntry{Name: "CustomTool", Enabled: true}) {
		t.Fatalf("ToolStatuses[2] = %+v, want CustomTool=true appended", updated.Properties.ToolStatuses[2])
	}

	if len(updated.Properties.SkillStatuses) != 2 {
		t.Fatalf("SkillStatuses len = %d (%+v), want 2", len(updated.Properties.SkillStatuses), updated.Properties.SkillStatuses)
	}
	if updated.Properties.SkillStatuses[0] != (StatusEntry{Name: "servicenow_incident_management", Enabled: true}) {
		t.Fatalf("SkillStatuses[0] = %+v, want server-seeded skill preserved", updated.Properties.SkillStatuses[0])
	}
	if updated.Properties.SkillStatuses[1] != (StatusEntry{Name: "custom-skill", Enabled: false}) {
		t.Fatalf("SkillStatuses[1] = %+v, want custom-skill=false appended", updated.Properties.SkillStatuses[1])
	}
}

func TestAgentSettingsClient_UpdateAbortsOn404AndHTMLAndHandlesEmptyPut(t *testing.T) {
	t.Parallel()

	t.Run("JSON 404 on pre-PUT GET aborts without PUT", func(t *testing.T) {
		t.Parallel()
		var putCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.Method {
			case http.MethodGet:
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"status":404}`))
			case http.MethodPut:
				putCalls.Add(1)
				w.WriteHeader(http.StatusOK)
			}
		}))
		t.Cleanup(srv.Close)

		c := mustTestClient(t, srv.URL)
		_, err := c.UpdateAgentSettings(context.Background(), AgentSettingsUpdate{
			CustomInstructions: "Should not overwrite on 404.",
		})
		if !IsNotFound(err) || !errors.Is(err, ErrNotFound) {
			t.Fatalf("UpdateAgentSettings() err = %v, want ErrNotFound", err)
		}
		if putCalls.Load() != 0 {
			t.Fatalf("PUT calls = %d, want 0 when pre-PUT GET returns 404", putCalls.Load())
		}
	})

	t.Run("empty 200 PUT body falls back to sent payload", func(t *testing.T) {
		t.Parallel()
		var putCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.Method {
			case http.MethodGet:
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"name":"default","type":"GlobalSettings","properties":{"customInstructions":"","toolStatuses":[],"skillStatuses":[]}}`))
			case http.MethodPut:
				putCalls.Add(1)
				w.WriteHeader(http.StatusOK)
			}
		}))
		t.Cleanup(srv.Close)

		c := mustTestClient(t, srv.URL)
		got, err := c.UpdateAgentSettings(context.Background(), AgentSettingsUpdate{
			CustomInstructions: "Fresh agent.",
		})
		if err != nil {
			t.Fatalf("UpdateAgentSettings() error: %v", err)
		}
		if putCalls.Load() != 1 {
			t.Fatalf("PUT calls = %d, want 1", putCalls.Load())
		}
		if got.Name != "default" || got.Properties.CustomInstructions != "Fresh agent." {
			t.Fatalf("unexpected fallback envelope: %+v", got)
		}
	})

	t.Run("HTML on pre-PUT GET aborts without PUT", func(t *testing.T) {
		t.Parallel()
		var putCalls atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method == http.MethodPut {
				putCalls.Add(1)
			}
			w.Header().Set("Content-Type", "text/html")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<!DOCTYPE html><html></html>"))
		}))
		t.Cleanup(srv.Close)

		c := mustTestClient(t, srv.URL)
		_, err := c.UpdateAgentSettings(context.Background(), AgentSettingsUpdate{CustomInstructions: "test"})
		if !errors.Is(err, ErrRouteUnavailable) {
			t.Fatalf("UpdateAgentSettings() err = %v, want ErrRouteUnavailable", err)
		}
		if putCalls.Load() != 0 {
			t.Fatalf("PUT calls = %d, want 0 when pre-PUT GET returns HTML", putCalls.Load())
		}
	})
}

func TestAgentSettingsClient_RawSnapshotRoundTrip(t *testing.T) {
	t.Parallel()

	initial := `{"name":"default","type":"GlobalSettings","tags":null,"properties":{"customInstructions":""}}`
	stored := []byte(initial)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			_, _ = w.Write(stored)
		case http.MethodPut:
			buf := &bytes.Buffer{}
			_, _ = buf.ReadFrom(r.Body)
			var check map[string]json.RawMessage
			if err := json.Unmarshal(buf.Bytes(), &check); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if _, hasTags := check["tags"]; hasTags {
				http.Error(w, "Expected a GlobalSettings envelope named 'default' with properties and no tags.", http.StatusBadRequest)
				return
			}
			// Simulate server re-attaching "tags":null on GET.
			var env struct {
				Name       string          `json:"name"`
				Type       string          `json:"type"`
				Tags       any             `json:"tags"`
				Properties json.RawMessage `json:"properties"`
			}
			_ = json.Unmarshal(buf.Bytes(), &env)
			env.Tags = nil
			stored, _ = json.Marshal(env)
			_, _ = w.Write(stored)
		}
	}))
	t.Cleanup(srv.Close)

	c := mustTestClient(t, srv.URL)
	raw, err := c.GetAgentSettingsRaw(context.Background())
	if err != nil {
		t.Fatalf("GetAgentSettingsRaw() error: %v", err)
	}
	if string(raw) != initial {
		t.Fatalf("raw = %s, want %s", raw, initial)
	}

	modified := json.RawMessage(`{"name":"default","type":"GlobalSettings","properties":{"customInstructions":"changed"}}`)
	if err := c.PutAgentSettingsRaw(context.Background(), modified); err != nil {
		t.Fatalf("PutAgentSettingsRaw(modified) error: %v", err)
	}
	if err := c.PutAgentSettingsRaw(context.Background(), raw); err != nil {
		t.Fatalf("PutAgentSettingsRaw(restore) error: %v", err)
	}
	after, err := c.GetAgentSettingsRaw(context.Background())
	if err != nil {
		t.Fatalf("GetAgentSettingsRaw(after) error: %v", err)
	}
	if !bytes.Equal(raw, after) {
		t.Fatalf("restored raw mismatch:\n got: %s\nwant: %s", after, raw)
	}
}

func TestAgentSettingsClient_ScopedToolSettingsAndInventory(t *testing.T) {
	t.Parallel()

	var patchBody string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/extendedAgent/toolSettings/mcp":
			_, _ = w.Write([]byte(`{"properties":{"overrides":[{"name":"learn_docs_search","enablement":"enabled"},{"name":"perm_only","permission":"allow"},{"name":"learn_fetch","enablement":"disabled"}]}}`))
		case r.Method == http.MethodPatch && r.URL.Path == "/api/v2/extendedAgent/toolSettings/mcp":
			buf := &bytes.Buffer{}
			_, _ = buf.ReadFrom(r.Body)
			patchBody = buf.String()
			_, _ = w.Write([]byte(`{"properties":{"overrides":[{"name":"learn_docs_search","enablement":"enabled"},{"name":"learn_fetch","enablement":"disabled"}]}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/extendedAgent/toolInventories/custom":
			_, _ = w.Write([]byte(`{"properties":{"tools":[{"name":"CheckHealth","defaultMode":"disabled"},{"name":"AlwaysOn","defaultMode":"always"}]}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	c := mustTestClient(t, srv.URL)

	got, err := c.GetToolSettingsOverrides(context.Background(), ToolSettingsScopeMCP)
	if err != nil {
		t.Fatalf("GetToolSettingsOverrides(mcp) error: %v", err)
	}
	if len(got) != 2 || got[0] != (StatusEntry{Name: "learn_docs_search", Enabled: true}) || got[1] != (StatusEntry{Name: "learn_fetch", Enabled: false}) {
		t.Fatalf("GetToolSettingsOverrides(mcp) = %+v, want only explicit enablement entries", got)
	}

	patched, err := c.PatchToolSettingsEnablement(context.Background(), ToolSettingsScopeMCP, map[string]bool{
		"learn_fetch":       false,
		"learn_docs_search": true,
	})
	if err != nil {
		t.Fatalf("PatchToolSettingsEnablement(mcp) error: %v", err)
	}
	if len(patched) != 2 {
		t.Fatalf("PatchToolSettingsEnablement(mcp) = %+v, want 2 entries", patched)
	}
	wantBody := `{"properties":{"overrides":[{"name":"learn_docs_search","enablement":"enabled"},{"name":"learn_fetch","enablement":"disabled"}]}}`
	if strings.TrimSpace(patchBody) != wantBody {
		t.Fatalf("PATCH body = %s, want %s", patchBody, wantBody)
	}

	defaults, err := c.ToolInventoryDefaults(context.Background(), ToolSettingsScopeCustom)
	if err != nil {
		t.Fatalf("ToolInventoryDefaults(custom) error: %v", err)
	}
	if defaults["checkhealth"] != false || defaults["alwayson"] != true {
		t.Fatalf("ToolInventoryDefaults(custom) = %+v, want checkhealth=false, alwayson=true", defaults)
	}

	if _, err := c.GetToolSettingsOverrides(context.Background(), "invalid"); err == nil {
		t.Fatal("expected error for invalid tool settings scope")
	}
}

func mustTestClient(t *testing.T, endpoint string) *Client {
	t.Helper()
	c, err := New(Options{
		Endpoint:      endpoint,
		TokenScope:    "https://azuresre.dev/.default",
		RetryBackoffs: []time.Duration{time.Millisecond},
		Credential:    &staticCredential{token: "t"},
	})
	if err != nil {
		t.Fatalf("New() error: %v", err)
	}
	return c
}
