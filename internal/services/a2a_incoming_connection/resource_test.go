// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package a2a_incoming_connection_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

func newMockA2AIncomingServer(t *testing.T) (*httptest.Server, *sync.Mutex, map[string]client.A2AIncomingConnectionEnvelope) {
	t.Helper()
	var mu sync.Mutex
	store := make(map[string]client.A2AIncomingConnectionEnvelope)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const base = "/api/v2/extendedAgent/a2aIncomingConnections"
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")

		if r.Method == http.MethodGet && r.URL.Path == base {
			vals := make([]client.A2AIncomingConnectionEnvelope, 0, len(store))
			for _, v := range store {
				vals = append(vals, v)
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"value": vals})
			return
		}
		if !strings.HasPrefix(r.URL.Path, base+"/") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		key := strings.TrimPrefix(r.URL.Path, base+"/")
		switch r.Method {
		case http.MethodGet:
			env, ok := store[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":{"code":"ResourceNotFound","message":"The incoming connection does not exist."}}`))
				return
			}
			_ = json.NewEncoder(w).Encode(env)
		case http.MethodPut:
			var req client.A2AIncomingConnectionEnvelope
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if req.Type != "A2AIncomingConnection" || req.Name != key {
				http.Error(w, "invalid envelope", http.StatusBadRequest)
				return
			}
			store[key] = req
			_ = json.NewEncoder(w).Encode(req)
		case http.MethodDelete:
			if _, ok := store[key]; !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			delete(store, key)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &mu, store
}

func TestA2AIncomingConnectionResource_Lifecycle(t *testing.T) {
	t.Parallel()

	srv, mu, store := newMockA2AIncomingServer(t)
	tenantID := "11111111-1111-1111-1111-111111111111"
	objectID := "22222222-2222-2222-2222-222222222222"
	expectedKey := tenantID + "_" + objectID
	userMI := "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/ops-rg/providers/Microsoft.ManagedIdentity/userAssignedIdentities/caller-mi"

	createCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
  preview  = true
}

resource "sreagent_a2a_incoming_connection" "test" {
  tenant_id           = %q
  object_id           = %q
  caller_display_name = "Orchestrator Agent"
  managed_identity_reference = {
    type        = "userAssigned"
    resource_id = %q
  }
}
`, srv.URL, tenantID, objectID, userMI)

	updateCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
  preview  = true
}

resource "sreagent_a2a_incoming_connection" "test" {
  tenant_id           = %q
  object_id           = %q
  handler             = "triage-agent"
  caller_display_name = "Updated Orchestrator"
  enabled             = false
}

data "sreagent_a2a_incoming_connection" "single" {
  name = sreagent_a2a_incoming_connection.test.name
}

data "sreagent_a2a_incoming_connections" "all" {
  depends_on = [sreagent_a2a_incoming_connection.test]
}
`, srv.URL, tenantID, objectID)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: createCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_a2a_incoming_connection.test", "name", expectedKey),
					resource.TestCheckResourceAttr("sreagent_a2a_incoming_connection.test", "tenant_id", tenantID),
					resource.TestCheckResourceAttr("sreagent_a2a_incoming_connection.test", "object_id", objectID),
					resource.TestCheckResourceAttr("sreagent_a2a_incoming_connection.test", "handler", "SREAgent"),
					resource.TestCheckResourceAttr("sreagent_a2a_incoming_connection.test", "caller_display_name", "Orchestrator Agent"),
					resource.TestCheckResourceAttr("sreagent_a2a_incoming_connection.test", "enabled", "true"),
					resource.TestCheckResourceAttr("sreagent_a2a_incoming_connection.test", "managed_identity_reference.type", "userAssigned"),
					resource.TestCheckResourceAttr("sreagent_a2a_incoming_connection.test", "managed_identity_reference.resource_id", userMI),
				),
			},
			contract.EmptyPlanStep(createCfg),
			contract.ExpectActionStep(updateCfg, "sreagent_a2a_incoming_connection.test", plancheck.ResourceActionUpdate,
				resource.TestCheckResourceAttr("sreagent_a2a_incoming_connection.test", "handler", "triage-agent"),
				resource.TestCheckResourceAttr("sreagent_a2a_incoming_connection.test", "enabled", "false"),
				resource.TestCheckNoResourceAttr("sreagent_a2a_incoming_connection.test", "managed_identity_reference.type"),
				resource.TestCheckResourceAttr("data.sreagent_a2a_incoming_connection.single", "name", expectedKey),
				resource.TestCheckResourceAttr("data.sreagent_a2a_incoming_connection.single", "handler", "triage-agent"),
				resource.TestCheckResourceAttr("data.sreagent_a2a_incoming_connections.all", "a2a_incoming_connections.#", "1"),
				resource.TestCheckResourceAttr("data.sreagent_a2a_incoming_connections.all", "a2a_incoming_connections.0.name", expectedKey),
			),
			contract.EmptyPlanStep(updateCfg),
			{
				ResourceName:                         "sreagent_a2a_incoming_connection.test",
				ImportState:                          true,
				ImportStateId:                        expectedKey,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "name",
			},
		},
	})

	mu.Lock()
	remaining := len(store)
	mu.Unlock()
	if remaining != 0 {
		t.Fatalf("expected 0 remaining incoming connections after destroy, got %d", remaining)
	}
}

func TestA2AIncomingConnectionResource_ValidationErrors(t *testing.T) {
	t.Parallel()

	srv, _, _ := newMockA2AIncomingServer(t)

	badMICfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
  preview  = true
}

resource "sreagent_a2a_incoming_connection" "bad" {
  tenant_id = "11111111-1111-1111-1111-111111111111"
  object_id = "22222222-2222-2222-2222-222222222222"
  managed_identity_reference = {
    type        = "userAssigned"
    resource_id = "/subscriptions/11111111-1111-1111-1111-111111111111/resourceGroups/rg/providers/Microsoft.App/agents/not-an-mi"
  }
}
`, srv.URL)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      badMICfg,
				ExpectError: regexp.MustCompile(`Microsoft\.ManagedIdentity/userAssignedIdentities`),
			},
		},
	})
}

func TestA2AIncomingConnection_PreviewGateRefusesWithoutHTTPCalls(t *testing.T) {
	t.Parallel()

	var httpCalls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		httpCalls.Add(1)
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	cases := []struct {
		name      string
		config    string
		wantError string
	}{
		{
			name: "resource refused at plan time when preview omitted",
			config: fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_a2a_incoming_connection" "gated" {
  tenant_id = "11111111-1111-1111-1111-111111111111"
  object_id = "22222222-2222-2222-2222-222222222222"
}
`, srv.URL),
			wantError: `sreagent_a2a_incoming_connection is a preview resource and requires\s+preview\s*=\s*true`,
		},
		{
			name: "singular data source refused at plan time when preview omitted",
			config: fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

data "sreagent_a2a_incoming_connection" "gated" {
  name = "11111111-1111-1111-1111-111111111111_22222222-2222-2222-2222-222222222222"
}
`, srv.URL),
			wantError: `data\.sreagent_a2a_incoming_connection is a preview data source and requires\s+preview\s*=\s*true`,
		},
		{
			name: "list data source refused at plan time when preview omitted",
			config: fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

data "sreagent_a2a_incoming_connections" "gated" {}
`, srv.URL),
			wantError: `data\.sreagent_a2a_incoming_connections is a preview data source and requires\s+preview\s*=\s*true`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: providertest.ProviderFactories(),
				Steps: []resource.TestStep{
					{
						Config:      tc.config,
						PlanOnly:    true,
						ExpectError: regexp.MustCompile(tc.wantError),
					},
				},
			})
		})
	}

	if got := httpCalls.Load(); got != 0 {
		t.Fatalf("expected 0 HTTP calls when preview = false, got %d", got)
	}
}

func TestA2AIncomingConnection_DestroyAllowedWhenPreviewDisabled(t *testing.T) {
	t.Parallel()

	srv, mu, store := newMockA2AIncomingServer(t)
	tenantID := "11111111-1111-1111-1111-111111111111"
	objectID := "22222222-2222-2222-2222-222222222222"

	createCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
  preview  = true
}

resource "sreagent_a2a_incoming_connection" "test" {
  tenant_id           = %q
  object_id           = %q
  caller_display_name = "Initial"
}
`, srv.URL, tenantID, objectID)

	updatePreviewFalseCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
  preview  = false
}

resource "sreagent_a2a_incoming_connection" "test" {
  tenant_id           = %q
  object_id           = %q
  caller_display_name = "Blocked Update"
}
`, srv.URL, tenantID, objectID)

	destroyPreviewFalseCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
  preview  = false
}

resource "sreagent_a2a_incoming_connection" "test" {
  tenant_id           = %q
  object_id           = %q
  caller_display_name = "Initial"
}
`, srv.URL, tenantID, objectID)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: createCfg,
				Check:  resource.TestCheckResourceAttr("sreagent_a2a_incoming_connection.test", "caller_display_name", "Initial"),
			},
			{
				Config:      updatePreviewFalseCfg,
				ExpectError: regexp.MustCompile(`sreagent_a2a_incoming_connection is a preview resource and requires\s+preview\s*=\s*true`),
			},
			{
				Config:  destroyPreviewFalseCfg,
				Destroy: true,
			},
		},
	})

	mu.Lock()
	remaining := len(store)
	mu.Unlock()
	if remaining != 0 {
		t.Fatalf("expected 0 remaining connections after destroy with preview=false, got %d", remaining)
	}
}

func TestA2AIncomingConnection_Empty404FeatureDisabledHint(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNotFound)
	}))
	t.Cleanup(srv.Close)

	createCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
  preview  = true
}

resource "sreagent_a2a_incoming_connection" "test" {
  tenant_id = "11111111-1111-1111-1111-111111111111"
  object_id = "22222222-2222-2222-2222-222222222222"
}
`, srv.URL)

	dsSingleCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
  preview  = true
}

data "sreagent_a2a_incoming_connection" "single" {
  name = "11111111-1111-1111-1111-111111111111_22222222-2222-2222-2222-222222222222"
}
`, srv.URL)

	dsListCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
  preview  = true
}

data "sreagent_a2a_incoming_connections" "all" {}
`, srv.URL)

	hintPattern := regexp.MustCompile(`Agent-to-Agent\s+\(A2A\)\s+is\s+enabled\s+on\s+the\s+target\s+SRE\s+Agent\s+instance`)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      createCfg,
				ExpectError: hintPattern,
			},
			{
				Config:      dsSingleCfg,
				ExpectError: hintPattern,
			},
			{
				Config:      dsListCfg,
				ExpectError: hintPattern,
			},
		},
	})
}

func TestA2AIncomingConnection_Empty404OnReadRemovesState(t *testing.T) {
	t.Parallel()

	var empty404 atomic.Bool
	var mu sync.Mutex
	store := make(map[string]client.A2AIncomingConnectionEnvelope)
	const base = "/api/v2/extendedAgent/a2aIncomingConnections"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if empty404.Load() && r.Method == http.MethodGet {
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusNotFound)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		key := strings.TrimPrefix(r.URL.Path, base+"/")
		switch r.Method {
		case http.MethodGet:
			env, ok := store[key]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":{"code":"ResourceNotFound"}}`))
				return
			}
			_ = json.NewEncoder(w).Encode(env)
		case http.MethodPut:
			var req client.A2AIncomingConnectionEnvelope
			_ = json.NewDecoder(r.Body).Decode(&req)
			store[key] = req
			_ = json.NewEncoder(w).Encode(req)
		case http.MethodDelete:
			delete(store, key)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(srv.Close)

	cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
  preview  = true
}

resource "sreagent_a2a_incoming_connection" "test" {
  tenant_id = "11111111-1111-1111-1111-111111111111"
  object_id = "22222222-2222-2222-2222-222222222222"
}
`, srv.URL)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check:  resource.TestCheckResourceAttr("sreagent_a2a_incoming_connection.test", "enabled", "true"),
			},
			{
				PreConfig:          func() { empty404.Store(true) },
				Config:             cfg,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				PreConfig: func() { empty404.Store(false) },
				Config:    cfg,
				Destroy:   true,
			},
		},
	})
}
