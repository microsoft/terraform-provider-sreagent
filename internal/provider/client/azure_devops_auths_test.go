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

func TestAzureDevOpsAuthsClient_ListEnvelopeFormats(t *testing.T) {
	t.Parallel()

	sample := []AzureDevOpsAuth{
		{
			Name:      "contoso",
			AuthType:  "ManagedIdentity",
			Identity:  stringPtr("system"),
			IsHealthy: boolPtr(true),
			Scope:     &AzureDevOpsAuthScope{OrganizationName: "contoso"},
		},
	}

	cases := []struct {
		name string
		body any
	}{
		{name: "bare array", body: sample},
		{name: "values envelope", body: map[string]any{"values": sample}},
		{name: "value envelope", body: map[string]any{"value": sample}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/v2/azuredevops/orgs" || r.URL.RawQuery != "" {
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

			got, err := c.ListAzureDevOpsAuths(context.Background())
			if err != nil {
				t.Fatalf("ListAzureDevOpsAuths() error: %v", err)
			}
			if len(got) != 1 || got[0].Name != "contoso" || got[0].AuthType != "ManagedIdentity" {
				t.Fatalf("ListAzureDevOpsAuths() = %+v, want single contoso entry", got)
			}
		})
	}
}

func TestAzureDevOpsAuthsClient_ListPaginationAndGuards(t *testing.T) {
	t.Parallel()

	t.Run("multi-page nextLink", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Query().Get("page") {
			case "":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"values":   []AzureDevOpsAuth{{Name: "org-1", AuthType: "Pat"}},
					"nextLink": "/api/v2/azuredevops/orgs?page=2",
				})
			case "2":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"values": []AzureDevOpsAuth{{Name: "org-2", AuthType: "ManagedIdentity"}},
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

		got, err := c.ListAzureDevOpsAuths(context.Background())
		if err != nil {
			t.Fatalf("ListAzureDevOpsAuths() error: %v", err)
		}
		if len(got) != 2 || got[0].Name != "org-1" || got[1].Name != "org-2" {
			t.Fatalf("ListAzureDevOpsAuths() = %+v, want 2 entries", got)
		}
	})

	t.Run("pagination loop rejected", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"values":   []AzureDevOpsAuth{{Name: "loop"}},
				"nextLink": "/api/v2/azuredevops/orgs",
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

		_, err = c.ListAzureDevOpsAuths(context.Background())
		if err == nil || !strings.Contains(err.Error(), "loop") {
			t.Fatalf("ListAzureDevOpsAuths() err = %v, want pagination loop error", err)
		}
	})

	t.Run("unknown list object rejected", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"orgs":[]}`))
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

		_, err = c.ListAzureDevOpsAuths(context.Background())
		if err == nil || !strings.Contains(err.Error(), "neither") {
			t.Fatalf("ListAzureDevOpsAuths() err = %v, want strict envelope error", err)
		}
	})

	t.Run("page limit rejected", func(t *testing.T) {
		t.Parallel()
		var page atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			n := page.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"values":   []AzureDevOpsAuth{{Name: fmt.Sprintf("org-%d", n)}},
				"nextLink": fmt.Sprintf("/api/v2/azuredevops/orgs?page=%d", n+1),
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

		_, err = c.ListAzureDevOpsAuths(context.Background())
		if err == nil || !strings.Contains(err.Error(), "maximum page limit") {
			t.Fatalf("ListAzureDevOpsAuths() err = %v, want maximum page limit error", err)
		}
	})
}

func TestAzureDevOpsAuthsClient_GetEmptyBodyHTMLAndDeleteForms(t *testing.T) {
	t.Parallel()

	var pathDeleteSeen atomic.Int32
	var queryDeleteOrg string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/azuredevops/orgs/empty":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("  \t "))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v2/azuredevops/orgs/html404":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>Not Found</body></html>"))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v2/azuredevops/orgs/contoso":
			pathDeleteSeen.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"deleted":true,"success":true}`))
		case r.Method == http.MethodDelete && r.URL.Path == "/api/v2/azuredevops/orgs":
			queryDeleteOrg = r.URL.Query().Get("org")
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"deleted":true,"success":true}`))
		default:
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"No Azure DevOps auth configured","success":false}`))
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

	if _, err := c.GetAzureDevOpsAuth(context.Background(), "empty"); err == nil || !strings.Contains(err.Error(), "empty response body") {
		t.Fatalf("GetAzureDevOpsAuth(empty) err = %v, want empty response body error", err)
	}

	if _, err := c.GetAzureDevOpsAuth(context.Background(), "html404"); !errors.Is(err, ErrRouteUnavailable) || IsNotFound(err) {
		t.Fatalf("GetAzureDevOpsAuth(html404) err = %v, want ErrRouteUnavailable", err)
	}

	if _, err := c.GetAzureDevOpsAuth(context.Background(), "missing"); !IsNotFound(err) {
		t.Fatalf("GetAzureDevOpsAuth(missing) err = %v, want ErrNotFound", err)
	}

	if err := c.DeleteAzureDevOpsAuth(context.Background(), "contoso"); err != nil {
		t.Fatalf("DeleteAzureDevOpsAuth(contoso) error: %v", err)
	}
	if pathDeleteSeen.Load() != 1 {
		t.Fatalf("expected path-form DELETE for contoso")
	}

	if err := c.DeleteAzureDevOpsAuth(context.Background(), "contoso/legacy-project"); err != nil {
		t.Fatalf("DeleteAzureDevOpsAuth(contoso/legacy-project) error: %v", err)
	}
	if queryDeleteOrg != "contoso/legacy-project" {
		t.Fatalf("queryDeleteOrg = %q, want contoso/legacy-project", queryDeleteOrg)
	}
}

func TestAzureDevOpsAuthsClient_CreatePreFlightUpdateRefetchAndWarning(t *testing.T) {
	t.Parallel()

	var stored *AzureDevOpsAuth
	var putCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v2/azuredevops/orgs/contoso" {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet:
			if stored == nil {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"message":"not found","success":false}`))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(stored)
		case http.MethodPut:
			putCalls.Add(1)
			var req AzureDevOpsAuthUpsertRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			stored = &AzureDevOpsAuth{
				Name:              "contoso",
				AuthType:          req.AuthType,
				Identity:          req.Identity,
				FederatedClientID: req.FederatedClientID,
				FederatedTenantID: req.FederatedTenantID,
				IsHealthy:         boolPtr(true),
				Scope:             &AzureDevOpsAuthScope{OrganizationName: "contoso"},
			}
			w.Header().Set("Content-Type", "application/json")
			resp := map[string]any{
				"message": "Configured",
				"success": true,
			}
			if req.AuthType == "ManagedIdentity" {
				resp["warning"] = "org access probe returned 404"
			}
			_ = json.NewEncoder(w).Encode(resp)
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

	created, err := c.CreateAzureDevOpsAuth(context.Background(), "contoso", AzureDevOpsAuthUpsertRequest{
		AuthType: "ManagedIdentity",
		Identity: stringPtr("system"),
		Scope:    &AzureDevOpsAuthScope{OrganizationName: "contoso"},
	})
	if err != nil {
		t.Fatalf("CreateAzureDevOpsAuth() error: %v", err)
	}
	if created.Auth == nil || created.Auth.AuthType != "ManagedIdentity" || created.Warning != "org access probe returned 404" {
		t.Fatalf("unexpected CreateAzureDevOpsAuth() result: %+v", created)
	}

	beforePuts := putCalls.Load()
	_, err = c.CreateAzureDevOpsAuth(context.Background(), "contoso", AzureDevOpsAuthUpsertRequest{
		AuthType: "Pat",
		PAT:      "test-pat",
	})
	if !IsAlreadyExists(err) {
		t.Fatalf("second CreateAzureDevOpsAuth() err = %v, want ErrAlreadyExists", err)
	}
	if putCalls.Load() != beforePuts {
		t.Fatalf("second CreateAzureDevOpsAuth() sent PUT despite existing org")
	}

	updated, err := c.UpdateAzureDevOpsAuth(context.Background(), "contoso", AzureDevOpsAuthUpsertRequest{
		AuthType: "Pat",
		PAT:      "test-pat-v2",
		Scope:    &AzureDevOpsAuthScope{OrganizationName: "contoso"},
	})
	if err != nil {
		t.Fatalf("UpdateAzureDevOpsAuth() error: %v", err)
	}
	if updated.Auth == nil || updated.Auth.AuthType != "Pat" || updated.Warning != "" {
		t.Fatalf("unexpected UpdateAzureDevOpsAuth() result: %+v", updated)
	}
}
