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

func TestGitHubAuthsClient_ListEnvelopeFormats(t *testing.T) {
	t.Parallel()

	sample := []GitHubAuthEnvelope{
		{
			Name: "github_com",
			Type: "GitHubAuth",
			Properties: GitHubAuthProperties{
				ScopeKey:  "github.com",
				AuthType:  "OAuth",
				IsHealthy: boolPtr(true),
				Scope:     &GitHubAuthScope{GitHubDomain: "github.com"},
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
				if r.Method != http.MethodGet || r.URL.Path != "/api/v2/extendedAgent/githubAuths" || r.URL.RawQuery != "" {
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

			got, err := c.ListGitHubAuths(context.Background())
			if err != nil {
				t.Fatalf("ListGitHubAuths() error: %v", err)
			}
			if len(got) != 1 || got[0].Name != "github_com" || got[0].Properties.AuthType != "OAuth" {
				t.Fatalf("ListGitHubAuths() = %+v, want single github_com entry", got)
			}
		})
	}
}

func TestGitHubAuthsClient_ListNextLinkPaginationAndGuards(t *testing.T) {
	t.Parallel()

	t.Run("multi-page nextLink", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Query().Get("page") {
			case "":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value":    []GitHubAuthEnvelope{{Name: "github_com", Properties: GitHubAuthProperties{AuthType: "Pat"}}},
					"nextLink": "/api/v2/extendedAgent/githubAuths?page=2",
				})
			case "2":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value": []GitHubAuthEnvelope{{Name: "contoso_ghe_com", Properties: GitHubAuthProperties{AuthType: "GitHubApp"}}},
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

		got, err := c.ListGitHubAuths(context.Background())
		if err != nil {
			t.Fatalf("ListGitHubAuths() error: %v", err)
		}
		if len(got) != 2 || got[0].Name != "github_com" || got[1].Name != "contoso_ghe_com" {
			t.Fatalf("ListGitHubAuths() = %+v, want 2 entries", got)
		}
	})

	t.Run("pagination loop rejected", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value":    []GitHubAuthEnvelope{{Name: "github_com"}},
				"nextLink": "/api/v2/extendedAgent/githubAuths",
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

		_, err = c.ListGitHubAuths(context.Background())
		if err == nil || !strings.Contains(err.Error(), "loop") {
			t.Fatalf("ListGitHubAuths() err = %v, want pagination loop error", err)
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

		_, err = c.ListGitHubAuths(context.Background())
		if err == nil || !strings.Contains(err.Error(), "neither") {
			t.Fatalf("ListGitHubAuths() err = %v, want strict envelope error", err)
		}
	})

	t.Run("page limit rejected", func(t *testing.T) {
		t.Parallel()
		var page atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			n := page.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value":    []GitHubAuthEnvelope{{Name: fmt.Sprintf("h%d_ghe_com", n)}},
				"nextLink": fmt.Sprintf("/api/v2/extendedAgent/githubAuths?page=%d", n+1),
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

		_, err = c.ListGitHubAuths(context.Background())
		if err == nil || !strings.Contains(err.Error(), "maximum page limit") {
			t.Fatalf("ListGitHubAuths() err = %v, want maximum page limit error", err)
		}
	})
}

func TestGitHubAuthsClient_GetEmptyBodyHTMLAndScopedPath(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/extendedAgent/githubAuths/empty":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("  \n "))
		case "/api/v2/extendedAgent/githubAuths/html404":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>Not Found</body></html>"))
		case "/api/v2/extendedAgent/githubAuths/github_com|contoso":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"name": "github_com|contoso",
				"type": "GitHubAuth",
				"properties": {
					"name": "github.com|contoso",
					"authType": "Pat",
					"scope": {"githubDomain": "github.com", "organizationOrUser": "contoso"},
					"isHealthy": true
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

	if _, err := c.GetGitHubAuth(context.Background(), "empty"); err == nil || !strings.Contains(err.Error(), "empty response body") {
		t.Fatalf("GetGitHubAuth(empty) err = %v, want empty response body error", err)
	}

	if _, err := c.GetGitHubAuth(context.Background(), "html404"); !errors.Is(err, ErrRouteUnavailable) || IsNotFound(err) {
		t.Fatalf("GetGitHubAuth(html404) err = %v, want ErrRouteUnavailable", err)
	}

	if _, err := c.GetGitHubAuth(context.Background(), "missing_ghe_com"); !IsNotFound(err) {
		t.Fatalf("GetGitHubAuth(missing_ghe_com) err = %v, want ErrNotFound", err)
	}

	env, err := c.GetGitHubAuth(context.Background(), "github_com|contoso")
	if err != nil {
		t.Fatalf("GetGitHubAuth(github_com|contoso) error: %v", err)
	}
	if env.Name != "github_com|contoso" || env.Properties.Scope == nil || env.Properties.Scope.OrganizationOrUser == nil || *env.Properties.Scope.OrganizationOrUser != "contoso" {
		t.Fatalf("unexpected scoped envelope: %+v", env)
	}
}

func TestGitHubAuthsClient_CreatePreFlightUpdateAndDelete(t *testing.T) {
	t.Parallel()

	var stored map[string]any
	var lastPutProps map[string]any
	var putCalls atomic.Int32
	var deleteCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/extendedAgent/githubAuths/github_com|contoso" {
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
			inProps := body["properties"].(map[string]any)
			lastPutProps = make(map[string]any, len(inProps))
			for k, v := range inProps {
				lastPutProps[k] = v
			}
			// Simulate server redacting pat and attaching read-only health metadata.
			respProps := make(map[string]any, len(inProps))
			for k, v := range inProps {
				if k == "pat" {
					continue
				}
				respProps[k] = v
			}
			respProps["name"] = "github.com|contoso"
			respProps["isHealthy"] = true
			respProps["lastCheckedAt"] = "2026-12-15T20:00:00Z"
			stored = map[string]any{
				"name":       "github_com|contoso",
				"type":       "GitHubAuth",
				"properties": respProps,
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(stored)
		case http.MethodDelete:
			deleteCalls.Add(1)
			stored = nil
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

	org := "contoso"
	created, err := c.CreateGitHubAuth(context.Background(), "github_com|contoso", GitHubAuthProperties{
		AuthType: "Pat",
		PAT:      "test-token-v1",
		Scope: &GitHubAuthScope{
			GitHubDomain:       "github.com",
			OrganizationOrUser: &org,
		},
	})
	if err != nil {
		t.Fatalf("CreateGitHubAuth() error: %v", err)
	}
	if created.Type != "GitHubAuth" || created.Properties.PAT != "" || created.Properties.AuthType != "Pat" {
		t.Fatalf("unexpected created envelope: %+v", created)
	}
	if lastPutProps["pat"] != "test-token-v1" {
		t.Fatalf("expected pat to be sent on Create PUT")
	}

	// Pre-flight GET must prevent duplicate Create.
	beforePuts := putCalls.Load()
	_, err = c.CreateGitHubAuth(context.Background(), "github_com|contoso", GitHubAuthProperties{
		AuthType: "Pat",
		PAT:      "test-token-v1",
	})
	if !IsAlreadyExists(err) {
		t.Fatalf("second CreateGitHubAuth() err = %v, want ErrAlreadyExists", err)
	}
	if putCalls.Load() != beforePuts {
		t.Fatalf("second CreateGitHubAuth() sent PUT despite existing entry")
	}

	// Inject an unmodeled key and ensure Update preserves it while omitting read-only health keys.
	stored["properties"].(map[string]any)["portalMetadata"] = "keep-me"
	_, err = c.UpdateGitHubAuth(context.Background(), "github_com|contoso", GitHubAuthProperties{
		AuthType:            "GitHubApp",
		ClientID:            stringPtr("Iv1.12345"),
		PrivateKeySecretURI: stringPtr("https://contoso-kv.vault.azure.net/keys/gh-app"),
		Scope: &GitHubAuthScope{
			GitHubDomain:       "github.com",
			OrganizationOrUser: &org,
		},
	})
	if err != nil {
		t.Fatalf("UpdateGitHubAuth() error: %v", err)
	}
	if lastPutProps["portalMetadata"] != "keep-me" {
		t.Fatalf("UpdateGitHubAuth() dropped unmodeled key: %v", lastPutProps)
	}
	for _, forbidden := range []string{"isHealthy", "lastCheckedAt", "name", "pat"} {
		if _, leaked := lastPutProps[forbidden]; leaked {
			t.Fatalf("UpdateGitHubAuth() leaked %q into PUT payload: %v", forbidden, lastPutProps)
		}
	}

	if err := c.DeleteGitHubAuth(context.Background(), "github_com|contoso"); err != nil {
		t.Fatalf("DeleteGitHubAuth() error: %v", err)
	}
	if deleteCalls.Load() != 1 {
		t.Fatalf("deleteCalls = %d, want 1", deleteCalls.Load())
	}
}
