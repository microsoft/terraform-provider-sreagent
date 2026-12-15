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
	"sync/atomic"
	"testing"
	"time"
)

func TestCommonPromptsClient_ListGetCreateUpdateDelete(t *testing.T) {
	t.Parallel()

	var stored map[string]any
	var lastPutProps map[string]any
	var putCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/extendedAgent/commonprompts":
			w.Header().Set("Content-Type", "application/json")
			items := make([]any, 0, 1)
			if stored != nil {
				items = append(items, stored)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"value": items})
		case r.URL.Path == "/api/v2/extendedAgent/commonprompts/html404":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>SPA fallback</body></html>"))
		case r.URL.Path == "/api/v2/extendedAgent/commonprompts/empty":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(" \n "))
		case r.URL.Path == "/api/v2/extendedAgent/commonprompts/example-common-prompt":
			switch r.Method {
			case http.MethodGet:
				if stored == nil {
					w.Header().Set("Content-Type", "application/problem+json")
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
					return
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(stored)
			case http.MethodPut:
				putCalls.Add(1)
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				if props, ok := body["properties"].(map[string]any); ok {
					lastPutProps = props
				}
				stored = body
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusAccepted)
				_ = json.NewEncoder(w).Encode(stored)
			case http.MethodDelete:
				if stored == nil {
					w.Header().Set("Content-Type", "application/problem+json")
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
					return
				}
				stored = nil
				w.WriteHeader(http.StatusAccepted)
			default:
				http.NotFound(w, r)
			}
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

	if _, err := c.GetCommonPrompt(context.Background(), "html404"); !errors.Is(err, ErrRouteUnavailable) || IsNotFound(err) {
		t.Fatalf("GetCommonPrompt(html404) err = %v, want ErrRouteUnavailable", err)
	}
	if _, err := c.GetCommonPrompt(context.Background(), "empty"); err == nil || !strings.Contains(err.Error(), "empty response body") {
		t.Fatalf("GetCommonPrompt(empty) err = %v, want empty response body error", err)
	}

	created, err := c.CreateCommonPrompt(context.Background(), "example-common-prompt", CommonPromptProperties{
		Prompt: "Always cite the runbook section and Azure resource ID.",
	})
	if err != nil {
		t.Fatalf("CreateCommonPrompt() error: %v", err)
	}
	if created.Type != "CommonPrompt" || created.Name != "example-common-prompt" || created.Properties.Prompt != "Always cite the runbook section and Azure resource ID." {
		t.Fatalf("unexpected created envelope: %+v", created)
	}

	beforePuts := putCalls.Load()
	if _, err := c.CreateCommonPrompt(context.Background(), "example-common-prompt", CommonPromptProperties{Prompt: "Duplicate"}); !IsAlreadyExists(err) {
		t.Fatalf("duplicate CreateCommonPrompt() err = %v, want ErrAlreadyExists", err)
	}
	if putCalls.Load() != beforePuts {
		t.Fatalf("duplicate CreateCommonPrompt() issued PUT despite existing object")
	}

	stored["properties"].(map[string]any)["unmodeledServerKey"] = "keep-me"
	stored["properties"].(map[string]any)["sourcePluginInstallation"] = "strip-me"

	if _, err := c.UpdateCommonPrompt(context.Background(), "example-common-prompt", CommonPromptProperties{
		Prompt: "Updated reusable prompt snippet.",
	}); err != nil {
		t.Fatalf("UpdateCommonPrompt() error: %v", err)
	}
	if got := lastPutProps["prompt"]; got != "Updated reusable prompt snippet." {
		t.Fatalf("UpdateCommonPrompt() prompt = %v, want updated value", got)
	}
	if _, ok := lastPutProps["unmodeledServerKey"]; !ok {
		t.Fatalf("UpdateCommonPrompt() dropped unmodeled server key: %v", lastPutProps)
	}
	if _, leaked := lastPutProps["sourcePluginInstallation"]; leaked {
		t.Fatalf("UpdateCommonPrompt() leaked ownership metadata into PUT payload")
	}

	items, err := c.ListCommonPrompts(context.Background())
	if err != nil || len(items) != 1 {
		t.Fatalf("ListCommonPrompts() = (%+v, %v), want 1 item", items, err)
	}

	if err := c.DeleteCommonPrompt(context.Background(), "example-common-prompt"); err != nil {
		t.Fatalf("first DeleteCommonPrompt() error: %v", err)
	}
	if err := c.DeleteCommonPrompt(context.Background(), "example-common-prompt"); err != nil {
		t.Fatalf("second DeleteCommonPrompt() should be idempotent, got: %v", err)
	}
}
