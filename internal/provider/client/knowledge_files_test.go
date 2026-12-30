// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestKnowledgeFilesClient_ListGetCreateUpdateDelete(t *testing.T) {
	t.Parallel()

	var mu sync.Mutex
	items := map[string]map[string]any{
		"mcp-server": {
			"name": "mcp-server",
			"type": "AgentConnector",
			"properties": map[string]any{
				"dataConnectorType": "Mcp",
				"dataSource":        "https://mcp.contoso.com",
			},
		},
	}
	var lastPutProps map[string]any
	var putCalls, deleteCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		const prefix = "/api/v2/extendedAgent/connectors"
		switch {
		case r.Method == http.MethodGet && r.URL.Path == prefix:
			w.Header().Set("Content-Type", "application/json")
			list := make([]any, 0, len(items))
			for _, item := range items {
				list = append(list, item)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"value": list})
		case r.URL.Path == prefix+"/html404":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>SPA fallback</body></html>"))
		case r.URL.Path == prefix+"/empty":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(" \n "))
		case strings.HasPrefix(r.URL.Path, prefix+"/"):
			name := strings.TrimPrefix(r.URL.Path, prefix+"/")
			switch r.Method {
			case http.MethodGet:
				item, ok := items[name]
				if !ok {
					w.Header().Set("Content-Type", "application/problem+json")
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(item)
			case http.MethodPut:
				putCalls.Add(1)
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				lastPutProps, _ = body["properties"].(map[string]any)
				items[name] = body
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(body)
			case http.MethodDelete:
				deleteCalls.Add(1)
				if _, ok := items[name]; !ok {
					http.Error(w, `{"title":"Not Found","status":404}`, http.StatusNotFound)
					return
				}
				delete(items, name)
				w.WriteHeader(http.StatusNoContent)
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
	ctx := context.Background()

	if _, err := c.GetKnowledgeFile(ctx, "html404"); !errors.Is(err, ErrRouteUnavailable) || IsNotFound(err) {
		t.Fatalf("GetKnowledgeFile(html404) err = %v, want ErrRouteUnavailable", err)
	}
	if _, err := c.GetKnowledgeFile(ctx, "empty"); err == nil || !strings.Contains(err.Error(), "empty response body") {
		t.Fatalf("GetKnowledgeFile(empty) err = %v, want empty response body error", err)
	}
	if _, err := c.GetKnowledgeFile(ctx, "mcp-server"); !IsKnowledgeFileTypeMismatch(err) {
		t.Fatalf("GetKnowledgeFile(mcp-server) err = %v, want ErrKnowledgeFileTypeMismatch", err)
	}

	created, err := c.CreateKnowledgeFile(ctx, "runbook.md", KnowledgeFileProperties{
		ExtendedProperties: KnowledgeFileExtendedProperties{
			FileName:    "runbook.md",
			DisplayName: "runbook.md",
			ContentType: "text/markdown",
			FileContent: "IyBSdW5ib29rCg==",
		},
	})
	if err != nil {
		t.Fatalf("CreateKnowledgeFile() error: %v", err)
	}
	if created.Type != "KnowledgeItem" || created.Properties.DataConnectorType != KnowledgeFileConnectorType {
		t.Fatalf("unexpected created envelope: %+v", created)
	}
	if _, hasDataSource := lastPutProps["dataSource"]; hasDataSource {
		t.Fatalf("CreateKnowledgeFile() sent dataSource, which az sre omits for knowledge files: %v", lastPutProps)
	}

	beforePuts := putCalls.Load()
	if _, err := c.CreateKnowledgeFile(ctx, "mcp-server", KnowledgeFileProperties{}); !IsAlreadyExists(err) {
		t.Fatalf("CreateKnowledgeFile(existing non-knowledge name) err = %v, want ErrAlreadyExists", err)
	}
	if _, err := c.UpdateKnowledgeFile(ctx, "mcp-server", KnowledgeFileProperties{}); !IsKnowledgeFileTypeMismatch(err) {
		t.Fatalf("UpdateKnowledgeFile(mcp-server) err = %v, want ErrKnowledgeFileTypeMismatch", err)
	}
	if putCalls.Load() != beforePuts {
		t.Fatalf("duplicate create or cross-type update issued a PUT")
	}

	mu.Lock()
	props := items["runbook.md"]["properties"].(map[string]any)
	props["source"] = "Agent"
	props["sourcePluginInstallation"] = "strip-me"
	mu.Unlock()

	if _, err := c.UpdateKnowledgeFile(ctx, "runbook.md", KnowledgeFileProperties{
		ExtendedProperties: KnowledgeFileExtendedProperties{FileName: "runbook.md", FileContent: "IyBWMgo="},
	}); err != nil {
		t.Fatalf("UpdateKnowledgeFile() error: %v", err)
	}
	if lastPutProps["source"] != "Agent" {
		t.Fatalf("UpdateKnowledgeFile() dropped unmodeled server key: %v", lastPutProps)
	}
	if _, leaked := lastPutProps["sourcePluginInstallation"]; leaked {
		t.Fatalf("UpdateKnowledgeFile() leaked ownership metadata into PUT payload")
	}

	listed, err := c.ListKnowledgeFiles(ctx)
	if err != nil || len(listed) != 1 || listed[0].Name != "runbook.md" {
		t.Fatalf("ListKnowledgeFiles() = (%+v, %v), want only runbook.md", listed, err)
	}

	if err := c.DeleteKnowledgeFile(ctx, "mcp-server"); !IsKnowledgeFileTypeMismatch(err) {
		t.Fatalf("DeleteKnowledgeFile(mcp-server) err = %v, want ErrKnowledgeFileTypeMismatch", err)
	}
	if deleteCalls.Load() != 0 {
		t.Fatalf("DeleteKnowledgeFile(mcp-server) issued %d DELETE calls, want 0", deleteCalls.Load())
	}
	// An external owner can take over between planning a replacement and applying it.
	mu.Lock()
	current := items["runbook.md"]["properties"].(map[string]any)
	current["workspacePath"] = "runbooks/runbook.md"
	mu.Unlock()
	if err := c.DeleteKnowledgeFile(ctx, "runbook.md"); err == nil || !strings.Contains(err.Error(), "externally managed") || deleteCalls.Load() != 0 {
		t.Fatalf("expected ownership check to prevent DELETE, got err=%v, deletes=%d", err, deleteCalls.Load())
	}
	mu.Lock()
	delete(current, "workspacePath")
	mu.Unlock()
	if err := c.DeleteKnowledgeFile(ctx, "runbook.md"); err != nil {
		t.Fatalf("first DeleteKnowledgeFile() error: %v", err)
	}
	if err := c.DeleteKnowledgeFile(ctx, "runbook.md"); err != nil {
		t.Fatalf("second DeleteKnowledgeFile() should be idempotent, got: %v", err)
	}
}
