// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func newMCPTestClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	c, err := New(Options{
		Endpoint:      srv.URL,
		TokenScope:    "https://azuresre.dev/.default",
		RetryBackoffs: []time.Duration{},
		Credential:    &staticCredential{token: "t"},
	})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestMCPServersClient_UpdateKeepsUnmodeledSettingsAndDropsHeaders(t *testing.T) {
	t.Parallel()

	var gets atomic.Int32
	var sent map[string]any
	c := newMCPTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.Method == http.MethodGet {
			gets.Add(1)
		}
		if r.Method == http.MethodPut {
			var body struct {
				Properties struct {
					ExtendedProperties map[string]any `json:"extendedProperties"`
					Extra              string         `json:"extra"`
					ETag               string         `json:"etag"`
				} `json:"properties"`
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			if body.Properties.Extra != "keep" || body.Properties.ETag != "" {
				t.Error("PUT must preserve unmodeled properties and omit read-only metadata")
			}
			sent = body.Properties.ExtendedProperties
		}
		_, _ = w.Write([]byte(`{"name":"docs","type":"AgentConnector","properties":{"dataConnectorType":"Mcp","source":"Agent","extra":"keep","etag":"omit","extendedProperties":{
			"type":null,"endpoint":null,"authType":"CustomHeaders","X-Old-Key":null,"customHeaders":null,"selectedTools":["a"],"partnerType":null,"requireApprovalTools":["a"]}}}`))
	})

	props := MCPServerProperties{ExtendedProperties: map[string]json.RawMessage{
		"type":      json.RawMessage(`"http"`),
		"endpoint":  json.RawMessage(`"https://mcp.example.com"`),
		"X-Api-Key": json.RawMessage(`"new"`),
	}}
	_, err := c.UpdateMCPServer(t.Context(), "docs", props)
	if err != nil {
		t.Fatal(err)
	}
	if props.Has("selectedTools") {
		t.Error("Update changed the caller's settings")
	}
	if got := gets.Load(); got != 1 {
		t.Errorf("GET calls before PUT = %d, want 1", got)
	}
	want := map[string]any{
		"type":          "http",
		"endpoint":      "https://mcp.example.com",
		"X-Api-Key":     "new",
		"customHeaders": nil,
		"selectedTools": []any{"a"},
		"partnerType":   nil,
	}
	if !reflect.DeepEqual(sent, want) {
		t.Fatalf("PUT extendedProperties = %v, want %v", sent, want)
	}
}

func TestMCPServersClient_RejectsOtherConnectorTypes(t *testing.T) {
	t.Parallel()

	c := newMCPTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected %s", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"name":"docs","type":"AgentConnector","properties":{"dataConnectorType":"KustoClient","extendedProperties":{}}}`))
	})

	if _, err := c.GetMCPServer(context.Background(), "docs"); err == nil || IsNotFound(err) || !strings.Contains(err.Error(), "KustoClient") {
		t.Errorf("Get error = %v, want one that names the connector type and isn't ErrNotFound", err)
	}
	if _, err := c.UpdateMCPServer(context.Background(), "docs", MCPServerProperties{}); err == nil {
		t.Error("Update replaced a connector of another type")
	}
	if _, err := c.CreateMCPServer(context.Background(), "docs", MCPServerProperties{}); !IsAlreadyExists(err) {
		t.Errorf("Create error = %v, want ErrAlreadyExists", err)
	}
	if err := c.DeleteMCPServer(context.Background(), "docs"); err == nil || !strings.Contains(err.Error(), "KustoClient") {
		t.Errorf("Delete error = %v, want connector type mismatch", err)
	}
}

func TestMCPServersClient_UpdateRejectsReplacedConnector(t *testing.T) {
	t.Parallel()

	var gets atomic.Int32
	c := newMCPTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected %s after connector replacement", r.Method)
		}
		w.Header().Set("Content-Type", "application/json")
		if gets.Add(1) == 1 {
			_, _ = w.Write([]byte(`{"name":"docs","properties":{"dataConnectorType":"Mcp"}}`))
			return
		}
		_, _ = w.Write([]byte(`{"name":"docs","properties":{"dataConnectorType":"KnowledgeFile"}}`))
	})
	if _, err := c.GetMCPServer(t.Context(), "docs"); err != nil {
		t.Fatal(err)
	}
	if _, err := c.UpdateMCPServer(context.Background(), "docs", MCPServerProperties{}); err == nil || !strings.Contains(err.Error(), "KnowledgeFile") {
		t.Errorf("Update error = %v, want connector type mismatch", err)
	}
}

func TestMCPServersClient_UpdateRequiresExistingConnector(t *testing.T) {
	t.Parallel()

	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"missing", http.StatusNotFound, `{"status":404}`},
		{"empty", http.StatusOK, " "},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			c := newMCPTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					t.Errorf("unexpected %s", r.Method)
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			_, err := c.UpdateMCPServer(t.Context(), "docs", MCPServerProperties{})
			if err == nil || IsNotFound(err) != (tc.status == http.StatusNotFound) || IsEmptyNotFound(err) {
				t.Fatalf("unexpected update error: %v", err)
			}
		})
	}
}

func TestMCPServersClient_RechecksOwnershipBeforeWrites(t *testing.T) {
	t.Parallel()

	for _, marker := range []string{
		`"source":"AgentSpace"`,
		`"workspacePath":"shared/docs"`,
		`"extendedProperties":{"sourcePluginInstallation":"contoso/docs"}`,
	} {
		t.Run(marker, func(t *testing.T) {
			t.Parallel()
			c := newMCPTestClient(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet {
					t.Errorf("unexpected %s for externally owned connector", r.Method)
					w.WriteHeader(http.StatusForbidden)
					return
				}
				_, _ = w.Write([]byte(`{"name":"docs","properties":{"dataConnectorType":"Mcp",` + marker + `}}`))
			})
			if _, err := c.UpdateMCPServer(t.Context(), "docs", MCPServerProperties{}); !errors.Is(err, ErrMCPServerExternallyOwned) {
				t.Errorf("Update error = %v, want external ownership error", err)
			}
			if err := c.DeleteMCPServer(t.Context(), "docs"); !errors.Is(err, ErrMCPServerExternallyOwned) {
				t.Errorf("Delete error = %v, want external ownership error", err)
			}
		})
	}
}

func TestMCPServersClient_RedactsAPIErrorBodies(t *testing.T) {
	t.Parallel()

	c := newMCPTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			switch r.URL.Path {
			case connectorsBasePath + "/create":
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"status":404}`))
				return
			case connectorsBasePath + "/update", connectorsBasePath + "/delete":
				_, _ = w.Write([]byte(`{"properties":{"dataConnectorType":"Mcp"}}`))
				return
			}
		}
		w.Header().Set("x-ms-request-id", "request-123")
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"detail":"invalid bearerToken: example-secret"}`))
	})
	ctx := t.Context()
	_, readErr := c.GetMCPServer(ctx, "read")
	_, createErr := c.CreateMCPServer(ctx, "create", MCPServerProperties{})
	_, updateErr := c.UpdateMCPServer(ctx, "update", MCPServerProperties{})
	deleteErr := c.DeleteMCPServer(ctx, "delete")
	for _, err := range []error{readErr, createErr, updateErr, deleteErr} {
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusBadRequest || !strings.Contains(err.Error(), "request-123") {
			t.Error("expected an API error with status and request ID")
		} else if strings.Contains(err.Error(), "example-secret") || strings.Contains(apiErr.Body, "example-secret") {
			t.Errorf("%s error exposed a credential", apiErr.Method)
		}
	}
}

func TestMCPServersClient_DeleteWaitsUntilGone(t *testing.T) {
	t.Parallel()

	var deleted atomic.Bool
	var gets atomic.Int32
	c := newMCPTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodDelete {
			deleted.Store(true)
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if deleted.Load() && gets.Add(1) > 1 {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"status":404}`))
			return
		}
		_, _ = w.Write([]byte(`{"name":"docs","properties":{"dataConnectorType":"Mcp","extendedProperties":{}}}`))
	})

	if err := c.DeleteMCPServer(context.Background(), "docs"); err != nil {
		t.Fatal(err)
	}
	if got := gets.Load(); got != 2 {
		t.Fatalf("GET calls after DELETE = %d, want 2", got)
	}
}

func TestMCPServerProperties_MaskedAndOwnedValues(t *testing.T) {
	t.Parallel()

	var props MCPServerProperties
	if err := json.Unmarshal([]byte(`{"dataConnectorType":"Mcp","source":"AgentSpace","extendedProperties":{
		"endpoint":null,"scopes":"read write","X-Api-Key":null,"X-Team":null,"requireApprovalTools":["*"],
		"sourcePluginInstallation":"contoso/plugin@1.0.0"}}`), &props); err != nil {
		t.Fatal(err)
	}
	if !props.Has("Endpoint") || props.Has("command") {
		t.Error("Has must report masked keys and ignore case")
	}
	headers := props.HeaderNames()
	slices.Sort(headers)
	if !slices.Equal(headers, []string{"X-Api-Key", "X-Team"}) {
		t.Errorf("HeaderNames = %v", headers)
	}
	if got := props.StringList("scopes"); !slices.Equal(got, []string{"read", "write"}) {
		t.Errorf("scopes = %v", got)
	}
	detail := strings.Join(props.Detail(), " ")
	if !strings.Contains(detail, "contoso/plugin") || !strings.Contains(detail, "AgentSpace") {
		t.Errorf("Detail = %q", detail)
	}
	if got := (MCPServerProperties{Source: "Agent"}).Detail(); len(got) != 0 {
		t.Errorf("Detail for an agent-owned connector = %v", got)
	}
}
