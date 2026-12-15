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
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
)

type staticCredential struct {
	token      string
	lastScopes []string
	err        error
}

func (s *staticCredential) GetToken(_ context.Context, opts policy.TokenRequestOptions) (azcore.AccessToken, error) {
	s.lastScopes = append([]string(nil), opts.Scopes...)
	if s.err != nil {
		return azcore.AccessToken{}, s.err
	}
	return azcore.AccessToken{
		Token:     s.token,
		ExpiresOn: time.Now().Add(time.Hour),
	}, nil
}

func TestClientRequestHeadersAndScope(t *testing.T) {
	t.Parallel()

	var gotAuth string
	var gotUA string
	var gotPath string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotUA = r.Header.Get("User-Agent")
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
	}))
	t.Cleanup(srv.Close)

	cred := &staticCredential{token: "fake-entra-token"}
	c, err := New(Options{
		Endpoint:        srv.URL + "/",
		TokenScope:      "https://azuresre.dev/.default",
		ProviderVersion: "0.1.0",
		Credential:      cred,
	})
	if err != nil {
		t.Fatalf("New() unexpected error: %v", err)
	}

	var out map[string]string
	if err := c.DoJSON(context.Background(), http.MethodGet, "/api/v2/extendedAgent/skills", nil, &out); err != nil {
		t.Fatalf("DoJSON() unexpected error: %v", err)
	}

	if gotPath != "/api/v2/extendedAgent/skills" {
		t.Fatalf("path = %q, want /api/v2/extendedAgent/skills", gotPath)
	}
	if gotAuth != "Bearer fake-entra-token" {
		t.Fatalf("Authorization = %q, want %q", gotAuth, "Bearer fake-entra-token")
	}
	if gotUA != "terraform-provider-sreagent/0.1.0" {
		t.Fatalf("User-Agent = %q, want %q", gotUA, "terraform-provider-sreagent/0.1.0")
	}
	if len(cred.lastScopes) != 1 || cred.lastScopes[0] != "https://azuresre.dev/.default" {
		t.Fatalf("requested scopes = %v, want [https://azuresre.dev/.default]", cred.lastScopes)
	}
	if c.Endpoint() != srv.URL {
		t.Fatalf("Endpoint = %q, want %q", c.Endpoint(), srv.URL)
	}
}

func TestClientCleartextHTTPGuard(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name     string
		endpoint string
		wantErr  bool
	}{
		{name: "https remote allowed", endpoint: "https://agent.eastus2.azuresre.ai", wantErr: false},
		{name: "http localhost allowed", endpoint: "http://localhost:8080", wantErr: false},
		{name: "http localhost uppercase allowed", endpoint: "http://LOCALHOST:8080", wantErr: false},
		{name: "http 127.0.0.1 allowed", endpoint: "http://127.0.0.1:8080", wantErr: false},
		{name: "http ipv6 loopback allowed", endpoint: "http://[::1]:8080", wantErr: false},
		{name: "http remote rejected", endpoint: "http://agent.eastus2.azuresre.ai", wantErr: true},
		{name: "http private IP rejected", endpoint: "http://10.0.0.5:8080", wantErr: true},
		{name: "ftp scheme rejected", endpoint: "ftp://agent.example.com", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := New(Options{
				Endpoint:   tc.endpoint,
				TokenScope: "https://azuresre.dev/.default",
				Credential: &staticCredential{token: "t"},
			})
			if tc.wantErr && err == nil {
				t.Fatalf("New(%q) expected error, got nil", tc.endpoint)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("New(%q) unexpected error: %v", tc.endpoint, err)
			}
		})
	}
}

func TestClientIsNotFound(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/missing":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"not found"}`))
		default:
			http.Error(w, "boom", http.StatusInternalServerError)
		}
	}))
	t.Cleanup(srv.Close)

	c, err := New(Options{
		Endpoint:   srv.URL,
		TokenScope: "https://azuresre.dev/.default",
		Credential: &staticCredential{token: "t"},
	})
	if err != nil {
		t.Fatalf("New() unexpected error: %v", err)
	}

	err404 := c.DoJSON(context.Background(), http.MethodGet, "/missing", nil, nil)
	if !IsNotFound(err404) {
		t.Fatalf("IsNotFound(%v) = false, want true", err404)
	}

	err500 := c.DoJSON(context.Background(), http.MethodGet, "/error", nil, nil)
	if IsNotFound(err500) {
		t.Fatalf("IsNotFound(%v) = true, want false", err500)
	}
	if IsNotFound(errors.New("plain error")) {
		t.Fatal("IsNotFound(plain error) = true, want false")
	}
}

func TestClientGatewayRetries(t *testing.T) {
	t.Parallel()

	t.Run("GET retries 502 and 503 then succeeds", func(t *testing.T) {
		t.Parallel()
		var attempts int
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			attempts++
			if attempts == 1 {
				http.Error(w, "bad gateway", http.StatusBadGateway)
				return
			}
			if attempts == 2 {
				http.Error(w, "unavailable", http.StatusServiceUnavailable)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "ok"})
		}))
		t.Cleanup(srv.Close)

		c, err := New(Options{
			Endpoint:      srv.URL,
			TokenScope:    "https://azuresre.dev/.default",
			RetryBackoffs: []time.Duration{time.Millisecond, time.Millisecond, time.Millisecond},
			Credential:    &staticCredential{token: "t"},
		})
		if err != nil {
			t.Fatalf("New() error: %v", err)
		}

		var out map[string]string
		err = c.DoJSON(context.Background(), http.MethodGet, "/item", nil, &out)
		if err != nil {
			t.Fatalf("DoJSON() error after retries: %v", err)
		}
		if attempts != 3 || out["id"] != "ok" {
			t.Fatalf("attempts=%d out=%v, want attempts=3 id=ok", attempts, out)
		}
	})

	t.Run("PUT retries 504 with intact JSON body", func(t *testing.T) {
		t.Parallel()
		var attempts int
		var lastBody map[string]string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			attempts++
			_ = json.NewDecoder(r.Body).Decode(&lastBody)
			if attempts == 1 {
				http.Error(w, "gateway timeout", http.StatusGatewayTimeout)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(lastBody)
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

		var resp map[string]string
		err = c.DoJSON(context.Background(), http.MethodPut, "/item", map[string]string{"k": "v"}, &resp)
		if err != nil {
			t.Fatalf("PUT DoJSON() error: %v", err)
		}
		if attempts != 2 || resp["k"] != "v" {
			t.Fatalf("attempts=%d resp=%v, want attempts=2 k=v", attempts, resp)
		}
	})

	t.Run("DELETE treats 404 after retry as success", func(t *testing.T) {
		t.Parallel()
		var attempts int
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			attempts++
			if attempts == 1 {
				http.Error(w, "bad gateway", http.StatusBadGateway)
				return
			}
			http.Error(w, "not found", http.StatusNotFound)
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

		if err := c.DoJSON(context.Background(), http.MethodDelete, "/item", nil, nil); err != nil {
			t.Fatalf("DELETE after 502->404 should succeed, got: %v", err)
		}
		if attempts != 2 {
			t.Fatalf("attempts = %d, want 2", attempts)
		}
	})

	t.Run("POST does not retry 502", func(t *testing.T) {
		t.Parallel()
		var attempts int
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			attempts++
			http.Error(w, "bad gateway", http.StatusBadGateway)
		}))
		t.Cleanup(srv.Close)

		c, err := New(Options{
			Endpoint:      srv.URL,
			TokenScope:    "https://azuresre.dev/.default",
			RetryBackoffs: []time.Duration{time.Millisecond, time.Millisecond},
			Credential:    &staticCredential{token: "t"},
		})
		if err != nil {
			t.Fatalf("New() error: %v", err)
		}

		err = c.DoJSON(context.Background(), http.MethodPost, "/action", map[string]string{"a": "b"}, nil)
		if err == nil {
			t.Fatal("expected error for POST 502")
		}
		if attempts != 1 {
			t.Fatalf("POST attempts = %d, want 1", attempts)
		}
	})
}

func TestClientHTMLRouteUnavailable(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		statusCode  int
		contentType string
		body        string
	}{
		{
			name:        "200 text/html content type",
			statusCode:  http.StatusOK,
			contentType: "text/html; charset=utf-8",
			body:        "<div>SPA</div>",
		},
		{
			name:        "200 doctype body with generic content type",
			statusCode:  http.StatusOK,
			contentType: "application/octet-stream",
			body:        "  <!DOCTYPE html><html><body>Index</body></html>",
		},
		{
			name:        "200 html tag body",
			statusCode:  http.StatusOK,
			contentType: "text/plain",
			body:        "<html><body>Index</body></html>",
		},
		{
			name:        "404 text/html page is route unavailable not ErrNotFound",
			statusCode:  http.StatusNotFound,
			contentType: "text/html; charset=utf-8",
			body:        "<!DOCTYPE html><html><body>404 Not Found</body></html>",
		},
		{
			name:        "404 html body with text/plain content type is route unavailable not ErrNotFound",
			statusCode:  http.StatusNotFound,
			contentType: "text/plain",
			body:        "<html><body>404 Page</body></html>",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", tc.contentType)
				w.WriteHeader(tc.statusCode)
				_, _ = w.Write([]byte(tc.body))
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

			var out any
			err = c.DoJSON(context.Background(), http.MethodGet, "/api/v2/extendedAgent/skills/example", nil, &out)
			if !errors.Is(err, ErrRouteUnavailable) {
				t.Fatalf("err = %v, want errors.Is(err, ErrRouteUnavailable)", err)
			}
			if IsNotFound(err) {
				t.Fatalf("IsNotFound(%v) = true, want false for HTML response", err)
			}
		})
	}
}

func TestDiscoverAgentEndpoint(t *testing.T) {
	t.Parallel()

	var gotPath string
	var gotQuery string
	cred := &staticCredential{token: "arm-token"}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.RawQuery
		if r.Header.Get("Authorization") != "Bearer arm-token" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"properties":{"agentEndpoint":"https://my-agent.eastus2.azuresre.ai/"}}`))
	}))
	t.Cleanup(srv.Close)

	endpoint, err := DiscoverAgentEndpoint(context.Background(), ARMDiscoveryOptions{
		ARMEndpoint:       srv.URL,
		SubscriptionID:    "sub-123",
		ResourceGroupName: "rg-sre",
		AgentName:         "prod-agent",
		RetryBackoffs:     []time.Duration{time.Millisecond},
		Credential:        cred,
	})
	if err != nil {
		t.Fatalf("DiscoverAgentEndpoint() error: %v", err)
	}
	if endpoint != "https://my-agent.eastus2.azuresre.ai" {
		t.Fatalf("endpoint = %q, want https://my-agent.eastus2.azuresre.ai", endpoint)
	}
	wantPath := "/subscriptions/sub-123/resourceGroups/rg-sre/providers/Microsoft.App/agents/prod-agent"
	if gotPath != wantPath {
		t.Fatalf("ARM path = %q, want %q", gotPath, wantPath)
	}
	if gotQuery != "api-version=2026-07-01" {
		t.Fatalf("ARM query = %q, want api-version=2026-07-01", gotQuery)
	}
	if len(cred.lastScopes) != 1 || cred.lastScopes[0] != "https://management.azure.com/.default" {
		t.Fatalf("ARM scopes = %v, want [https://management.azure.com/.default]", cred.lastScopes)
	}
}

func TestClientAPIErrorCapturesRequestIDs(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("x-ms-request-id", "req-12345")
		w.Header().Set("x-ms-correlation-request-id", "corr-67890")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"bad input"}`))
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

	err = c.DoJSON(context.Background(), http.MethodGet, "/bad", nil, nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("err = %v, want *APIError", err)
	}
	if apiErr.RequestID != "req-12345" || apiErr.CorrelationRequestID != "corr-67890" {
		t.Fatalf("APIError IDs = (%q, %q), want (req-12345, corr-67890)", apiErr.RequestID, apiErr.CorrelationRequestID)
	}
	msg := apiErr.Error()
	if !strings.Contains(msg, "x-ms-request-id: req-12345") || !strings.Contains(msg, "x-ms-correlation-request-id: corr-67890") {
		t.Fatalf("APIError.Error() = %q, missing request IDs", msg)
	}
}
