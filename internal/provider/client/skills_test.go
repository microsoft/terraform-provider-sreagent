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

func TestSkillsClient_ListEnvelopeFormats(t *testing.T) {
	t.Parallel()

	sample := []SkillEnvelope{
		{
			Name: "triage",
			Type: "Skill",
			Properties: SkillProperties{
				Description:  "Triage alerts",
				Tools:        []string{"RunAzCliReadCommands"},
				SkillContent: "# Triage",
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
				if r.Method != http.MethodGet || r.URL.Path != "/api/v2/extendedAgent/skills" || r.URL.RawQuery != "" {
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

			got, err := c.ListSkills(context.Background())
			if err != nil {
				t.Fatalf("ListSkills() error: %v", err)
			}
			if len(got) != 1 || got[0].Name != "triage" || got[0].Properties.Description != "Triage alerts" {
				t.Fatalf("ListSkills() = %+v, want single triage skill", got)
			}
		})
	}
}

func TestSkillsClient_ListNextLinkPagination(t *testing.T) {
	t.Parallel()

	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Query().Get("page") {
		case "":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value": []SkillEnvelope{
					{Name: "skill-1", Properties: SkillProperties{Description: "First"}},
				},
				"nextLink": "/api/v2/extendedAgent/skills?page=2",
			})
		case "2":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value": []SkillEnvelope{
					{Name: "skill-2", Properties: SkillProperties{Description: "Second"}},
				},
				"nextLink": srv.URL + "/api/v2/extendedAgent/skills?page=3",
			})
		case "3":
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value": []SkillEnvelope{
					{Name: "skill-3", Properties: SkillProperties{Description: "Third"}},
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

	got, err := c.ListSkills(context.Background())
	if err != nil {
		t.Fatalf("ListSkills() error: %v", err)
	}
	if len(got) != 3 || got[0].Name != "skill-1" || got[1].Name != "skill-2" || got[2].Name != "skill-3" {
		t.Fatalf("ListSkills() = %+v, want 3 skills across 3 pages", got)
	}
}

func TestSkillsClient_ListNextLinkLoopGuard(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"value":    []SkillEnvelope{{Name: "loop"}},
			"nextLink": "/api/v2/extendedAgent/skills",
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

	_, err = c.ListSkills(context.Background())
	if err == nil || !strings.Contains(err.Error(), "loop") {
		t.Fatalf("ListSkills() err = %v, want pagination loop error", err)
	}
}

func TestSkillsClient_GetSkillEmptyBodyError(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("   \n\t  "))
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

	_, err = c.GetSkill(context.Background(), "empty-skill")
	if err == nil || !strings.Contains(err.Error(), "empty response body") {
		t.Fatalf("GetSkill() err = %v, want empty response body error", err)
	}
}

func TestSkillsClient_GetSkillDecodesOwnershipMetadata(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"name": "plugin-skill",
			"type": "Skill",
			"properties": {
				"description": "Bundled by plugin",
				"tools": [],
				"skillContent": "# Plugin",
				"additionalFiles": [],
				"sourcePluginInstallation": "contoso/sre-plugin@1.0.0",
				"workspacePath": "/workspace/skills/plugin-skill",
				"sourceCodeRepo": "https://github.com/contoso/sre-skills"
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

	env, err := c.GetSkill(context.Background(), "plugin-skill")
	if err != nil {
		t.Fatalf("GetSkill() error: %v", err)
	}
	if env.Properties.SourcePluginInstallation != "contoso/sre-plugin@1.0.0" {
		t.Fatalf("SourcePluginInstallation = %q, want contoso/sre-plugin@1.0.0", env.Properties.SourcePluginInstallation)
	}
	if env.Properties.WorkspacePath != "/workspace/skills/plugin-skill" {
		t.Fatalf("WorkspacePath = %q, want /workspace/skills/plugin-skill", env.Properties.WorkspacePath)
	}
	if env.Properties.SourceCodeRepo != "https://github.com/contoso/sre-skills" {
		t.Fatalf("SourceCodeRepo = %q, want https://github.com/contoso/sre-skills", env.Properties.SourceCodeRepo)
	}
}

func TestSkillsClient_CRUDAndIdempotentDelete(t *testing.T) {
	t.Parallel()

	var putPayload SkillEnvelope
	var deleteCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			t.Errorf("unexpected query params %q on data-plane skill route", r.URL.RawQuery)
		}
		switch {
		case r.Method == http.MethodPut && r.URL.Path == "/api/v2/extendedAgent/skills/incident-triage":
			if err := json.NewDecoder(r.Body).Decode(&putPayload); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(putPayload)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/extendedAgent/skills/incident-triage":
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(putPayload)
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/extendedAgent/skills/missing":
			http.Error(w, "not found", http.StatusNotFound)
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v2/extendedAgent/skills/incident-triage":
			n := deleteCalls.Add(1)
			if n == 1 {
				w.WriteHeader(http.StatusNoContent)
				return
			}
			http.Error(w, "already gone", http.StatusNotFound)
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

	created, err := c.PutSkill(context.Background(), "incident-triage", SkillProperties{
		Description:  "Initial triage",
		Tools:        []string{"RunAzCliReadCommands"},
		SkillContent: "# Triage",
		AdditionalFiles: []SkillAdditionalFile{
			{FilePath: "checklists/step1.md", Content: "- Step 1"},
		},
	})
	if err != nil {
		t.Fatalf("PutSkill() error: %v", err)
	}
	if putPayload.Type != "Skill" || putPayload.Name != "incident-triage" {
		t.Fatalf("unexpected PUT payload envelope: %+v", putPayload)
	}
	if created.Properties.Description != "Initial triage" {
		t.Fatalf("unexpected created envelope: %+v", created)
	}

	fetched, err := c.GetSkill(context.Background(), "incident-triage")
	if err != nil {
		t.Fatalf("GetSkill() error: %v", err)
	}
	if len(fetched.Properties.AdditionalFiles) != 1 || fetched.Properties.AdditionalFiles[0].FilePath != "checklists/step1.md" {
		t.Fatalf("unexpected fetched additionalFiles: %+v", fetched.Properties.AdditionalFiles)
	}

	_, err = c.GetSkill(context.Background(), "missing")
	if !IsNotFound(err) || !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetSkill(missing) err = %v, want ErrNotFound", err)
	}

	if err := c.DeleteSkill(context.Background(), "incident-triage"); err != nil {
		t.Fatalf("first DeleteSkill() error: %v", err)
	}
	if err := c.DeleteSkill(context.Background(), "incident-triage"); err != nil {
		t.Fatalf("second DeleteSkill() (404) should be idempotent, got: %v", err)
	}
}
