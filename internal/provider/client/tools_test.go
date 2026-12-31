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

func TestToolsClient_TypeHelpers(t *testing.T) {
	t.Parallel()

	if !IsLinkToolType("LinkTool") {
		t.Fatal("IsLinkToolType(LinkTool) = false, want true")
	}
	if IsLinkToolType("PythonFunctionTool") {
		t.Fatal("IsLinkToolType(PythonFunctionTool) = true, want false")
	}
	if !IsPythonToolType("PythonFunctionTool") {
		t.Fatal("IsPythonToolType(PythonFunctionTool) = false, want true")
	}
	if !IsPythonToolType("PythonTool") {
		t.Fatal("IsPythonToolType(PythonTool) = false, want true")
	}
	if IsPythonToolType("LinkTool") {
		t.Fatal("IsPythonToolType(LinkTool) = true, want false")
	}
	if !IsKustoToolType("KustoTool") {
		t.Fatal("IsKustoToolType(KustoTool) = false, want true")
	}
	if IsKustoToolType("LinkTool") {
		t.Fatal("IsKustoToolType(LinkTool) = true, want false")
	}
}

func TestToolsClient_ListEnvelopeFormatsAndUnknownRejected(t *testing.T) {
	t.Parallel()

	sample := []ToolEnvelope{
		{
			Name: "runbook-link",
			Type: "ExtendedAgentTool",
			Properties: ToolProperties{
				Type:        ToolTypeLink,
				Description: stringPtr("Open service runbook."),
				Template:    stringPtr("https://docs.contoso.com/runbooks/{service}"),
				ToolMode:    stringPtr("Auto"),
				Parameters: []ToolParameter{
					{Name: "service", Type: stringPtr("string"), Description: stringPtr("Service name"), Required: true},
				},
			},
		},
		{
			Name: "calc-error-rate",
			Type: "ExtendedAgentTool",
			Properties: ToolProperties{
				Type:           ToolTypePythonFunction,
				Description:    stringPtr("Calculate error percentage."),
				FunctionCode:   stringPtr("def main(): return 0"),
				TimeoutSeconds: int64Ptr(120),
				AuthEnabled:    boolPtr(false),
				ToolMode:       stringPtr("Manual"),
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
				if r.Method != http.MethodGet || r.URL.Path != "/api/v2/extendedAgent/tools" || r.URL.RawQuery != "" {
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

			got, err := c.ListTools(context.Background())
			if err != nil {
				t.Fatalf("ListTools() error: %v", err)
			}
			if len(got) != 2 || got[0].Name != "runbook-link" || got[1].Name != "calc-error-rate" {
				t.Fatalf("ListTools() = %+v, want 2 tools", got)
			}
		})
	}

	t.Run("unknown object envelope rejected", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"items": []}`))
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

		if _, err := c.ListTools(context.Background()); err == nil || !strings.Contains(err.Error(), `neither "value" nor "values"`) {
			t.Fatalf("ListTools() err = %v, want missing value/values error", err)
		}
	})
}

func TestToolsClient_ListNextLinkPaginationAndGuards(t *testing.T) {
	t.Parallel()

	t.Run("multi-page nextLink", func(t *testing.T) {
		t.Parallel()
		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Query().Get("page") {
			case "":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value":    []ToolEnvelope{{Name: "tool-1", Properties: ToolProperties{Type: ToolTypeLink}}},
					"nextLink": "/api/v2/extendedAgent/tools?page=2",
				})
			case "2":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value":    []ToolEnvelope{{Name: "tool-2", Properties: ToolProperties{Type: ToolTypePythonFunction}}},
					"nextLink": srv.URL + "/api/v2/extendedAgent/tools?page=3",
				})
			case "3":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value": []ToolEnvelope{{Name: "tool-3", Properties: ToolProperties{Type: ToolTypeLink}}},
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

		got, err := c.ListTools(context.Background())
		if err != nil {
			t.Fatalf("ListTools() error: %v", err)
		}
		if len(got) != 3 || got[0].Name != "tool-1" || got[1].Name != "tool-2" || got[2].Name != "tool-3" {
			t.Fatalf("ListTools() = %+v, want 3 tools across 3 pages", got)
		}
	})

	t.Run("pagination loop rejected", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value":    []ToolEnvelope{{Name: "loop"}},
				"nextLink": "/api/v2/extendedAgent/tools",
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

		_, err = c.ListTools(context.Background())
		if err == nil || !strings.Contains(err.Error(), "loop") {
			t.Fatalf("ListTools() err = %v, want pagination loop error", err)
		}
	})

	t.Run("page limit rejected", func(t *testing.T) {
		t.Parallel()
		var page atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			n := page.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value":    []ToolEnvelope{{Name: fmt.Sprintf("tool-%d", n)}},
				"nextLink": fmt.Sprintf("/api/v2/extendedAgent/tools?page=%d", n+1),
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

		_, err = c.ListTools(context.Background())
		if err == nil || !strings.Contains(err.Error(), "maximum page limit") {
			t.Fatalf("ListTools() err = %v, want maximum page limit error", err)
		}
	})
}

func TestToolsClient_GetEmptyBodyHTMLAndOwnership(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/extendedAgent/tools/empty":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(" \n\t "))
		case "/api/v2/extendedAgent/tools/html404":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>SPA fallback</body></html>"))
		case "/api/v2/extendedAgent/tools/plugin-tool":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"name": "plugin-tool",
				"type": "ExtendedAgentTool",
				"properties": {
					"type": "LinkTool",
					"template": "https://docs.contoso.com/help",
					"description": "Plugin-owned link tool.",
					"toolMode": "Auto",
					"sourcePluginInstallation": "contoso/sre-plugin@1.0.0",
					"workspacePath": "/workspace/tools/plugin-tool",
					"sourceCodeRepo": "https://github.com/contoso/sre-tools"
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

	if _, err := c.GetTool(context.Background(), "empty"); err == nil || !strings.Contains(err.Error(), "empty response body") {
		t.Fatalf("GetTool(empty) err = %v, want empty response body error", err)
	}

	if _, err := c.GetTool(context.Background(), "html404"); !errors.Is(err, ErrRouteUnavailable) || IsNotFound(err) {
		t.Fatalf("GetTool(html404) err = %v, want ErrRouteUnavailable (and not IsNotFound)", err)
	}

	if _, err := c.GetTool(context.Background(), "missing"); !IsNotFound(err) || !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetTool(missing) err = %v, want ErrNotFound", err)
	}

	env, err := c.GetTool(context.Background(), "plugin-tool")
	if err != nil {
		t.Fatalf("GetTool(plugin-tool) error: %v", err)
	}
	if env.Properties.SourcePluginInstallation != "contoso/sre-plugin@1.0.0" {
		t.Fatalf("SourcePluginInstallation = %q, want contoso/sre-plugin@1.0.0", env.Properties.SourcePluginInstallation)
	}
	if env.Properties.WorkspacePath != "/workspace/tools/plugin-tool" {
		t.Fatalf("WorkspacePath = %q, want /workspace/tools/plugin-tool", env.Properties.WorkspacePath)
	}
	if env.Properties.SourceCodeRepo != "https://github.com/contoso/sre-tools" {
		t.Fatalf("SourceCodeRepo = %q, want https://github.com/contoso/sre-tools", env.Properties.SourceCodeRepo)
	}
}

func TestToolsClient_CreatePreFlightAndUpdatePreservesUnmodeledKeys(t *testing.T) {
	t.Parallel()

	var putCalls atomic.Int32
	var lastRawPut map[string]any
	exists := true

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/extendedAgent/tools/py-tool":
			if !exists {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"name": "py-tool",
				"type": "ExtendedAgentTool",
				"properties": {
					"type": "PythonFunctionTool",
					"functionCode": "def main(): return 'v1'",
					"timeoutSeconds": 120,
					"authEnabled": false,
					"toolMode": "Auto",
					"parameters": [
						{"name": "region", "type": "string", "value": "westus"},
						{"name": "removed", "type": "string", "value": "old"}
					],
					"connector": "portal-connector",
					"attributes": {"category": "diagnostics"},
					"sourcePluginInstallation": "should-not-copy",
					"createdAt": "2026-12-01T00:00:00Z",
					"updatedAt": "2026-12-02T00:00:00Z",
					"etag": "v1"
				}
			}`))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v2/extendedAgent/tools/py-tool":
			putCalls.Add(1)
			if err := json.NewDecoder(r.Body).Decode(&lastRawPut); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(lastRawPut)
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

	// CreateTool must detect existing tool on pre-flight GET and emit zero PUT calls.
	if _, err := c.CreateTool(context.Background(), "py-tool", ToolProperties{
		Type:         ToolTypePythonFunction,
		FunctionCode: stringPtr("def main(): return 'dup'"),
	}); !IsAlreadyExists(err) {
		t.Fatalf("CreateTool() err = %v, want ErrAlreadyExists", err)
	}
	if putCalls.Load() != 0 {
		t.Fatalf("CreateTool() made %d PUT calls when object already existed, want 0", putCalls.Load())
	}

	// UpdateTool must preserve unmodeled keys (connector, attributes) and strip ownership/metadata keys.
	updated, err := c.UpdateTool(context.Background(), "py-tool", ToolProperties{
		Type:           ToolTypePythonLegacy, // normalized to PythonFunctionTool on wire
		FunctionCode:   stringPtr("def main(): return 'v2'"),
		TimeoutSeconds: int64Ptr(60),
		AuthEnabled:    boolPtr(true),
		AuthScopes:     []string{"https://management.azure.com/.default"},
		ToolMode:       stringPtr("Manual"),
		Parameters:     []ToolParameter{{Name: "region", Type: stringPtr("int")}, {Name: "added", Type: stringPtr("string")}},
	})
	if err != nil {
		t.Fatalf("UpdateTool() error: %v", err)
	}
	if updated.Properties.Type != ToolTypePythonFunction {
		t.Fatalf("updated Type = %q, want %q", updated.Properties.Type, ToolTypePythonFunction)
	}

	props, ok := lastRawPut["properties"].(map[string]any)
	if !ok {
		t.Fatalf("PUT payload missing properties map: %+v", lastRawPut)
	}
	if props["connector"] != "portal-connector" {
		t.Fatalf("PUT properties.connector = %v, want portal-connector preserved", props["connector"])
	}
	params, _ := props["parameters"].([]any)
	if len(params) != 2 {
		t.Fatalf("PUT parameters = %+v, want region and added", props["parameters"])
	}
	region, _ := params[0].(map[string]any)
	if region["value"] != "westus" || region["type"] != "int" {
		t.Fatalf("PUT region parameter = %+v, want the new type and the existing value", region)
	}
	if added, _ := params[1].(map[string]any); added["value"] != nil {
		t.Fatalf("PUT added parameter = %+v, want no value", added)
	}
	if _, hasAttrs := props["attributes"]; !hasAttrs {
		t.Fatalf("PUT properties missing preserved unmodeled key 'attributes': %+v", props)
	}
	for _, excluded := range []string{"sourcePluginInstallation", "createdAt", "updatedAt", "etag"} {
		if _, found := props[excluded]; found {
			t.Errorf("PUT properties unexpectedly copied excluded key %q: %+v", excluded, props)
		}
	}
}

func TestToolsClient_CRUDAndIdempotentDelete(t *testing.T) {
	t.Parallel()

	var putPayload ToolEnvelope
	var deleteCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/api/v2/extendedAgent/tools/runbook-link":
			if err := json.NewDecoder(r.Body).Decode(&putPayload); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(putPayload)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/extendedAgent/tools/runbook-link":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(putPayload)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v2/extendedAgent/tools/runbook-link":
			n := deleteCalls.Add(1)
			switch n {
			case 1:
				w.WriteHeader(http.StatusAccepted)
			case 2:
				w.WriteHeader(http.StatusNoContent)
			default:
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
			}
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

	created, err := c.PutTool(context.Background(), "runbook-link", ToolProperties{
		Type:        ToolTypeLink,
		Description: stringPtr("Open runbook."),
		Template:    stringPtr("https://docs.contoso.com/runbooks/{service}"),
		ToolMode:    stringPtr("Auto"),
		Parameters: []ToolParameter{
			{Name: "service", Type: stringPtr("string"), Description: stringPtr("Service name"), Required: true},
		},
	})
	if err != nil {
		t.Fatalf("PutTool() error: %v", err)
	}
	if putPayload.Type != "ExtendedAgentTool" || putPayload.Name != "runbook-link" {
		t.Fatalf("unexpected PUT payload envelope: %+v", putPayload)
	}
	if created.Properties.Type != ToolTypeLink || created.Properties.Template == nil || *created.Properties.Template != "https://docs.contoso.com/runbooks/{service}" {
		t.Fatalf("unexpected created envelope: %+v", created)
	}

	fetched, err := c.GetTool(context.Background(), "runbook-link")
	if err != nil {
		t.Fatalf("GetTool() error: %v", err)
	}
	if len(fetched.Properties.Parameters) != 1 || fetched.Properties.Parameters[0].Name != "service" || !fetched.Properties.Parameters[0].Required {
		t.Fatalf("unexpected fetched parameters: %+v", fetched.Properties.Parameters)
	}

	for i := 1; i <= 3; i++ {
		if err := c.DeleteTool(context.Background(), "runbook-link"); err != nil {
			t.Fatalf("DeleteTool() attempt %d error: %v", i, err)
		}
	}
}

func TestToolsClient_UpdateRejectsCrossTypeOverwriteAndPreservesKustoUnmodeled(t *testing.T) {
	t.Parallel()

	var putCalls atomic.Int32
	var lastRawPut map[string]any

	stored := map[string]map[string]any{
		"existing-link": {
			"name": "existing-link",
			"type": "ExtendedAgentTool",
			"properties": map[string]any{
				"type":        ToolTypeLink,
				"description": "Original link tool",
				"template":    "https://docs.contoso.com/original",
				"toolMode":    "Auto",
			},
		},
		"existing-legacy-py": {
			"name": "existing-legacy-py",
			"type": "ExtendedAgentTool",
			"properties": map[string]any{
				"type":         ToolTypePythonLegacy,
				"functionCode": "def main(): return 'v1'",
				"connector":    "legacy-conn",
			},
		},
		"existing-kusto": {
			"name": "existing-kusto",
			"type": "ExtendedAgentTool",
			"properties": map[string]any{
				"type":                     ToolTypeKusto,
				"mode":                     "Function",
				"clusterHint":              "eastus2",
				"displayOptions":           map[string]any{"chart": "table"},
				"attributes":               map[string]any{"team": "sre"},
				"connector":                "old-kusto-conn",
				"clusterUri":               "https://old.kusto.windows.net",
				"database":                 "olddb",
				"query":                    "Events | take 1",
				"description":              "Old description",
				"toolMode":                 "Manual",
				"sourcePluginInstallation": "should-not-copy",
				"createdAt":                "2026-12-01T00:00:00Z",
				"etag":                     "v1",
			},
		},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const prefix = "/api/v2/extendedAgent/tools/"
		name := strings.TrimPrefix(r.URL.Path, prefix)
		switch r.Method {
		case http.MethodGet:
			rec, ok := stored[name]
			if !ok {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(rec)
		case http.MethodPut:
			putCalls.Add(1)
			if err := json.NewDecoder(r.Body).Decode(&lastRawPut); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			stored[name] = lastRawPut
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusAccepted)
			_ = json.NewEncoder(w).Encode(lastRawPut)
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

	// Updating a LinkTool with KustoTool properties must fail cleanly with zero PUT calls.
	_, err = c.UpdateTool(context.Background(), "existing-link", ToolProperties{
		Type:      ToolTypeKusto,
		Connector: stringPtr("kusto-conn"),
		Database:  stringPtr("telemetry"),
		Query:     stringPtr("Events | take 10"),
	})
	if !IsToolTypeMismatch(err) || !errors.Is(err, ErrToolTypeMismatch) {
		t.Fatalf("UpdateTool(LinkTool as KustoTool) err = %v, want ErrToolTypeMismatch", err)
	}
	if putCalls.Load() != 0 {
		t.Fatalf("expected 0 PUT calls on cross-type mismatch, got %d", putCalls.Load())
	}

	// Updating a KustoTool as LinkTool or PythonFunctionTool must also fail with zero PUT calls.
	for _, wrongType := range []string{ToolTypeLink, ToolTypePythonFunction} {
		_, err = c.UpdateTool(context.Background(), "existing-kusto", ToolProperties{Type: wrongType})
		if !IsToolTypeMismatch(err) {
			t.Fatalf("UpdateTool(KustoTool as %s) err = %v, want ErrToolTypeMismatch", wrongType, err)
		}
	}
	if putCalls.Load() != 0 {
		t.Fatalf("expected 0 PUT calls across all cross-type mismatches, got %d", putCalls.Load())
	}

	// Updating a legacy PythonTool as PythonFunctionTool succeeds and preserves unmodeled connector.
	pyUpdated, err := c.UpdateTool(context.Background(), "existing-legacy-py", ToolProperties{
		Type:         ToolTypePythonFunction,
		FunctionCode: stringPtr("def main(): return 'v2'"),
	})
	if err != nil {
		t.Fatalf("UpdateTool(legacy PythonTool -> PythonFunctionTool) error: %v", err)
	}
	if pyUpdated.Properties.Type != ToolTypePythonFunction {
		t.Fatalf("pyUpdated Type = %q, want %q", pyUpdated.Properties.Type, ToolTypePythonFunction)
	}
	pyProps, _ := lastRawPut["properties"].(map[string]any)
	if pyProps["connector"] != "legacy-conn" {
		t.Fatalf("expected Python update to preserve unmodeled connector, got %v", pyProps["connector"])
	}

	// Updating a KustoTool preserves unmodeled Kusto keys, clears omitted modeled keys (connector, clusterUri, description),
	// and strips ownership/read-only metadata.
	kustoUpdated, err := c.UpdateTool(context.Background(), "existing-kusto", ToolProperties{
		Type:     ToolTypeKusto,
		Database: stringPtr("newdb"),
		Query:    stringPtr("Events | take 25"),
		ToolMode: stringPtr("Auto"),
	})
	if err != nil {
		t.Fatalf("UpdateTool(KustoTool) error: %v", err)
	}
	if kustoUpdated.Properties.Database == nil || *kustoUpdated.Properties.Database != "newdb" {
		t.Fatalf("kustoUpdated Database = %v, want newdb", kustoUpdated.Properties.Database)
	}

	kustoProps, _ := lastRawPut["properties"].(map[string]any)
	if kustoProps["mode"] != "Function" || kustoProps["clusterHint"] != "eastus2" {
		t.Fatalf("expected unmodeled Kusto keys (mode, clusterHint) preserved, got %+v", kustoProps)
	}
	if _, ok := kustoProps["displayOptions"]; !ok {
		t.Fatalf("expected unmodeled displayOptions preserved, got %+v", kustoProps)
	}
	if _, ok := kustoProps["attributes"]; !ok {
		t.Fatalf("expected unmodeled attributes preserved, got %+v", kustoProps)
	}
	for _, cleared := range []string{"connector", "clusterUri", "description"} {
		if _, found := kustoProps[cleared]; found {
			t.Errorf("expected omitted modeled Kusto key %q to be cleared from PUT, got %+v", cleared, kustoProps)
		}
	}
	for _, excluded := range []string{"sourcePluginInstallation", "createdAt", "etag"} {
		if _, found := kustoProps[excluded]; found {
			t.Errorf("excluded key %q was copied into Kusto PUT: %+v", excluded, kustoProps)
		}
	}
}
