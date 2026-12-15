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

func TestExtensionClient_RejectsTraversalNames(t *testing.T) {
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

	badNames := []string{"", "   ", ".", "..", "../secret", "a/b", `a\b`, "a..b"}
	for _, name := range badNames {
		if _, err := c.GetSkill(context.Background(), name); err == nil {
			t.Errorf("GetSkill(%q) expected error, got nil", name)
		}
		if _, err := c.PutSubagent(context.Background(), name, SubagentProperties{}); err == nil {
			t.Errorf("PutSubagent(%q) expected error, got nil", name)
		}
		if err := c.DeleteSkill(context.Background(), name); err == nil {
			t.Errorf("DeleteSkill(%q) expected error, got nil", name)
		}
	}
}

func TestOwnershipFields_Detail(t *testing.T) {
	t.Parallel()

	empty := OwnershipFields{}
	if got := empty.Detail(); len(got) != 0 {
		t.Fatalf("empty.Detail() = %v, want empty", got)
	}

	populated := OwnershipFields{
		SourcePluginInstallation: "contoso/plugin@1.0.0",
		WorkspacePath:            "/workspace/x",
		SourceCodeRepo:           "https://github.com/contoso/repo",
	}
	got := strings.Join(populated.Detail(), ", ")
	for _, want := range []string{
		`sourcePluginInstallation="contoso/plugin@1.0.0"`,
		`workspacePath="/workspace/x"`,
		`sourceCodeRepo="https://github.com/contoso/repo"`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("Detail() = %q, missing %q", got, want)
		}
	}
}

func TestExtensionClient_CreatePreFlightAlreadyExists(t *testing.T) {
	t.Parallel()

	var putCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/extendedAgent/skills/existing":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"name":"existing","type":"Skill","properties":{"description":"d","skillContent":"c","tools":[],"additionalFiles":[]}}`))
		case r.Method == http.MethodPut:
			putCalls.Add(1)
			w.WriteHeader(http.StatusOK)
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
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

	_, err = c.CreateSkill(context.Background(), "existing", SkillProperties{Description: "d", SkillContent: "c"})
	if !IsAlreadyExists(err) || !errors.Is(err, ErrAlreadyExists) {
		t.Fatalf("CreateSkill(existing) err = %v, want ErrAlreadyExists", err)
	}
	if putCalls.Load() != 0 {
		t.Fatalf("expected 0 PUT calls when resource already exists, got %d", putCalls.Load())
	}
}

func TestExtensionClient_UpdatePreservesUnmodeledKeys(t *testing.T) {
	t.Parallel()

	var capturedPut map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/extendedAgent/agents/investigator":
			_, _ = w.Write([]byte(`{
				"name": "investigator",
				"type": "ExtendedAgent",
				"properties": {
					"instructions": "Old instructions long enough to pass validation rules on the server.",
					"handoffDescription": "Old handoff",
					"tools": ["OldTool"],
					"mcpTools": [],
					"commonTools": [],
					"allowedSkills": [],
					"handoffs": [],
					"hooks": [{"name": "portal-hook", "eventType": "Stop"}],
					"connectors": ["servicenow-prod"],
					"permissions": {"allow": ["read"]},
					"createdAt": "2026-01-01T00:00:00Z",
					"updatedAt": "2026-01-02T00:00:00Z",
					"etag": "\"v1\"",
					"sourcePluginInstallation": "should-not-copy"
				}
			}`))
		case r.Method == http.MethodPut && r.URL.Path == "/api/v2/extendedAgent/agents/investigator":
			if err := json.NewDecoder(r.Body).Decode(&capturedPut); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			_ = json.NewEncoder(w).Encode(capturedPut)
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

	updated, err := c.UpdateSubagent(context.Background(), "investigator", SubagentProperties{
		Instructions:       "Updated instructions long enough to pass validation rules on the server.",
		HandoffDescription: "Updated handoff",
		Tools:              []string{"RunAzCliReadCommands"},
	})
	if err != nil {
		t.Fatalf("UpdateSubagent() error: %v", err)
	}
	if updated.Properties.Instructions != "Updated instructions long enough to pass validation rules on the server." {
		t.Fatalf("updated instructions = %q", updated.Properties.Instructions)
	}

	props, ok := capturedPut["properties"].(map[string]any)
	if !ok {
		t.Fatalf("capturedPut properties missing or wrong type: %#v", capturedPut)
	}

	// Unmodeled portal/CLI keys MUST survive Update PUT.
	if _, ok := props["hooks"]; !ok {
		t.Fatalf("expected unmodeled 'hooks' key to survive Update PUT, got keys: %v", props)
	}
	if _, ok := props["connectors"]; !ok {
		t.Fatalf("expected unmodeled 'connectors' key to survive Update PUT, got keys: %v", props)
	}
	if _, ok := props["permissions"]; !ok {
		t.Fatalf("expected unmodeled 'permissions' key to survive Update PUT, got keys: %v", props)
	}

	// Read-only and ownership keys MUST NOT be copied forward.
	for _, forbidden := range []string{"createdAt", "updatedAt", "etag", "sourcePluginInstallation"} {
		if _, exists := props[forbidden]; exists {
			t.Errorf("expected key %q to be excluded from Update PUT, but it was sent", forbidden)
		}
	}
}

func TestExtensionClient_ListRejectsUnknownObjectEnvelope(t *testing.T) {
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

	_, err = c.ListSkills(context.Background())
	if err == nil || !strings.Contains(err.Error(), `neither "value" nor "values"`) {
		t.Fatalf("ListSkills() err = %v, want explicit envelope error", err)
	}
}
