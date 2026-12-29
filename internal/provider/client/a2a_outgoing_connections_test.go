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
	"sync"
	"testing"
)

func TestA2AOutgoingConnectionsClient_CRUDAndStrictJSON(t *testing.T) {
	t.Parallel()

	var mu sync.Mutex
	store := make(map[string]A2AOutgoingConnectionEnvelope)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == a2aOutgoingConnectionsBasePath:
			mu.Lock()
			vals := make([]A2AOutgoingConnectionEnvelope, 0, len(store))
			for _, v := range store {
				vals = append(vals, v)
			}
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"value": vals})
		case r.URL.Path == a2aOutgoingConnectionsBasePath+"/html404":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>not found</body></html>"))
		case r.URL.Path == a2aOutgoingConnectionsBasePath+"/empty":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
		case strings.HasPrefix(r.URL.Path, a2aOutgoingConnectionsBasePath+"/"):
			name := strings.TrimPrefix(r.URL.Path, a2aOutgoingConnectionsBasePath+"/")
			mu.Lock()
			defer mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			switch r.Method {
			case http.MethodGet:
				env, ok := store[name]
				if !ok {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte(`{"error":{"code":"ResourceNotFound","message":"not found"}}`))
					return
				}
				_ = json.NewEncoder(w).Encode(env)
			case http.MethodPut:
				dec := json.NewDecoder(r.Body)
				dec.DisallowUnknownFields()
				var req A2AOutgoingConnectionEnvelope
				if err := dec.Decode(&req); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				if req.Type != a2aOutgoingConnectionWireType || req.Name != name || req.Properties.Name != name {
					http.Error(w, "invalid envelope", http.StatusBadRequest)
					return
				}
				if req.Properties.Authentication == nil || req.Properties.Authentication.Kind != A2AOutgoingAuthKindManagedIdentity {
					http.Error(w, "invalid authentication", http.StatusBadRequest)
					return
				}
				store[name] = req
				_ = json.NewEncoder(w).Encode(req)
			case http.MethodDelete:
				if _, ok := store[name]; !ok {
					http.Error(w, `{"title":"Not Found","status":404}`, http.StatusNotFound)
					return
				}
				delete(store, name)
				w.WriteHeader(http.StatusNoContent)
			default:
				w.WriteHeader(http.StatusMethodNotAllowed)
			}
		default:
			http.Error(w, `{"title":"Not Found","status":404}`, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	c := mustTestClient(t, srv.URL)
	ctx := context.Background()

	if _, err := c.GetA2AOutgoingConnection(ctx, "html404"); !errors.Is(err, ErrRouteUnavailable) || IsNotFound(err) {
		t.Fatalf("html404 err = %v, want ErrRouteUnavailable", err)
	}
	if _, err := c.GetA2AOutgoingConnection(ctx, "empty"); err == nil || !strings.Contains(err.Error(), "empty response body") {
		t.Fatalf("empty err = %v, want empty response body error", err)
	}

	created, err := c.CreateA2AOutgoingConnection(ctx, "peer-agent", A2AOutgoingConnectionProperties{
		Description:  "Peer reliability agent",
		AgentCardURL: "https://peer.swedencentral.azuresre.ai/.well-known/agent-card.json",
		Enabled:      true,
		Authentication: &A2AOutgoingConnectionAuthentication{
			Kind: A2AOutgoingAuthKindManagedIdentity,
			Identity: &A2AManagedIdentitySelector{
				Type:  "client_id",
				Value: "33333333-3333-3333-3333-333333333333",
			},
		},
	})
	if err != nil {
		t.Fatalf("CreateA2AOutgoingConnection() err = %v", err)
	}
	if created.Name != "peer-agent" || created.Properties.Authentication.Identity == nil {
		t.Fatalf("unexpected created envelope: %+v", created)
	}

	if _, err := c.CreateA2AOutgoingConnection(ctx, "peer-agent", created.Properties); !IsAlreadyExists(err) {
		t.Fatalf("duplicate Create err = %v, want ErrAlreadyExists", err)
	}

	list, err := c.ListA2AOutgoingConnections(ctx)
	if err != nil || len(list) != 1 || list[0].Name != "peer-agent" {
		t.Fatalf("ListA2AOutgoingConnections() = %+v, err = %v", list, err)
	}

	updated, err := c.UpdateA2AOutgoingConnection(ctx, "peer-agent", A2AOutgoingConnectionProperties{
		Description:  "Updated peer agent",
		AgentCardURL: created.Properties.AgentCardURL,
		Enabled:      false,
	})
	if err != nil || updated.Properties.Enabled || updated.Properties.Authentication.Identity != nil {
		t.Fatalf("UpdateA2AOutgoingConnection() = %+v, err = %v", updated, err)
	}

	if err := c.DeleteA2AOutgoingConnection(ctx, "peer-agent"); err != nil {
		t.Fatalf("DeleteA2AOutgoingConnection() err = %v", err)
	}
	if err := c.DeleteA2AOutgoingConnection(ctx, "peer-agent"); err != nil {
		t.Fatalf("idempotent DeleteA2AOutgoingConnection() err = %v", err)
	}
}
