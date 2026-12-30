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

func int64Ptr(v int64) *int64 { return &v }

func TestHooksClient_ListEnvelopeFormats(t *testing.T) {
	t.Parallel()

	sample := []HookEnvelope{
		{
			Name: "post-tool-check",
			Type: "GlobalHook",
			Properties: HookProperties{
				EventType:      "PostToolUse",
				ActivationMode: "always",
				Description:    stringPtr("Flag risky shell commands."),
				Hook: HookDefinition{
					Type:     "prompt",
					Prompt:   stringPtr("Warn if the last tool call looks destructive."),
					Matcher:  stringPtr("RunInTerminal"),
					FailMode: stringPtr("Allow"),
					Timeout:  int64Ptr(30),
				},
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
				if r.Method != http.MethodGet || r.URL.Path != "/api/v2/extendedAgent/hooks" || r.URL.RawQuery != "" {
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

			got, err := c.ListHooks(context.Background())
			if err != nil {
				t.Fatalf("ListHooks() error: %v", err)
			}
			if len(got) != 1 || got[0].Name != "post-tool-check" || got[0].Properties.EventType != "PostToolUse" {
				t.Fatalf("ListHooks() = %+v, want single post-tool-check hook", got)
			}
		})
	}
}

func TestHooksClient_ListNextLinkPaginationAndGuards(t *testing.T) {
	t.Parallel()

	t.Run("multi-page nextLink", func(t *testing.T) {
		t.Parallel()
		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Query().Get("page") {
			case "":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value":    []HookEnvelope{{Name: "hook-1", Properties: HookProperties{EventType: "Stop"}}},
					"nextLink": "/api/v2/extendedAgent/hooks?page=2",
				})
			case "2":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value":    []HookEnvelope{{Name: "hook-2", Properties: HookProperties{EventType: "Start"}}},
					"nextLink": srv.URL + "/api/v2/extendedAgent/hooks?page=3",
				})
			case "3":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value": []HookEnvelope{{Name: "hook-3", Properties: HookProperties{EventType: "PostToolUse"}}},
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

		got, err := c.ListHooks(context.Background())
		if err != nil {
			t.Fatalf("ListHooks() error: %v", err)
		}
		if len(got) != 3 || got[0].Name != "hook-1" || got[1].Name != "hook-2" || got[2].Name != "hook-3" {
			t.Fatalf("ListHooks() = %+v, want 3 hooks across 3 pages", got)
		}
	})

	t.Run("pagination loop rejected", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value":    []HookEnvelope{{Name: "loop"}},
				"nextLink": "/api/v2/extendedAgent/hooks",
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

		_, err = c.ListHooks(context.Background())
		if err == nil || !strings.Contains(err.Error(), "loop") {
			t.Fatalf("ListHooks() err = %v, want pagination loop error", err)
		}
	})

	t.Run("page limit rejected", func(t *testing.T) {
		t.Parallel()
		var page atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			n := page.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value":    []HookEnvelope{{Name: fmt.Sprintf("hook-%d", n)}},
				"nextLink": fmt.Sprintf("/api/v2/extendedAgent/hooks?page=%d", n+1),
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

		_, err = c.ListHooks(context.Background())
		if err == nil || !strings.Contains(err.Error(), "maximum page limit") {
			t.Fatalf("ListHooks() err = %v, want maximum page limit error", err)
		}
	})
}

func TestHooksClient_GetHookEmptyBodyHTMLAndOwnership(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/extendedAgent/hooks/empty":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("  \n\t "))
		case "/api/v2/extendedAgent/hooks/html404":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>SPA fallback</body></html>"))
		case "/api/v2/extendedAgent/hooks/plugin-hook":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"name": "plugin-hook",
				"type": "GlobalHook",
				"properties": {
					"eventType": "Stop",
					"activationMode": "always",
					"hook": {
						"type": "prompt",
						"prompt": "Summarize findings.",
						"timeout": 30
					},
					"sourcePluginInstallation": "contoso/sre-plugin@1.0.0",
					"workspacePath": "/workspace/hooks/plugin-hook",
					"sourceCodeRepo": "https://github.com/contoso/sre-hooks"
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

	if _, err := c.GetHook(context.Background(), "empty"); err == nil || !strings.Contains(err.Error(), "empty response body") {
		t.Fatalf("GetHook(empty) err = %v, want empty response body error", err)
	}

	if _, err := c.GetHook(context.Background(), "html404"); !errors.Is(err, ErrRouteUnavailable) || IsNotFound(err) {
		t.Fatalf("GetHook(html404) err = %v, want ErrRouteUnavailable (and not IsNotFound)", err)
	}

	if _, err := c.GetHook(context.Background(), "missing"); !IsNotFound(err) || !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetHook(missing) err = %v, want ErrNotFound", err)
	}

	env, err := c.GetHook(context.Background(), "plugin-hook")
	if err != nil {
		t.Fatalf("GetHook(plugin-hook) error: %v", err)
	}
	if env.Properties.SourcePluginInstallation != "contoso/sre-plugin@1.0.0" {
		t.Fatalf("SourcePluginInstallation = %q, want contoso/sre-plugin@1.0.0", env.Properties.SourcePluginInstallation)
	}
	if env.Properties.WorkspacePath != "/workspace/hooks/plugin-hook" {
		t.Fatalf("WorkspacePath = %q, want /workspace/hooks/plugin-hook", env.Properties.WorkspacePath)
	}
	if env.Properties.SourceCodeRepo != "https://github.com/contoso/sre-hooks" {
		t.Fatalf("SourceCodeRepo = %q, want https://github.com/contoso/sre-hooks", env.Properties.SourceCodeRepo)
	}
}

func TestHooksClient_CRUDAndIdempotentDelete(t *testing.T) {
	t.Parallel()

	var putPayload HookEnvelope
	var deleteCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			t.Errorf("unexpected query params %q on data-plane hook route", r.URL.RawQuery)
		}
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/api/v2/extendedAgent/hooks/post-tool-check":
			if err := json.NewDecoder(r.Body).Decode(&putPayload); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(putPayload)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/extendedAgent/hooks/post-tool-check":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(putPayload)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v2/extendedAgent/hooks/post-tool-check":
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

	created, err := c.PutHook(context.Background(), "post-tool-check", HookProperties{
		EventType:      "PostToolUse",
		ActivationMode: "always",
		Description:    stringPtr("Check Bash commands for destructive actions."),
		Hook: HookDefinition{
			Type:     "prompt",
			Prompt:   stringPtr("Warn if the last tool call looks destructive."),
			Matcher:  stringPtr("RunInTerminal"),
			FailMode: stringPtr("Allow"),
			Timeout:  int64Ptr(45),
			Model:    stringPtr("gpt-4.1"),
		},
	})
	if err != nil {
		t.Fatalf("PutHook() error: %v", err)
	}
	if putPayload.Type != "GlobalHook" || putPayload.Name != "post-tool-check" {
		t.Fatalf("unexpected PUT payload envelope: %+v", putPayload)
	}
	if created.Properties.EventType != "PostToolUse" || created.Properties.Hook.Type != "prompt" {
		t.Fatalf("unexpected created envelope: %+v", created)
	}

	fetched, err := c.GetHook(context.Background(), "post-tool-check")
	if err != nil {
		t.Fatalf("GetHook() error: %v", err)
	}
	if fetched.Properties.Hook.Matcher == nil || *fetched.Properties.Hook.Matcher != "RunInTerminal" {
		t.Fatalf("unexpected fetched matcher: %v", fetched.Properties.Hook.Matcher)
	}
	if fetched.Properties.Hook.Timeout == nil || *fetched.Properties.Hook.Timeout != 45 {
		t.Fatalf("unexpected fetched timeout: %v", fetched.Properties.Hook.Timeout)
	}

	if err := c.DeleteHook(context.Background(), "post-tool-check"); err != nil {
		t.Fatalf("first DeleteHook() error: %v", err)
	}
	if err := c.DeleteHook(context.Background(), "post-tool-check"); err != nil {
		t.Fatalf("second DeleteHook() (404) should be idempotent, got: %v", err)
	}
}
