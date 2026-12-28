// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package kusto_tool_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/kusto_tool"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

type mockToolRecord struct {
	Name       string
	Type       string
	Properties map[string]any
}

type mockToolServer struct {
	mu               sync.Mutex
	tools            map[string]mockToolRecord // keyed by lowercase name to match case-insensitive server lookup
	putCount         int
	deleteCount      int
	failNext502      int
	returnHTMLStatus int
	lastPutProps     map[string]any
	swapAfterGet     map[string]map[string]any // swaps stored properties after the next GET of that tool
	server           *httptest.Server
}

func newMockToolServer(t *testing.T) *mockToolServer {
	t.Helper()
	m := &mockToolServer{
		tools:        make(map[string]mockToolRecord),
		swapAfterGet: make(map[string]map[string]any),
	}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockToolServer) url() string { return m.server.URL }

func (m *mockToolServer) seedRaw(name string, props map[string]any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	copied := cloneMap(props)
	applyServerDefaults(copied)
	m.tools[strings.ToLower(name)] = mockToolRecord{
		Name:       name,
		Type:       "ExtendedAgentTool",
		Properties: copied,
	}
}

func (m *mockToolServer) get(name string) (mockToolRecord, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	rec, ok := m.tools[strings.ToLower(name)]
	return rec, ok
}

func (m *mockToolServer) remove(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.tools, strings.ToLower(name))
}

func (m *mockToolServer) puts() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.putCount
}

func (m *mockToolServer) deletes() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.deleteCount
}

func (m *mockToolServer) setFailNext502(n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failNext502 = n
}

func (m *mockToolServer) setReturnHTMLStatus(status int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.returnHTMLStatus = status
}

func (m *mockToolServer) setSwapAfterNextGet(name string, nextProps map[string]any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.swapAfterGet[strings.ToLower(name)] = cloneMap(nextProps)
}

func (m *mockToolServer) lastPutProperties() map[string]any {
	m.mu.Lock()
	defer m.mu.Unlock()
	return cloneMap(m.lastPutProps)
}

func applyServerDefaults(props map[string]any) {
	if _, ok := props["description"]; !ok || props["description"] == nil {
		props["description"] = ""
	}
	if _, ok := props["parameters"]; !ok || props["parameters"] == nil {
		props["parameters"] = []any{}
	}
	if _, ok := props["toolMode"]; !ok || props["toolMode"] == nil || props["toolMode"] == "" {
		props["toolMode"] = "Auto"
	}
	if props["type"] == client.ToolTypeKusto {
		if _, ok := props["mode"]; !ok || props["mode"] == nil || props["mode"] == "" {
			props["mode"] = "Function"
		}
		for _, nullableKey := range []string{"function", "file", "clusterHint", "regionalClusterGroups", "clusterUri", "displayOptions", "connector", "attributes"} {
			if _, ok := props[nullableKey]; !ok {
				props[nullableKey] = nil
			}
		}
	}
}

func cloneMap(in map[string]any) map[string]any {
	if in == nil {
		return nil
	}
	raw, _ := json.Marshal(in)
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	return out
}

func (m *mockToolServer) handle(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer mock-sre-token" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	m.mu.Lock()
	if m.failNext502 > 0 {
		m.failNext502--
		m.mu.Unlock()
		http.Error(w, "bad gateway", http.StatusBadGateway)
		return
	}
	if m.returnHTMLStatus != 0 {
		status := m.returnHTMLStatus
		m.mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, "<!DOCTYPE html><html><body>HTML %d fallback</body></html>", status)
		return
	}
	m.mu.Unlock()

	const prefix = "/api/v2/extendedAgent/tools"
	if r.URL.Path == prefix && r.Method == http.MethodGet {
		m.mu.Lock()
		items := make([]map[string]any, 0, len(m.tools))
		for _, rec := range m.tools {
			items = append(items, map[string]any{
				"name":       rec.Name,
				"type":       rec.Type,
				"properties": rec.Properties,
			})
		}
		m.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"value":    items,
			"nextLink": nil,
		})
		return
	}

	if !strings.HasPrefix(r.URL.Path, prefix+"/") {
		http.NotFound(w, r)
		return
	}

	name := strings.TrimPrefix(r.URL.Path, prefix+"/")
	key := strings.ToLower(name)

	switch r.Method {
	case http.MethodGet:
		m.mu.Lock()
		rec, ok := m.tools[key]
		if ok {
			if nextProps, hasSwap := m.swapAfterGet[key]; hasSwap {
				delete(m.swapAfterGet, key)
				applyServerDefaults(nextProps)
				m.tools[key] = mockToolRecord{
					Name:       rec.Name,
					Type:       "ExtendedAgentTool",
					Properties: nextProps,
				}
			}
		}
		m.mu.Unlock()
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"name":       rec.Name,
			"type":       rec.Type,
			"properties": rec.Properties,
		})

	case http.MethodPut:
		var payload struct {
			Name       string         `json:"name"`
			Type       string         `json:"type"`
			Properties map[string]any `json:"properties"`
		}
		if err := json.NewDecoder(r.Body).Decode(&payload); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		storedProps := cloneMap(payload.Properties)
		applyServerDefaults(storedProps)
		rec := mockToolRecord{
			Name:       name,
			Type:       "ExtendedAgentTool",
			Properties: storedProps,
		}

		m.mu.Lock()
		m.lastPutProps = cloneMap(payload.Properties)
		m.tools[key] = rec
		m.putCount++
		m.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"name":       rec.Name,
			"type":       rec.Type,
			"properties": rec.Properties,
		})

	case http.MethodDelete:
		m.mu.Lock()
		_, existed := m.tools[key]
		delete(m.tools, key)
		m.deleteCount++
		m.mu.Unlock()
		if !existed {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusAccepted)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func testProviderFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return providertest.ProviderFactories(kusto_tool.NewResource, kusto_tool.NewDataSource)
}

func providerBlock(endpoint string) string {
	return providertest.ProviderBlock(endpoint)
}

func TestUnit_KustoToolResource_FullLifecycleContract(t *testing.T) {
	t.Parallel()

	srv := newMockToolServer(t)

	createCfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "errors" {
  name      = "recent-service-errors"
  connector = "telemetry-kusto"
  database  = "ServiceTelemetry"
  query     = "ServiceLogs | where Level == 'Error' | take 20"
}
`

	updateCfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "errors" {
  name        = "recent-service-errors"
  description = "Query recent errors for a specific service."
  connector   = "telemetry-kusto"
  cluster_uri = "https://telemetry.eastus2.kusto.windows.net"
  database    = "ServiceTelemetry"
  query       = "ServiceLogs | where Service == '{service}' and Level == 'Error' | take {limit}"
  tool_mode   = "Manual"

  parameters = {
    service = {
      description = "Service name."
      required    = true
    }
    limit = {
      type        = "integer"
      description = "Maximum rows to return."
    }
  }
}
`

	replaceCfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "errors" {
  name        = "recent-service-errors-v2"
  description = "Replaced Kusto error query."
  connector   = "telemetry-kusto-v2"
  database    = "ServiceTelemetryV2"
  query       = "ServiceLogsV2 | take 5"
}
`

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		ProtoV6ProviderFactories: testProviderFactories(),
		ResourceAddress:          "sreagent_kusto_tool.errors",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "name", "recent-service-errors"),
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "connector", "telemetry-kusto"),
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "database", "ServiceTelemetry"),
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "query", "ServiceLogs | where Level == 'Error' | take 20"),
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "tool_mode", "Auto"),
			resource.TestCheckNoResourceAttr("sreagent_kusto_tool.errors", "description"),
			resource.TestCheckNoResourceAttr("sreagent_kusto_tool.errors", "cluster_uri"),
			resource.TestCheckNoResourceAttr("sreagent_kusto_tool.errors", "parameters.%"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "name", "recent-service-errors"),
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "description", "Query recent errors for a specific service."),
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "connector", "telemetry-kusto"),
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "cluster_uri", "https://telemetry.eastus2.kusto.windows.net"),
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "database", "ServiceTelemetry"),
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "query", "ServiceLogs | where Service == '{service}' and Level == 'Error' | take {limit}"),
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "tool_mode", "Manual"),
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "parameters.%", "2"),
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "parameters.service.type", "string"),
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "parameters.service.description", "Service name."),
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "parameters.service.required", "true"),
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "parameters.limit.type", "integer"),
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "parameters.limit.description", "Maximum rows to return."),
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "parameters.limit.required", "false"),
		},
		ImportStateID:                        "recent-service-errors",
		ImportStateVerifyIdentifierAttribute: "name",
		MutateOutOfBand: func() {
			srv.seedRaw("recent-service-errors", map[string]any{
				"type":        client.ToolTypeKusto,
				"description": "Drifted out of band",
				"connector":   "drifted-connector",
				"database":    "DriftedDB",
				"query":       "DriftedTable | take 1",
				"toolMode":    "Auto",
			})
		},
		DeleteOutOfBand: func() {
			srv.remove("recent-service-errors")
		},
		ReplaceConfig: replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "name", "recent-service-errors-v2"),
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "connector", "telemetry-kusto-v2"),
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "database", "ServiceTelemetryV2"),
			resource.TestCheckResourceAttr("sreagent_kusto_tool.errors", "tool_mode", "Auto"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			for _, n := range []string{"recent-service-errors", "recent-service-errors-v2"} {
				if _, ok := srv.get(n); ok {
					return fmt.Errorf("kusto tool %q still exists after destroy", n)
				}
			}
			return nil
		},
	})
}

func TestUnit_KustoToolResource_PreFlightAndUnmodeledPreservation(t *testing.T) {
	t.Parallel()

	srv := newMockToolServer(t)

	// Seed an existing LinkTool occupying the same name namespace.
	srv.seedRaw("shared-name", map[string]any{
		"type":     client.ToolTypeLink,
		"template": "https://docs.contoso.com/shared",
	})

	dupCfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "dup" {
  name     = "shared-name"
  database = "ServiceTelemetry"
  query    = "ServiceLogs | take 1"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			contract.ExpectErrorStep(dupCfg, regexp.MustCompile(`Tool Already Exists`)),
		},
	})
	if srv.puts() != 0 {
		t.Fatalf("expected 0 PUT calls when pre-flight GET found existing tool, got %d", srv.puts())
	}

	// Verify Update preserves unmodeled Kusto keys (mode, clusterHint, displayOptions, attributes),
	// clears omitted optional modeled keys (connector, cluster_uri), and strips read-only metadata.
	createCfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "preserve" {
  name        = "preserve-kusto"
  connector   = "telemetry-kusto"
  cluster_uri = "https://telemetry.eastus2.kusto.windows.net"
  database    = "ServiceTelemetry"
  query       = "ServiceLogs | take 1"
}
`
	updateCfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "preserve" {
  name        = "preserve-kusto"
  description = "Updated description."
  database    = "ServiceTelemetry"
  query       = "ServiceLogs | take 5"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{Config: createCfg},
			{
				PreConfig: func() {
					rec, _ := srv.get("preserve-kusto")
					rec.Properties["mode"] = "Function"
					rec.Properties["clusterHint"] = "eastus2"
					rec.Properties["displayOptions"] = map[string]any{"format": "table"}
					rec.Properties["attributes"] = map[string]any{"tag": "ops"}
					rec.Properties["createdAt"] = "2026-12-01T00:00:00Z"
					rec.Properties["etag"] = "etag-1"
					srv.seedRaw("preserve-kusto", rec.Properties)
				},
				Config: updateCfg,
				Check: func(_ *terraform.State) error {
					putProps := srv.lastPutProperties()
					if putProps["mode"] != "Function" {
						return fmt.Errorf("expected unmodeled mode to be preserved, got %v", putProps["mode"])
					}
					if putProps["clusterHint"] != "eastus2" {
						return fmt.Errorf("expected unmodeled clusterHint to be preserved, got %v", putProps["clusterHint"])
					}
					if _, ok := putProps["displayOptions"]; !ok {
						return fmt.Errorf("expected unmodeled displayOptions to be preserved: %+v", putProps)
					}
					if _, ok := putProps["attributes"]; !ok {
						return fmt.Errorf("expected unmodeled attributes to be preserved: %+v", putProps)
					}
					for _, cleared := range []string{"connector", "clusterUri"} {
						if _, found := putProps[cleared]; found {
							return fmt.Errorf("omitted modeled key %q should have been cleared from PUT", cleared)
						}
					}
					for _, excluded := range []string{"createdAt", "etag"} {
						if _, found := putProps[excluded]; found {
							return fmt.Errorf("excluded read-only key %q was copied into PUT", excluded)
						}
					}
					return nil
				},
			},
		},
	})
}

func TestUnit_KustoToolResource_TypeMismatchAndDataSource(t *testing.T) {
	t.Parallel()

	srv := newMockToolServer(t)

	srv.seedRaw("kusto-empty", map[string]any{
		"type":        client.ToolTypeKusto,
		"description": "Kusto Empty",
		"connector":   "conn-b",
		"database":    "db-b",
		"query":       "TableB | take 1",
		"toolMode":    "Auto",
	})
	srv.seedRaw("kusto-a", map[string]any{
		"type":        client.ToolTypeKusto,
		"description": "Kusto A",
		"connector":   "conn-a",
		"clusterUri":  "https://help.kusto.windows.net",
		"database":    "db-a",
		"query":       "TableA | take {limit}",
		"toolMode":    "Manual",
		"parameters": []map[string]any{
			{
				"name":        "limit",
				"type":        "integer",
				"description": "Row limit.",
				"required":    true,
			},
		},
	})
	srv.seedRaw("link-other", map[string]any{
		"type":     client.ToolTypeLink,
		"template": "https://docs.contoso.com/help",
	})
	srv.seedRaw("py-other", map[string]any{
		"type":         client.ToolTypePythonFunction,
		"functionCode": "def main(): return 1",
	})

	dsOK := providerBlock(srv.url()) + `
data "sreagent_kusto_tool" "one" {
  name = "kusto-a"
}

data "sreagent_kusto_tool" "empty" {
  name = "kusto-empty"
}
`

	dsMismatch := providerBlock(srv.url()) + `
data "sreagent_kusto_tool" "wrong" {
  name = "link-other"
}
`

	importMismatch := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "wrong" {
  name     = "py-other"
  database = "db"
  query    = "T | take 1"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: dsOK,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.sreagent_kusto_tool.one", "name", "kusto-a"),
					resource.TestCheckResourceAttr("data.sreagent_kusto_tool.one", "connector", "conn-a"),
					resource.TestCheckResourceAttr("data.sreagent_kusto_tool.one", "cluster_uri", "https://help.kusto.windows.net"),
					resource.TestCheckResourceAttr("data.sreagent_kusto_tool.one", "database", "db-a"),
					resource.TestCheckResourceAttr("data.sreagent_kusto_tool.one", "query", "TableA | take {limit}"),
					resource.TestCheckResourceAttr("data.sreagent_kusto_tool.one", "tool_mode", "Manual"),
					resource.TestCheckResourceAttr("data.sreagent_kusto_tool.one", "parameters.%", "1"),
					resource.TestCheckResourceAttr("data.sreagent_kusto_tool.one", "parameters.limit.type", "integer"),
					resource.TestCheckResourceAttr("data.sreagent_kusto_tool.one", "parameters.limit.description", "Row limit."),
					resource.TestCheckResourceAttr("data.sreagent_kusto_tool.one", "parameters.limit.required", "true"),
					resource.TestCheckResourceAttr("data.sreagent_kusto_tool.empty", "name", "kusto-empty"),
					resource.TestCheckResourceAttr("data.sreagent_kusto_tool.empty", "parameters.%", "0"),
				),
			},
			contract.ExpectErrorStep(dsMismatch, regexp.MustCompile(`Tool Type Mismatch`)),
			{
				Config:        importMismatch,
				ResourceName:  "sreagent_kusto_tool.wrong",
				ImportState:   true,
				ImportStateId: "py-other",
				ExpectError:   regexp.MustCompile(`Tool Type Mismatch`),
			},
		},
	})
}

func TestUnit_KustoToolResource_CrossTypeUpdateGuardRefusesOverwrite(t *testing.T) {
	t.Parallel()

	srv := newMockToolServer(t)

	createCfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "guarded" {
  name     = "guarded-tool"
  database = "ServiceTelemetry"
  query    = "ServiceLogs | take 1"
}
`
	updateCfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "guarded" {
  name     = "guarded-tool"
  database = "ServiceTelemetry"
  query    = "ServiceLogs | take 10"
}
`

	var putsBeforeUpdate int
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: createCfg,
				Check: func(_ *terraform.State) error {
					putsBeforeUpdate = srv.puts()
					return nil
				},
			},
			{
				// After the refresh GET succeeds, swap the remote tool to a LinkTool so Update's
				// pre-PUT GET encounters a cross-type conflict (as happens under -refresh=false or a race).
				PreConfig: func() {
					srv.setSwapAfterNextGet("guarded-tool", map[string]any{
						"type":     client.ToolTypeLink,
						"template": "https://docs.contoso.com/swapped",
					})
				},
				Config:      updateCfg,
				ExpectError: regexp.MustCompile(`Tool Type Mismatch`),
			},
		},
	})

	if srv.puts() != putsBeforeUpdate {
		t.Fatalf("expected Update cross-type guard to issue 0 extra PUTs, got %d (before=%d)", srv.puts(), putsBeforeUpdate)
	}
	rec, ok := srv.get("guarded-tool")
	if ok && rec.Properties["type"] != client.ToolTypeLink {
		t.Fatalf("expected remote LinkTool to remain untouched, got type=%v", rec.Properties["type"])
	}
}

func TestUnit_KustoToolResource_ExternalOwnershipProtection(t *testing.T) {
	t.Parallel()

	srv := newMockToolServer(t)

	createCfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "owned" {
  name     = "plugin-kusto"
  database = "ServiceTelemetry"
  query    = "ServiceLogs | take 1"
}
`
	modifyCfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "owned" {
  name     = "plugin-kusto"
  database = "ServiceTelemetry"
  query    = "ServiceLogs | take 5"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{Config: createCfg},
			{
				PreConfig: func() {
					rec, _ := srv.get("plugin-kusto")
					rec.Properties["sourcePluginInstallation"] = "contoso/plugin@1.0.0"
					srv.seedRaw("plugin-kusto", rec.Properties)
				},
				Config:      modifyCfg,
				ExpectError: regexp.MustCompile(`Externally Managed Kusto Tool`),
			},
			{
				Config:  createCfg,
				Destroy: true,
				Check: func(_ *terraform.State) error {
					if srv.deletes() != 0 {
						return fmt.Errorf("expected 0 remote DELETE calls for externally owned kusto tool, got %d", srv.deletes())
					}
					if _, ok := srv.get("plugin-kusto"); !ok {
						return fmt.Errorf("expected remote kusto tool plugin-kusto to remain intact after destroy")
					}
					return nil
				},
			},
		},
	})
}

func TestUnit_KustoToolResource_HTMLGuardsAndRetry(t *testing.T) {
	t.Parallel()

	srv := newMockToolServer(t)

	cfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "guard" {
  name     = "html-guard-kusto"
  database = "ServiceTelemetry"
  query    = "ServiceLogs | take 1"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				PreConfig: func() { srv.setFailNext502(1) },
				Config:    cfg,
			},
			{
				PreConfig:   func() { srv.setReturnHTMLStatus(http.StatusOK) },
				Config:      cfg,
				ExpectError: regexp.MustCompile(`route unavailable`),
			},
			{
				PreConfig:   func() { srv.setReturnHTMLStatus(http.StatusNotFound) },
				Config:      cfg,
				ExpectError: regexp.MustCompile(`route unavailable`),
			},
			{
				PreConfig: func() { srv.setReturnHTMLStatus(0) },
				Config:    cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		},
	})
}

func TestUnit_KustoToolResource_ParametersMapOperations(t *testing.T) {
	t.Parallel()

	srv := newMockToolServer(t)

	oneParamCfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "params" {
  name     = "param-map-kusto"
  database = "ServiceTelemetry"
  query    = "ServiceLogs | where Service == '{service}' | take {limit}"

  parameters = {
    service = {
      description = "Target service."
      required    = true
    }
  }
}
`

	twoParamsCfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "params" {
  name     = "param-map-kusto"
  database = "ServiceTelemetry"
  query    = "ServiceLogs | where Service == '{service}' | take {limit}"

  parameters = {
    service = {
      description = "Target service."
      required    = true
    }
    limit = {
      type        = "integer"
      description = "Row limit."
      required    = false
    }
  }
}
`

	modifiedCfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "params" {
  name     = "param-map-kusto"
  database = "ServiceTelemetry"
  query    = "ServiceLogs | where Service == '{service}' | take {limit}"

  parameters = {
    service = {
      description = "Updated target service."
      required    = true
    }
    limit = {
      type        = "integer"
      description = "Updated row limit."
      required    = true
    }
  }
}
`

	reorderedCfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "params" {
  name     = "param-map-kusto"
  database = "ServiceTelemetry"
  query    = "ServiceLogs | where Service == '{service}' | take {limit}"

  parameters = {
    limit = {
      type        = "integer"
      description = "Updated row limit."
      required    = true
    }
    service = {
      description = "Updated target service."
      required    = true
    }
  }
}
`

	removedOneCfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "params" {
  name     = "param-map-kusto"
  database = "ServiceTelemetry"
  query    = "ServiceLogs | where Service == '{service}'"

  parameters = {
    service = {
      description = "Updated target service."
      required    = true
    }
  }
}
`

	emptyMapCfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "params" {
  name       = "param-map-kusto"
  database   = "ServiceTelemetry"
  query      = "ServiceLogs | take 10"
  parameters = {}
}
`

	omittedCfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "params" {
  name     = "param-map-kusto"
  database = "ServiceTelemetry"
  query    = "ServiceLogs | take 10"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			// 1. Initial single parameter.
			{
				Config: oneParamCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_kusto_tool.params", "parameters.%", "1"),
					resource.TestCheckResourceAttr("sreagent_kusto_tool.params", "parameters.service.type", "string"),
					resource.TestCheckResourceAttr("sreagent_kusto_tool.params", "parameters.service.required", "true"),
				),
			},
			// 2. Add second key; wire payload must be deterministically sorted by name (limit before service).
			{
				Config: twoParamsCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_kusto_tool.params", "parameters.%", "2"),
					resource.TestCheckResourceAttr("sreagent_kusto_tool.params", "parameters.limit.type", "integer"),
					resource.TestCheckResourceAttr("sreagent_kusto_tool.params", "parameters.limit.required", "false"),
					func(_ *terraform.State) error {
						putProps := srv.lastPutProperties()
						rawParams, _ := putProps["parameters"].([]any)
						if len(rawParams) != 2 {
							return fmt.Errorf("expected 2 wire parameters, got %v", putProps["parameters"])
						}
						p0, _ := rawParams[0].(map[string]any)
						p1, _ := rawParams[1].(map[string]any)
						if p0["name"] != "limit" || p1["name"] != "service" {
							return fmt.Errorf("expected sorted wire parameters [limit, service], got [%v, %v]", p0["name"], p1["name"])
						}
						return nil
					},
				),
			},
			// 3. Modify parameters in-place.
			{
				Config: modifiedCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_kusto_tool.params", "parameters.%", "2"),
					resource.TestCheckResourceAttr("sreagent_kusto_tool.params", "parameters.service.description", "Updated target service."),
					resource.TestCheckResourceAttr("sreagent_kusto_tool.params", "parameters.limit.description", "Updated row limit."),
					resource.TestCheckResourceAttr("sreagent_kusto_tool.params", "parameters.limit.required", "true"),
				),
			},
			// 4. Reorder keys in HCL -> empty plan (zero diff).
			contract.EmptyPlanStep(reorderedCfg),
			// 5. Remove one key.
			{
				Config: removedOneCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_kusto_tool.params", "parameters.%", "1"),
					resource.TestCheckResourceAttr("sreagent_kusto_tool.params", "parameters.service.description", "Updated target service."),
					resource.TestCheckNoResourceAttr("sreagent_kusto_tool.params", "parameters.limit.type"),
				),
			},
			// 6. Empty map {} preserved as non-null empty map.
			{
				Config: emptyMapCfg,
				Check:  resource.TestCheckResourceAttr("sreagent_kusto_tool.params", "parameters.%", "0"),
			},
			// 7. Omit parameters -> null map preserved.
			{
				Config: omittedCfg,
				Check:  resource.TestCheckNoResourceAttr("sreagent_kusto_tool.params", "parameters.%"),
			},
		},
	})
}

func TestUnit_KustoToolResource_ValidateConfigAndCasePreserving(t *testing.T) {
	t.Parallel()

	srv := newMockToolServer(t)

	blankKeyCfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "bad" {
  name     = "blank-param-key"
  database = "ServiceTelemetry"
  query    = "ServiceLogs | where Id == '{id}'"
  parameters = {
    "   " = {
      type = "string"
    }
  }
}
`
	badModeCfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "bad" {
  name      = "bad-mode"
  database  = "ServiceTelemetry"
  query     = "ServiceLogs | take 1"
  tool_mode = "ReadOnly"
}
`

	// Seed mixed-case name on server; config uses lowercase -> PreserveCaseName keeps lowercase without replace diff.
	srv.seedRaw("Mixed-Case-Kusto", map[string]any{
		"type":      client.ToolTypeKusto,
		"connector": "telemetry-kusto",
		"database":  "ServiceTelemetry",
		"query":     "ServiceLogs | take 1",
		"toolMode":  "Auto",
	})
	caseCfg := providerBlock(srv.url()) + `
resource "sreagent_kusto_tool" "cased" {
  name      = "mixed-case-kusto"
  connector = "telemetry-kusto"
  database  = "ServiceTelemetry"
  query     = "ServiceLogs | take 1"
}
`

	providertest.ExpectConfigError(t, testProviderFactories(), blankKeyCfg, regexp.MustCompile(`Invalid Blank Value`))
	providertest.ExpectConfigError(t, testProviderFactories(), badModeCfg, regexp.MustCompile(`Invalid Attribute Value Match`))

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:             caseCfg,
				ResourceName:       "sreagent_kusto_tool.cased",
				ImportState:        true,
				ImportStateId:      "mixed-case-kusto",
				ImportStatePersist: true,
			},
			contract.EmptyPlanStep(caseCfg),
		},
	})
}
