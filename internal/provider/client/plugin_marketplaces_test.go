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

func TestPluginMarketplacesClient_ListEnvelopeFormats(t *testing.T) {
	t.Parallel()

	sample := []PluginMarketplaceEnvelope{
		{
			Name: "contoso-plugins",
			Type: "Marketplace",
			Properties: PluginMarketplaceProperties{
				SourceType:  "github",
				SourceURL:   "contoso/sre-plugins",
				Description: stringPtr("Shared Contoso plugin catalog."),
				Owner: &PluginMarketplaceOwner{
					Name:  "Contoso Platform Team",
					Email: stringPtr("platform@contoso.example"),
				},
				CloneStatus:      "Ready",
				CloneOperationID: "11111111-2222-3333-4444-555555555555",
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
				if r.Method != http.MethodGet || r.URL.Path != "/api/v2/extendedAgent/pluginMarketplaces" || r.URL.RawQuery != "" {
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

			got, err := c.ListPluginMarketplaces(context.Background())
			if err != nil {
				t.Fatalf("ListPluginMarketplaces() error: %v", err)
			}
			if len(got) != 1 || got[0].Name != "contoso-plugins" || got[0].Properties.SourceType != "github" {
				t.Fatalf("ListPluginMarketplaces() = %+v, want single contoso-plugins marketplace", got)
			}
		})
	}
}

func TestPluginMarketplacesClient_ListNextLinkPaginationAndGuards(t *testing.T) {
	t.Parallel()

	t.Run("multi-page nextLink", func(t *testing.T) {
		t.Parallel()
		var srv *httptest.Server
		srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Query().Get("page") {
			case "":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value":    []PluginMarketplaceEnvelope{{Name: "mp-1", Properties: PluginMarketplaceProperties{SourceType: "github", SourceURL: "contoso/mp-1"}}},
					"nextLink": "/api/v2/extendedAgent/pluginMarketplaces?page=2",
				})
			case "2":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value":    []PluginMarketplaceEnvelope{{Name: "mp-2", Properties: PluginMarketplaceProperties{SourceType: "github", SourceURL: "contoso/mp-2"}}},
					"nextLink": srv.URL + "/api/v2/extendedAgent/pluginMarketplaces?page=3",
				})
			case "3":
				_ = json.NewEncoder(w).Encode(map[string]any{
					"value": []PluginMarketplaceEnvelope{{Name: "mp-3", Properties: PluginMarketplaceProperties{SourceType: "git-url", SourceURL: "https://github.com/contoso/mp-3"}}},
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

		got, err := c.ListPluginMarketplaces(context.Background())
		if err != nil {
			t.Fatalf("ListPluginMarketplaces() error: %v", err)
		}
		if len(got) != 3 || got[0].Name != "mp-1" || got[1].Name != "mp-2" || got[2].Name != "mp-3" {
			t.Fatalf("ListPluginMarketplaces() = %+v, want 3 marketplaces across 3 pages", got)
		}
	})

	t.Run("pagination loop rejected", func(t *testing.T) {
		t.Parallel()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value":    []PluginMarketplaceEnvelope{{Name: "loop"}},
				"nextLink": "/api/v2/extendedAgent/pluginMarketplaces",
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

		_, err = c.ListPluginMarketplaces(context.Background())
		if err == nil || !strings.Contains(err.Error(), "loop") {
			t.Fatalf("ListPluginMarketplaces() err = %v, want pagination loop error", err)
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

		_, err = c.ListPluginMarketplaces(context.Background())
		if err == nil || !strings.Contains(err.Error(), "neither") {
			t.Fatalf("ListPluginMarketplaces() err = %v, want strict envelope error", err)
		}
	})

	t.Run("page limit rejected", func(t *testing.T) {
		t.Parallel()
		var page atomic.Int32
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			n := page.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"value":    []PluginMarketplaceEnvelope{{Name: fmt.Sprintf("mp-%d", n)}},
				"nextLink": fmt.Sprintf("/api/v2/extendedAgent/pluginMarketplaces?page=%d", n+1),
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

		_, err = c.ListPluginMarketplaces(context.Background())
		if err == nil || !strings.Contains(err.Error(), "maximum page limit") {
			t.Fatalf("ListPluginMarketplaces() err = %v, want maximum page limit error", err)
		}
	})
}

func TestPluginMarketplacesClient_GetEmptyBodyHTMLAndOwnership(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/extendedAgent/pluginMarketplaces/empty":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("  \n\t "))
		case "/api/v2/extendedAgent/pluginMarketplaces/html404":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>SPA fallback</body></html>"))
		case "/api/v2/extendedAgent/pluginMarketplaces/ext-mp":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"name": "ext-mp",
				"type": "Marketplace",
				"properties": {
					"sourceType": "github",
					"sourceUrl": "contoso/sre-plugins",
					"sourcePluginInstallation": "contoso/sre-plugin@1.0.0",
					"workspacePath": "/workspace/marketplaces/ext-mp",
					"sourceCodeRepo": "https://github.com/contoso/sre-plugins"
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

	if _, err := c.GetPluginMarketplace(context.Background(), "empty"); err == nil || !strings.Contains(err.Error(), "empty response body") {
		t.Fatalf("GetPluginMarketplace(empty) err = %v, want empty response body error", err)
	}

	if _, err := c.GetPluginMarketplace(context.Background(), "html404"); !errors.Is(err, ErrRouteUnavailable) || IsNotFound(err) {
		t.Fatalf("GetPluginMarketplace(html404) err = %v, want ErrRouteUnavailable (and not IsNotFound)", err)
	}

	if _, err := c.GetPluginMarketplace(context.Background(), "missing"); !IsNotFound(err) || !errors.Is(err, ErrNotFound) {
		t.Fatalf("GetPluginMarketplace(missing) err = %v, want ErrNotFound", err)
	}

	env, err := c.GetPluginMarketplace(context.Background(), "ext-mp")
	if err != nil {
		t.Fatalf("GetPluginMarketplace(ext-mp) error: %v", err)
	}
	if env.Properties.SourcePluginInstallation != "contoso/sre-plugin@1.0.0" {
		t.Fatalf("SourcePluginInstallation = %q, want contoso/sre-plugin@1.0.0", env.Properties.SourcePluginInstallation)
	}
	if env.Properties.WorkspacePath != "/workspace/marketplaces/ext-mp" {
		t.Fatalf("WorkspacePath = %q, want /workspace/marketplaces/ext-mp", env.Properties.WorkspacePath)
	}
	if env.Properties.SourceCodeRepo != "https://github.com/contoso/sre-plugins" {
		t.Fatalf("SourceCodeRepo = %q, want https://github.com/contoso/sre-plugins", env.Properties.SourceCodeRepo)
	}
}

func TestPluginMarketplacesClient_CreatePreFlightUpdatePreservesCredentialsAndDelete(t *testing.T) {
	t.Parallel()

	var stored map[string]any
	var putBody map[string]any
	var putCalls atomic.Int32
	var deleteCalls atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.RawQuery != "" {
			t.Errorf("unexpected query params %q on plugin marketplace route", r.URL.RawQuery)
		}
		if r.URL.Path != "/api/v2/extendedAgent/pluginMarketplaces/contoso-plugins" {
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
			// Snapshot the incoming properties before adding server-computed fields.
			inProps := body["properties"].(map[string]any)
			putBody = make(map[string]any, len(inProps))
			for k, v := range inProps {
				putBody[k] = v
			}
			inProps["cloneStatus"] = "Cloning"
			inProps["cloneOperationId"] = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
			stored = body
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(stored)
		case http.MethodDelete:
			n := deleteCalls.Add(1)
			if n == 1 {
				stored = nil
				w.WriteHeader(http.StatusAccepted)
				return
			}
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

	created, err := c.CreatePluginMarketplace(context.Background(), "contoso-plugins", PluginMarketplaceProperties{
		SourceType:  "github",
		SourceURL:   "contoso/sre-plugins",
		Description: stringPtr("Initial catalog."),
	})
	if err != nil {
		t.Fatalf("CreatePluginMarketplace() error: %v", err)
	}
	if created.Type != "Marketplace" || created.Name != "contoso-plugins" || created.Properties.CloneStatus != "Cloning" {
		t.Fatalf("unexpected created envelope: %+v", created)
	}

	// Second Create must fail with ErrAlreadyExists without issuing another PUT.
	beforePuts := putCalls.Load()
	_, err = c.CreatePluginMarketplace(context.Background(), "contoso-plugins", PluginMarketplaceProperties{
		SourceType: "github",
		SourceURL:  "contoso/sre-plugins",
	})
	if !IsAlreadyExists(err) {
		t.Fatalf("second CreatePluginMarketplace() err = %v, want ErrAlreadyExists", err)
	}
	if putCalls.Load() != beforePuts {
		t.Fatalf("second CreatePluginMarketplace() issued PUT despite existing resource")
	}

	// Inject an unmodeled key, redacted credentials, and volatile runtime status into server state;
	// UpdatePluginMarketplace with Credentials == nil must omit credentials (so the server preserves
	// any stored PAT), preserve unmodeled keys, and omit stale runtime and ownership keys.
	storedProps := stored["properties"].(map[string]any)
	storedProps["sourceFormat"] = "auto"
	storedProps["credentials"] = map[string]any{"authMethod": "pat"}
	storedProps["cloneStatus"] = "Ready"
	storedProps["cloneOperationId"] = "11111111-2222-3333-4444-555555555555"
	storedProps["authentication"] = map[string]any{"mode": "shared"}
	storedProps["sourcePluginInstallation"] = "should-not-echo"

	_, err = c.UpdatePluginMarketplace(context.Background(), "contoso-plugins", PluginMarketplaceProperties{
		SourceType:  "github",
		SourceURL:   "contoso/sre-plugins",
		Description: stringPtr("Updated catalog."),
	})
	if err != nil {
		t.Fatalf("UpdatePluginMarketplace() error: %v", err)
	}

	updatedProps := putBody
	if updatedProps["sourceFormat"] != "auto" {
		t.Fatalf("UpdatePluginMarketplace() dropped unmodeled sourceFormat: %v", updatedProps)
	}
	if _, sentCreds := updatedProps["credentials"]; sentCreds {
		t.Fatalf("UpdatePluginMarketplace() with nil Credentials should omit credentials key on metadata-only PUT: %v", updatedProps)
	}
	for _, forbidden := range []string{"cloneStatus", "cloneOperationId", "authentication", "sourcePluginInstallation"} {
		if _, leaked := updatedProps[forbidden]; leaked {
			t.Fatalf("UpdatePluginMarketplace() leaked read-only/ownership key %q into PUT payload: %v", forbidden, updatedProps)
		}
	}

	// Clearing credentials sends explicit {"authMethod": "host-default"}.
	_, err = c.UpdatePluginMarketplace(context.Background(), "contoso-plugins", PluginMarketplaceProperties{
		SourceType:  "github",
		SourceURL:   "contoso/sre-plugins",
		Description: stringPtr("Cleared credentials."),
		Credentials: &PluginMarketplaceCredentials{AuthMethod: "host-default"},
	})
	if err != nil {
		t.Fatalf("UpdatePluginMarketplace(host-default) error: %v", err)
	}
	clearedCreds, ok := putBody["credentials"].(map[string]any)
	if !ok || clearedCreds["authMethod"] != "host-default" {
		t.Fatalf("expected credentials={authMethod: host-default} on clear PUT, got %v", putBody["credentials"])
	}
	if _, hasPat := clearedCreds["pat"]; hasPat {
		t.Fatalf("host-default clear payload must not include pat: %v", clearedCreds)
	}

	if err := c.DeletePluginMarketplace(context.Background(), "contoso-plugins"); err != nil {
		t.Fatalf("first DeletePluginMarketplace() (202) error: %v", err)
	}
	if err := c.DeletePluginMarketplace(context.Background(), "contoso-plugins"); err != nil {
		t.Fatalf("second DeletePluginMarketplace() (204) should be idempotent, got: %v", err)
	}
}
