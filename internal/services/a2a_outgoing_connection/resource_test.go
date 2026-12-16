// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package a2a_outgoing_connection_test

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

func newMockA2AOutgoingServer(t *testing.T) (*httptest.Server, *sync.Mutex, map[string]client.A2AOutgoingConnectionEnvelope) {
	t.Helper()
	var mu sync.Mutex
	store := make(map[string]client.A2AOutgoingConnectionEnvelope)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		const base = "/api/v2/extendedAgent/a2aOutgoingConnections"
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")

		if r.Method == http.MethodGet && r.URL.Path == base {
			vals := make([]client.A2AOutgoingConnectionEnvelope, 0, len(store))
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
		name := strings.TrimPrefix(r.URL.Path, base+"/")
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
			var req client.A2AOutgoingConnectionEnvelope
			if err := dec.Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if req.Type != "A2AOutgoingConnection" || req.Name != name || req.Properties.Name != name {
				http.Error(w, "invalid envelope", http.StatusBadRequest)
				return
			}
			if existing, ok := store[name]; ok && existing.Properties.AgentCardURL != req.Properties.AgentCardURL {
				http.Error(w, "The connection protocol and Agent Card URL are immutable.", http.StatusBadRequest)
				return
			}
			store[name] = req
			_ = json.NewEncoder(w).Encode(req)
		case http.MethodDelete:
			if _, ok := store[name]; !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			delete(store, name)
			w.WriteHeader(http.StatusNoContent)
		default:
			w.WriteHeader(http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &mu, store
}

func TestA2AOutgoingConnectionResource_LifecycleAndReplace(t *testing.T) {
	t.Parallel()

	srv, mu, store := newMockA2AOutgoingServer(t)

	createCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
  preview  = true
}

resource "sreagent_a2a_outgoing_connection" "test" {
  name           = "peer-agent"
  description    = "Remote reliability agent"
  agent_card_url = "https://peer-one.swedencentral.azuresre.ai/.well-known/agent-card.json"

  managed_identity = {
    type  = "client_id"
    value = "33333333-3333-3333-3333-333333333333"
  }
}
`, srv.URL)

	updateCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
  preview  = true
}

resource "sreagent_a2a_outgoing_connection" "test" {
  name           = "peer-agent"
  description    = "Updated remote reliability agent"
  agent_card_url = "https://peer-one.swedencentral.azuresre.ai/.well-known/agent-card.json"
  enabled        = false
}

data "sreagent_a2a_outgoing_connection" "single" {
  name = sreagent_a2a_outgoing_connection.test.name
}

data "sreagent_a2a_outgoing_connections" "all" {
  depends_on = [sreagent_a2a_outgoing_connection.test]
}
`, srv.URL)

	replaceURLCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
  preview  = true
}

resource "sreagent_a2a_outgoing_connection" "test" {
  name           = "peer-agent"
  description    = "Updated remote reliability agent"
  agent_card_url = "https://peer-two.swedencentral.azuresre.ai/.well-known/agent-card.json"
  enabled        = true
}
`, srv.URL)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: createCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_a2a_outgoing_connection.test", "name", "peer-agent"),
					resource.TestCheckResourceAttr("sreagent_a2a_outgoing_connection.test", "enabled", "true"),
					resource.TestCheckResourceAttr("sreagent_a2a_outgoing_connection.test", "managed_identity.type", "client_id"),
					resource.TestCheckResourceAttr("sreagent_a2a_outgoing_connection.test", "managed_identity.value", "33333333-3333-3333-3333-333333333333"),
				),
			},
			contract.EmptyPlanStep(createCfg),
			contract.ExpectActionStep(updateCfg, "sreagent_a2a_outgoing_connection.test", plancheck.ResourceActionUpdate,
				resource.TestCheckResourceAttr("sreagent_a2a_outgoing_connection.test", "description", "Updated remote reliability agent"),
				resource.TestCheckResourceAttr("sreagent_a2a_outgoing_connection.test", "enabled", "false"),
				resource.TestCheckNoResourceAttr("sreagent_a2a_outgoing_connection.test", "managed_identity.type"),
				resource.TestCheckResourceAttr("data.sreagent_a2a_outgoing_connection.single", "name", "peer-agent"),
				resource.TestCheckResourceAttr("data.sreagent_a2a_outgoing_connections.all", "a2a_outgoing_connections.#", "1"),
			),
			contract.EmptyPlanStep(updateCfg),
			contract.ExpectActionStep(replaceURLCfg, "sreagent_a2a_outgoing_connection.test", plancheck.ResourceActionDestroyBeforeCreate,
				resource.TestCheckResourceAttr("sreagent_a2a_outgoing_connection.test", "agent_card_url", "https://peer-two.swedencentral.azuresre.ai/.well-known/agent-card.json"),
			),
			{
				ResourceName:                         "sreagent_a2a_outgoing_connection.test",
				ImportState:                          true,
				ImportStateId:                        "peer-agent",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "name",
			},
		},
	})

	mu.Lock()
	remaining := len(store)
	mu.Unlock()
	if remaining != 0 {
		t.Fatalf("expected 0 remaining outgoing connections after destroy, got %d", remaining)
	}
}

func TestA2AOutgoingConnection_PreviewGateRefusesWithoutHTTPCalls(t *testing.T) {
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

resource "sreagent_a2a_outgoing_connection" "gated" {
  name           = "peer-agent"
  description    = "Remote reliability agent"
  agent_card_url = "https://peer-one.swedencentral.azuresre.ai/.well-known/agent-card.json"
}
`, srv.URL),
			wantError: `sreagent_a2a_outgoing_connection is a preview resource and requires\s+preview\s*=\s*true`,
		},
		{
			name: "singular data source refused at plan time when preview omitted",
			config: fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

data "sreagent_a2a_outgoing_connection" "gated" {
  name = "peer-agent"
}
`, srv.URL),
			wantError: `data\.sreagent_a2a_outgoing_connection is a preview data source and requires\s+preview\s*=\s*true`,
		},
		{
			name: "list data source refused at plan time when preview omitted",
			config: fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

data "sreagent_a2a_outgoing_connections" "gated" {}
`, srv.URL),
			wantError: `data\.sreagent_a2a_outgoing_connections is a preview data source and requires\s+preview\s*=\s*true`,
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

func TestA2AOutgoingConnection_DestroyAllowedWhenPreviewDisabled(t *testing.T) {
	t.Parallel()

	srv, mu, store := newMockA2AOutgoingServer(t)

	createCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
  preview  = true
}

resource "sreagent_a2a_outgoing_connection" "test" {
  name           = "peer-agent"
  description    = "Initial description"
  agent_card_url = "https://peer-one.swedencentral.azuresre.ai/.well-known/agent-card.json"
}
`, srv.URL)

	updatePreviewFalseCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
  preview  = false
}

resource "sreagent_a2a_outgoing_connection" "test" {
  name           = "peer-agent"
  description    = "Blocked update"
  agent_card_url = "https://peer-one.swedencentral.azuresre.ai/.well-known/agent-card.json"
}
`, srv.URL)

	destroyPreviewFalseCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
  preview  = false
}

resource "sreagent_a2a_outgoing_connection" "test" {
  name           = "peer-agent"
  description    = "Initial description"
  agent_card_url = "https://peer-one.swedencentral.azuresre.ai/.well-known/agent-card.json"
}
`, srv.URL)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: createCfg,
				Check:  resource.TestCheckResourceAttr("sreagent_a2a_outgoing_connection.test", "description", "Initial description"),
			},
			{
				Config:      updatePreviewFalseCfg,
				ExpectError: regexp.MustCompile(`sreagent_a2a_outgoing_connection is a preview resource and requires\s+preview\s*=\s*true`),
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
		t.Fatalf("expected 0 remaining outgoing connections after destroy with preview=false, got %d", remaining)
	}
}

func TestA2AOutgoingConnection_Empty404FeatureDisabledHint(t *testing.T) {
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

resource "sreagent_a2a_outgoing_connection" "test" {
  name           = "peer-agent"
  description    = "Remote reliability agent"
  agent_card_url = "https://peer-one.swedencentral.azuresre.ai/.well-known/agent-card.json"
}
`, srv.URL)

	dsSingleCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
  preview  = true
}

data "sreagent_a2a_outgoing_connection" "single" {
  name = "peer-agent"
}
`, srv.URL)

	dsListCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
  preview  = true
}

data "sreagent_a2a_outgoing_connections" "all" {}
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

func TestA2AOutgoingConnection_Empty404OnReadRemovesState(t *testing.T) {
	t.Parallel()

	var empty404 atomic.Bool
	var mu sync.Mutex
	store := make(map[string]client.A2AOutgoingConnectionEnvelope)
	const base = "/api/v2/extendedAgent/a2aOutgoingConnections"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if empty404.Load() && r.Method == http.MethodGet {
			w.Header().Set("Cache-Control", "no-store")
			w.WriteHeader(http.StatusNotFound)
			return
		}
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		name := strings.TrimPrefix(r.URL.Path, base+"/")
		switch r.Method {
		case http.MethodGet:
			env, ok := store[name]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"error":{"code":"ResourceNotFound"}}`))
				return
			}
			_ = json.NewEncoder(w).Encode(env)
		case http.MethodPut:
			var req client.A2AOutgoingConnectionEnvelope
			_ = json.NewDecoder(r.Body).Decode(&req)
			store[name] = req
			_ = json.NewEncoder(w).Encode(req)
		case http.MethodDelete:
			delete(store, name)
			w.WriteHeader(http.StatusNoContent)
		}
	}))
	t.Cleanup(srv.Close)

	cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
  preview  = true
}

resource "sreagent_a2a_outgoing_connection" "test" {
  name           = "peer-agent"
  description    = "Remote reliability agent"
  agent_card_url = "https://peer-one.swedencentral.azuresre.ai/.well-known/agent-card.json"
}
`, srv.URL)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check:  resource.TestCheckResourceAttr("sreagent_a2a_outgoing_connection.test", "enabled", "true"),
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
