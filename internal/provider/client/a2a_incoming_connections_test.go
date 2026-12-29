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

func TestA2AIncomingConnectionsClient_CRUDAndSafety(t *testing.T) {
	t.Parallel()

	tenantID := "11111111-1111-1111-1111-111111111111"
	objectID := "22222222-2222-2222-2222-222222222222"
	key := A2ACallerKey(tenantID, objectID)
	if key != tenantID+"_"+objectID {
		t.Fatalf("A2ACallerKey = %q", key)
	}

	var mu sync.Mutex
	store := make(map[string]A2AIncomingConnectionEnvelope)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == a2aIncomingConnectionsBasePath:
			mu.Lock()
			vals := make([]A2AIncomingConnectionEnvelope, 0, len(store))
			for _, v := range store {
				vals = append(vals, v)
			}
			mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"value": vals})
		case r.URL.Path == a2aIncomingConnectionsBasePath+"/html404":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>not found</body></html>"))
		case r.URL.Path == a2aIncomingConnectionsBasePath+"/empty":
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusOK)
		case r.URL.Path == a2aIncomingConnectionsBasePath+"/"+key:
			mu.Lock()
			defer mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			switch r.Method {
			case http.MethodGet:
				env, ok := store[key]
				if !ok {
					w.WriteHeader(http.StatusNotFound)
					_, _ = w.Write([]byte(`{"error":{"code":"ResourceNotFound","message":"not found"}}`))
					return
				}
				_ = json.NewEncoder(w).Encode(env)
			case http.MethodPut:
				var req A2AIncomingConnectionEnvelope
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				if req.Type != a2aIncomingConnectionWireType || req.Name != key {
					http.Error(w, "invalid envelope", http.StatusBadRequest)
					return
				}
				store[key] = req
				_ = json.NewEncoder(w).Encode(req)
			case http.MethodDelete:
				if _, ok := store[key]; !ok {
					http.Error(w, `{"title":"Not Found","status":404}`, http.StatusNotFound)
					return
				}
				delete(store, key)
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

	if _, err := c.GetA2AIncomingConnection(ctx, "html404"); !errors.Is(err, ErrRouteUnavailable) || IsNotFound(err) {
		t.Fatalf("html404 err = %v, want ErrRouteUnavailable", err)
	}
	if _, err := c.GetA2AIncomingConnection(ctx, "empty"); err == nil || !strings.Contains(err.Error(), "empty response body") {
		t.Fatalf("empty err = %v, want empty response body error", err)
	}

	displayName := "Incident Orchestrator"
	created, err := c.CreateA2AIncomingConnection(ctx, key, A2AIncomingConnectionProperties{
		Caller: A2ACaller{
			TenantID: tenantID,
			ObjectID: objectID,
		},
		Handler:           "meta_agent",
		CallerDisplayName: &displayName,
		Enabled:           true,
	})
	if err != nil {
		t.Fatalf("CreateA2AIncomingConnection() err = %v", err)
	}
	if created.Name != key || !created.Properties.Enabled {
		t.Fatalf("unexpected created envelope: %+v", created)
	}

	if _, err := c.CreateA2AIncomingConnection(ctx, key, created.Properties); !IsAlreadyExists(err) {
		t.Fatalf("duplicate Create err = %v, want ErrAlreadyExists", err)
	}

	list, err := c.ListA2AIncomingConnections(ctx)
	if err != nil || len(list) != 1 || list[0].Name != key {
		t.Fatalf("ListA2AIncomingConnections() = %+v, err = %v", list, err)
	}

	updatedProps := created.Properties
	updatedProps.Enabled = false
	updated, err := c.UpdateA2AIncomingConnection(ctx, key, updatedProps)
	if err != nil || updated.Properties.Enabled {
		t.Fatalf("UpdateA2AIncomingConnection() = %+v, err = %v", updated, err)
	}

	if err := c.DeleteA2AIncomingConnection(ctx, key); err != nil {
		t.Fatalf("DeleteA2AIncomingConnection() err = %v", err)
	}
	if err := c.DeleteA2AIncomingConnection(ctx, key); err != nil {
		t.Fatalf("idempotent DeleteA2AIncomingConnection() err = %v", err)
	}
}
