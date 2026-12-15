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

func TestRepositoriesClient_ListEnvelopeFormats(t *testing.T) {
	t.Parallel()

	sample := []RepositoryEnvelope{
		{
			Name: "service-app",
			Type: "CodeRepo",
			Properties: RepositoryProperties{
				URL:                "https://github.com/contoso/service-app",
				Description:        stringPtr("Primary service repository."),
				Type:               "GitHub",
				Branch:             stringPtr("main"),
				AutoRegisterSkills: boolPtr(false),
				CloneStatus:        "Ready",
				ScanStatus:         "NotStarted",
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
				if r.Method != http.MethodGet || r.URL.Path != "/api/v2/repos" || r.URL.RawQuery != "" {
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

			got, err := c.ListRepositories(context.Background())
			if err != nil {
				t.Fatalf("ListRepositories() error: %v", err)
			}
			if len(got) != 1 || got[0].Name != "service-app" || got[0].Properties.Type != "GitHub" {
				t.Fatalf("ListRepositories() = %+v, want single service-app repository", got)
			}
		})
	}
}

func TestRepositoriesClient_ListNextLinkPaginationAndGuards(t *testing.T) {
	t.Parallel()

	t.Run("multi-page nextLink", func(t *testing.T) {
		t.Parallel()
		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Query().Get("page") {
			case "":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value":    []RepositoryEnvelope{{Name: "repo-1", Properties: RepositoryProperties{URL: "https://github.com/contoso/repo-1"}}},
					"nextLink": "/api/v2/repos?page=2",
				})
			case "2":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value":    []RepositoryEnvelope{{Name: "repo-2", Properties: RepositoryProperties{URL: "https://github.com/contoso/repo-2"}}},
					"nextLink": srv.URL + "/api/v2/repos?page=3",
				})
			case "3":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value": []RepositoryEnvelope{{Name: "repo-3", Properties: RepositoryProperties{URL: "https://github.com/contoso/repo-3"}}},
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

		got, err := c.ListRepositories(context.Background())
		if err != nil {
			t.Fatalf("ListRepositories() error: %v", err)
		}
		if len(got) != 3 || got[0].Name != "repo-1" || got[1].Name != "repo-2" || got[2].Name != "repo-3" {
			t.Fatalf("ListRepositories() = %+v, want 3 repositories across 3 pages", got)
		}
	})

	t.Run("pagination loop rejected", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value":    []RepositoryEnvelope{{Name: "loop"}},
				"nextLink": "/api/v2/repos",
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

		_, err = c.ListRepositories(context.Background())
		if err == nil || !strings.Contains(err.Error(), "loop") {
			t.Fatalf("ListRepositories() err = %v, want pagination loop error", err)
		}
	})

	t.Run("unknown list object rejected", func(t *testing.T) {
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

		_, err = c.ListRepositories(context.Background())
		if err == nil || !strings.Contains(err.Error(), "neither") {
			t.Fatalf("ListRepositories() err = %v, want strict envelope error", err)
		}
	})

	t.Run("page limit rejected", func(t *testing.T) {
		t.Parallel()
		var page atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			n := page.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value":    []RepositoryEnvelope{{Name: fmt.Sprintf("repo-%d", n)}},
				"nextLink": fmt.Sprintf("/api/v2/repos?page=%d", n+1),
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

		_, err = c.ListRepositories(context.Background())
		if err == nil || !strings.Contains(err.Error(), "maximum page limit") {
			t.Fatalf("ListRepositories() err = %v, want maximum page limit error", err)
		}
	})
}

func TestRepositoriesClient_GetEmptyBodyHTMLAndOwnership(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/repos/empty":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("  \n\t "))
		case "/api/v2/repos/html404":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>SPA fallback</body></html>"))
		case "/api/v2/repos/plugin-repo":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"name": "plugin-repo",
				"type": "CodeRepo",
				"properties": {
					"url": "https://github.com/contoso/plugin-repo",
					"type": "GitHub",
					"autoRegisterSkills": false,
					"sourcePluginInstallation": "contoso/sre-plugin@1.0.0",
					"workspacePath": "/workspace/repos/plugin-repo",
					"sourceCodeRepo": "https://github.com/contoso/plugin-repo"
				}
			}`))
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

	if _, err := c.GetRepository(context.Background(), "empty"); err == nil || !strings.Contains(err.Error(), "empty response body") {
		t.Fatalf("GetRepository(empty) err = %v, want empty response body error", err)
	}

	if _, err := c.GetRepository(context.Background(), "html404"); !errors.Is(err, ErrRouteUnavailable) || IsNotFound(err) {
		t.Fatalf("GetRepository(html404) err = %v, want ErrRouteUnavailable (and not IsNotFound)", err)
	}

	if _, err := c.GetRepository(context.Background(), "missing"); !IsNotFound(err) || !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetRepository(missing) err = %v, want ErrNotFound", err)
	}

	env, err := c.GetRepository(context.Background(), "plugin-repo")
	if err != nil {
		t.Fatalf("GetRepository(plugin-repo) error: %v", err)
	}
	if env.Properties.SourcePluginInstallation != "contoso/sre-plugin@1.0.0" {
		t.Fatalf("SourcePluginInstallation = %q, want contoso/sre-plugin@1.0.0", env.Properties.SourcePluginInstallation)
	}
	if env.Properties.WorkspacePath != "/workspace/repos/plugin-repo" {
		t.Fatalf("WorkspacePath = %q, want /workspace/repos/plugin-repo", env.Properties.WorkspacePath)
	}
	if env.Properties.SourceCodeRepo != "https://github.com/contoso/plugin-repo" {
		t.Fatalf("SourceCodeRepo = %q, want https://github.com/contoso/plugin-repo", env.Properties.SourceCodeRepo)
	}
}

func TestRepositoriesClient_CreatePreFlightUpdatePreservesFeedCredentialsAndDelete(t *testing.T) {
	t.Parallel()

	var stored map[string]any
	var putBody map[string]any
	var putCalls atomic.Int32
	var deleteCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			t.Errorf("unexpected query params %q on data-plane repository route", r.URL.RawQuery)
		}
		if r.URL.Path != "/api/v2/repos/service-app" {
			http.NotFound(w, r)
			return
		}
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
			putBody = body
			props := body["properties"].(map[string]any)
			props["type"] = "GitHub"
			props["cloneStatus"] = "NotStarted"
			props["scanStatus"] = "NotStarted"
			stored = body
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(stored)
		case http.MethodDelete:
			n := deleteCalls.Add(1)
			if n == 1 {
				stored = nil
				w.WriteHeader(http.StatusNoContent)
				return
			}
			w.Header().Set("Content-Type", "application/problem+json")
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

	// Create succeeds when pre-flight GET returns 404.
	created, err := c.CreateRepository(context.Background(), "service-app", RepositoryProperties{
		URL:                "https://github.com/contoso/service-app",
		Description:        stringPtr("Initial repository."),
		AutoRegisterSkills: boolPtr(false),
	})
	if err != nil {
		t.Fatalf("CreateRepository() error: %v", err)
	}
	if created.Type != "CodeRepo" || created.Name != "service-app" || created.Properties.Type != "GitHub" {
		t.Fatalf("unexpected created envelope: %+v", created)
	}
	// Verify empty slice is serialized (not omitted) so sparseCheckoutPaths clears cleanly.
	sentProps := putBody["properties"].(map[string]any)
	if _, ok := sentProps["sparseCheckoutPaths"]; !ok {
		t.Fatalf("expected sparseCheckoutPaths key in PUT payload, got %v", sentProps)
	}

	// Second Create must fail with ErrAlreadyExists without sending another PUT.
	beforePuts := putCalls.Load()
	_, err = c.CreateRepository(context.Background(), "service-app", RepositoryProperties{
		URL:                "https://github.com/contoso/service-app",
		AutoRegisterSkills: boolPtr(false),
	})
	if !IsAlreadyExists(err) {
		t.Fatalf("second CreateRepository() err = %v, want ErrAlreadyExists", err)
	}
	if putCalls.Load() != beforePuts {
		t.Fatalf("second CreateRepository() issued PUT despite existing resource")
	}

	// Inject an unmodeled key, null feedCredentials (matching GET), and volatile runtime status into server state;
	// UpdateRepository with FeedCredentials == nil must omit feedCredentials (preserving stored credentials on the server),
	// preserve unmodeled keys, and NOT echo stale runtime or ownership keys.
	storedProps := stored["properties"].(map[string]any)
	storedProps["authConnectorName"] = "custom-conn"
	storedProps["feedCredentials"] = nil
	storedProps["cloneStatus"] = "Ready"
	storedProps["localPath"] = "/root/sreagent/terminalRoot/codeRefs/service-app"
	storedProps["latestCommit"] = "abc123"
	storedProps["errorMessage"] = "Cloning into..."
	storedProps["sourcePluginInstallation"] = "should-not-echo"

	_, err = c.UpdateRepository(context.Background(), "service-app", RepositoryProperties{
		URL:                "https://github.com/contoso/service-app",
		Description:        stringPtr("Updated repository."),
		AutoRegisterSkills: boolPtr(true),
	})
	if err != nil {
		t.Fatalf("UpdateRepository() error: %v", err)
	}

	updatedProps := putBody["properties"].(map[string]any)
	if updatedProps["authConnectorName"] != "custom-conn" {
		t.Fatalf("UpdateRepository() dropped unmodeled authConnectorName: %v", updatedProps)
	}
	if _, sentFeeds := updatedProps["feedCredentials"]; sentFeeds {
		t.Fatalf("UpdateRepository() with nil FeedCredentials should omit feedCredentials key: %v", updatedProps)
	}
	for _, forbidden := range []string{"localPath", "latestCommit", "errorMessage", "sourcePluginInstallation"} {
		if _, leaked := updatedProps[forbidden]; leaked {
			t.Fatalf("UpdateRepository() leaked read-only/ownership key %q into PUT payload: %v", forbidden, updatedProps)
		}
	}

	// Clearing feedCredentials sends an explicit empty JSON array [].
	emptyFeeds := []RepositoryFeedCredential{}
	_, err = c.UpdateRepository(context.Background(), "service-app", RepositoryProperties{
		URL:                "https://github.com/contoso/service-app",
		AutoRegisterSkills: boolPtr(true),
		FeedCredentials:    &emptyFeeds,
	})
	if err != nil {
		t.Fatalf("UpdateRepository(clear feeds) error: %v", err)
	}
	clearedProps := putBody["properties"].(map[string]any)
	rawFeeds, hasFeeds := clearedProps["feedCredentials"]
	if !hasFeeds {
		t.Fatalf("expected explicit feedCredentials=[] on clear PUT, got %v", clearedProps)
	}
	if feedSlice, ok := rawFeeds.([]any); !ok || len(feedSlice) != 0 {
		t.Fatalf("expected empty feedCredentials slice, got %T %v", rawFeeds, rawFeeds)
	}

	if err := c.DeleteRepository(context.Background(), "service-app"); err != nil {
		t.Fatalf("first DeleteRepository() error: %v", err)
	}
	if err := c.DeleteRepository(context.Background(), "service-app"); err != nil {
		t.Fatalf("second DeleteRepository() (404) should be idempotent, got: %v", err)
	}
}
