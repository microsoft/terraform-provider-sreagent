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

func boolPtr(v bool) *bool       { return &v }
func stringPtr(v string) *string { return &v }
func floatPtr(v float64) *float64 {
	return &v
}

func TestSubagentsClient_ListEnvelopeFormats(t *testing.T) {
	t.Parallel()

	sample := []SubagentEnvelope{
		{
			Name: "incident-investigator",
			Type: "ExtendedAgent",
			Properties: SubagentProperties{
				Instructions:           "You are an Azure incident investigation specialist with read-only access.",
				HandoffDescription:     "Use for Azure resource health investigation.",
				Tools:                  []string{"RunAzCliReadCommands"},
				AllowParallelToolCalls: boolPtr(true),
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
				if r.Method != http.MethodGet || r.URL.Path != "/api/v2/extendedAgent/agents" || r.URL.RawQuery != "" {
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

			got, err := c.ListSubagents(context.Background())
			if err != nil {
				t.Fatalf("ListSubagents() error: %v", err)
			}
			if len(got) != 1 || got[0].Name != "incident-investigator" || got[0].Properties.HandoffDescription != "Use for Azure resource health investigation." {
				t.Fatalf("ListSubagents() = %+v, want single incident-investigator subagent", got)
			}
		})
	}
}

func TestSubagentsClient_ListNextLinkPagination(t *testing.T) {
	t.Parallel()

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("page") {
		case "":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value": []SubagentEnvelope{
					{Name: "agent-1", Properties: SubagentProperties{HandoffDescription: "First"}},
				},
				"nextLink": "/api/v2/extendedAgent/agents?page=2",
			})
		case "2":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value": []SubagentEnvelope{
					{Name: "agent-2", Properties: SubagentProperties{HandoffDescription: "Second"}},
				},
				"nextLink": srv.URL + "/api/v2/extendedAgent/agents?page=3",
			})
		case "3":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value": []SubagentEnvelope{
					{Name: "agent-3", Properties: SubagentProperties{HandoffDescription: "Third"}},
				},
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

	got, err := c.ListSubagents(context.Background())
	if err != nil {
		t.Fatalf("ListSubagents() error: %v", err)
	}
	if len(got) != 3 || got[0].Name != "agent-1" || got[1].Name != "agent-2" || got[2].Name != "agent-3" {
		t.Fatalf("ListSubagents() = %+v, want 3 subagents across 3 pages", got)
	}
}

func TestSubagentsClient_ListNextLinkCrossOriginRejected(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"value":    []SubagentEnvelope{{Name: "agent-1"}},
			"nextLink": "https://other-host.example.com/api/v2/extendedAgent/agents?page=2",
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

	_, err = c.ListSubagents(context.Background())
	if err == nil || !strings.Contains(err.Error(), "different origin") {
		t.Fatalf("ListSubagents() err = %v, want different origin error", err)
	}
}

func TestSubagentsClient_ListNextLinkLoopGuard(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"value":    []SubagentEnvelope{{Name: "loop"}},
			"nextLink": "/api/v2/extendedAgent/agents",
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

	_, err = c.ListSubagents(context.Background())
	if err == nil || !strings.Contains(err.Error(), "loop") {
		t.Fatalf("ListSubagents() err = %v, want pagination loop error", err)
	}
}

func TestSubagentsClient_ListNextLinkPageLimitGuard(t *testing.T) {
	t.Parallel()

	var page atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		n := page.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"value":    []SubagentEnvelope{{Name: fmt.Sprintf("agent-%d", n)}},
			"nextLink": fmt.Sprintf("/api/v2/extendedAgent/agents?page=%d", n+1),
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

	_, err = c.ListSubagents(context.Background())
	if err == nil || !strings.Contains(err.Error(), "maximum page limit") {
		t.Fatalf("ListSubagents() err = %v, want maximum page limit error", err)
	}
}

func TestSubagentsClient_GetSubagentEmptyBodyAndHTMLGuards(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/extendedAgent/agents/empty":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("  \n\t "))
		case "/api/v2/extendedAgent/agents/html404":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>SPA fallback</body></html>"))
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

	if _, err := c.GetSubagent(context.Background(), "empty"); err == nil || !strings.Contains(err.Error(), "empty response body") {
		t.Fatalf("GetSubagent(empty) err = %v, want empty response body error", err)
	}

	if _, err := c.GetSubagent(context.Background(), "html404"); !errors.Is(err, ErrRouteUnavailable) || IsNotFound(err) {
		t.Fatalf("GetSubagent(html404) err = %v, want ErrRouteUnavailable (and not IsNotFound)", err)
	}

	if _, err := c.GetSubagent(context.Background(), "missing"); !IsNotFound(err) || !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetSubagent(missing) err = %v, want ErrNotFound", err)
	}
}

func TestSubagentsClient_GetSubagentDecodesOwnershipMetadata(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"name": "plugin-subagent",
			"type": "ExtendedAgent",
			"properties": {
				"instructions": "Bundled plugin subagent instructions with enough text to satisfy minimum length.",
				"handoffDescription": "Bundled by plugin",
				"tools": [],
				"mcpTools": [],
				"commonTools": [],
				"allowedSkills": [],
				"handoffs": [],
				"sourcePluginInstallation": "contoso/sre-plugin@1.0.0",
				"workspacePath": "/workspace/agents/plugin-subagent",
				"sourceCodeRepo": "https://github.com/contoso/sre-agents",
				"isBuiltIn": true,
				"isSystem": true
			}
		}`))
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

	env, err := c.GetSubagent(context.Background(), "plugin-subagent")
	if err != nil {
		t.Fatalf("GetSubagent() error: %v", err)
	}
	if env.Properties.SourcePluginInstallation != "contoso/sre-plugin@1.0.0" {
		t.Fatalf("SourcePluginInstallation = %q, want contoso/sre-plugin@1.0.0", env.Properties.SourcePluginInstallation)
	}
	if env.Properties.WorkspacePath != "/workspace/agents/plugin-subagent" {
		t.Fatalf("WorkspacePath = %q, want /workspace/agents/plugin-subagent", env.Properties.WorkspacePath)
	}
	if env.Properties.SourceCodeRepo != "https://github.com/contoso/sre-agents" {
		t.Fatalf("SourceCodeRepo = %q, want https://github.com/contoso/sre-agents", env.Properties.SourceCodeRepo)
	}
	if env.Properties.IsBuiltIn == nil || !*env.Properties.IsBuiltIn {
		t.Fatalf("IsBuiltIn = %v, want true", env.Properties.IsBuiltIn)
	}
	if env.Properties.IsSystem == nil || !*env.Properties.IsSystem {
		t.Fatalf("IsSystem = %v, want true", env.Properties.IsSystem)
	}
}

func TestSubagentsClient_CRUDAndIdempotentDelete(t *testing.T) {
	t.Parallel()

	var putPayload SubagentEnvelope
	var deleteCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			t.Errorf("unexpected query params %q on data-plane subagent route", r.URL.RawQuery)
		}
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/api/v2/extendedAgent/agents/incident-investigator":
			if err := json.NewDecoder(r.Body).Decode(&putPayload); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(putPayload)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/extendedAgent/agents/incident-investigator":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(putPayload)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v2/extendedAgent/agents/incident-investigator":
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

	created, err := c.PutSubagent(context.Background(), "incident-investigator", SubagentProperties{
		Instructions:           "You are an Azure incident investigation specialist. Inspect resource health and return findings.",
		HandoffDescription:     "Use for Azure incident investigation.",
		Tools:                  []string{"RunAzCliReadCommands", "ReadFile"},
		MCPTools:               []string{"kusto_query"},
		CommonTools:            []string{"SearchDocs"},
		CommonPrompts:          []string{"citation-rules"},
		Connectors:             []string{"kusto-prod"},
		AllowedSkills:          []string{"incident-triage"},
		AllowParallelToolCalls: boolPtr(true),
		AllowAsSubagent:        boolPtr(true),
		AllowAsTopLevelAgent:   boolPtr(false),
		EnableSkills:           boolPtr(true),
		LLMModelName:           stringPtr("gpt-4.1"),
		Temperature:            floatPtr(0.2),
	})
	if err != nil {
		t.Fatalf("PutSubagent() error: %v", err)
	}
	if putPayload.Type != "ExtendedAgent" || putPayload.Name != "incident-investigator" {
		t.Fatalf("unexpected PUT payload envelope: %+v", putPayload)
	}
	if created.Properties.HandoffDescription != "Use for Azure incident investigation." {
		t.Fatalf("unexpected created envelope: %+v", created)
	}

	fetched, err := c.GetSubagent(context.Background(), "incident-investigator")
	if err != nil {
		t.Fatalf("GetSubagent() error: %v", err)
	}
	if len(fetched.Properties.CommonPrompts) != 1 || fetched.Properties.CommonPrompts[0] != "citation-rules" {
		t.Fatalf("unexpected fetched commonPrompts: %+v", fetched.Properties.CommonPrompts)
	}
	if len(fetched.Properties.Connectors) != 1 || fetched.Properties.Connectors[0] != "kusto-prod" {
		t.Fatalf("unexpected fetched connectors: %+v", fetched.Properties.Connectors)
	}
	if fetched.Properties.LLMModelName == nil || *fetched.Properties.LLMModelName != "gpt-4.1" {
		t.Fatalf("unexpected fetched llmModelName: %v", fetched.Properties.LLMModelName)
	}
	if fetched.Properties.Temperature == nil || *fetched.Properties.Temperature != 0.2 {
		t.Fatalf("unexpected fetched temperature: %v", fetched.Properties.Temperature)
	}

	if err := c.DeleteSubagent(context.Background(), "incident-investigator"); err != nil {
		t.Fatalf("first DeleteSubagent() error: %v", err)
	}
	if err := c.DeleteSubagent(context.Background(), "incident-investigator"); err != nil {
		t.Fatalf("second DeleteSubagent() (404) should be idempotent, got: %v", err)
	}
}

func TestSubagentsClient_HooksRoundTripClearAndUnmodeledPreservation(t *testing.T) {
	t.Parallel()

	var storedRaw []byte
	var lastPutProps map[string]json.RawMessage

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/extendedAgent/agents/hooked-agent" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			if len(storedRaw) == 0 {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
				return
			}
			_, _ = w.Write(storedRaw)
		case http.MethodPut:
			var env struct {
				Name       string                     `json:"name"`
				Type       string                     `json:"type"`
				Properties map[string]json.RawMessage `json:"properties"`
			}
			if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			lastPutProps = env.Properties
			storedRaw, _ = json.Marshal(env)
			_, _ = w.Write(storedRaw)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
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

	timeout30 := int64(30)
	maxRej := int64(2)

	// Create with hooks across all four events.
	created, err := c.CreateSubagent(context.Background(), "hooked-agent", SubagentProperties{
		Instructions:       "Subagent instructions long enough to satisfy the minimum 50 character requirement.",
		HandoffDescription: "Use for hooked subagent tests.",
		Hooks: &SubagentHooks{
			Start: []HookDefinition{
				{
					Type:     "prompt",
					Prompt:   stringPtr("Check start context."),
					FailMode: stringPtr("Allow"),
					Timeout:  &timeout30,
					Model:    stringPtr("gpt-4.1"),
					Sources:  []string{"Incident", "Portal"},
				},
			},
			PreToolUse: []HookDefinition{
				{
					Type:     "command",
					Matcher:  stringPtr("RunAzCli.*"),
					FailMode: stringPtr("block"),
					Timeout:  &timeout30,
					Script:   stringPtr("#!/usr/bin/env python3\nprint('ok')"),
					Sources:  []string{}, // Empty slice should normalize to omitted.
				},
			},
			PostToolUse: []HookDefinition{
				{
					Type:    "command",
					Matcher: stringPtr("*"),
					Command: stringPtr("echo done"),
					Timeout: &timeout30,
				},
			},
			Stop: []HookDefinition{
				{
					Type:          "prompt",
					Prompt:        stringPtr("Verify evidence."),
					MaxRejections: &maxRej,
					Timeout:       &timeout30,
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateSubagent() error: %v", err)
	}
	if created.Properties.Hooks == nil ||
		len(created.Properties.Hooks.Start) != 1 ||
		len(created.Properties.Hooks.PreToolUse) != 1 ||
		len(created.Properties.Hooks.PostToolUse) != 1 ||
		len(created.Properties.Hooks.Stop) != 1 {
		t.Fatalf("unexpected created hooks: %+v", created.Properties.Hooks)
	}

	// Simulate unmodeled grandfathered keys ("handoffs", "agentsAsTools", "instructionsOverride")
	// and a non-canonical camelCase hook event key on GET.
	storedRaw = []byte(`{
		"name": "hooked-agent",
		"type": "ExtendedAgent",
		"properties": {
			"instructions": "Subagent instructions long enough to satisfy the minimum 50 character requirement.",
			"handoffDescription": "Use for hooked subagent tests.",
			"tools": [],
			"mcpTools": [],
			"commonTools": [],
			"commonPrompts": ["citation-rules"],
			"connectors": ["kusto-conn"],
			"allowedSkills": [],
			"handoffs": ["legacy-target-agent"],
			"agentsAsTools": [{"agentName": "legacy-helper", "toolName": "help", "toolDescription": "Legacy helper"}],
			"instructionsOverride": "preserve-me",
			"hooks": {
				"preToolUse": [{"type": "command", "command": "echo camel", "timeout": 30}]
			}
		}
	}`)

	fetched, err := c.GetSubagent(context.Background(), "hooked-agent")
	if err != nil {
		t.Fatalf("GetSubagent() with camelCase hook key error: %v", err)
	}
	if fetched.Properties.Hooks == nil || len(fetched.Properties.Hooks.PreToolUse) != 1 || *fetched.Properties.Hooks.PreToolUse[0].Command != "echo camel" {
		t.Fatalf("expected case-insensitive decoding of preToolUse, got %+v", fetched.Properties.Hooks)
	}

	// Update with empty SubagentHooks{} and nil list fields must normalize to
	// "hooks": null and empty arrays [] while preserving unmodeled keys including
	// grandfathered "handoffs" and "agentsAsTools" via read-modify-write.
	updated, err := c.UpdateSubagent(context.Background(), "hooked-agent", SubagentProperties{
		Instructions:       "Updated subagent instructions long enough to satisfy the minimum 50 character requirement.",
		HandoffDescription: "Use for hooked subagent tests.",
		Hooks:              &SubagentHooks{},
	})
	if err != nil {
		t.Fatalf("UpdateSubagent() clear hooks error: %v", err)
	}
	if updated.Properties.Hooks != nil {
		t.Fatalf("expected cleared hooks to be nil, got %+v", updated.Properties.Hooks)
	}
	if string(lastPutProps["hooks"]) != "null" {
		t.Fatalf("expected PUT payload hooks to be null, got %s", string(lastPutProps["hooks"]))
	}
	if string(lastPutProps["commonPrompts"]) != "[]" {
		t.Fatalf("expected PUT payload commonPrompts to be [], got %s", string(lastPutProps["commonPrompts"]))
	}
	if string(lastPutProps["connectors"]) != "[]" {
		t.Fatalf("expected PUT payload connectors to be [], got %s", string(lastPutProps["connectors"]))
	}
	if string(lastPutProps["handoffs"]) != `["legacy-target-agent"]` {
		t.Fatalf("expected grandfathered unmodeled handoffs to be preserved on Update, got %s", string(lastPutProps["handoffs"]))
	}
	if !strings.Contains(string(lastPutProps["agentsAsTools"]), `"legacy-helper"`) {
		t.Fatalf("expected grandfathered unmodeled agentsAsTools to be preserved on Update, got %s", string(lastPutProps["agentsAsTools"]))
	}
	if string(lastPutProps["instructionsOverride"]) != `"preserve-me"` {
		t.Fatalf("expected unmodeled instructionsOverride to be preserved on Update, got %s", string(lastPutProps["instructionsOverride"]))
	}
}
