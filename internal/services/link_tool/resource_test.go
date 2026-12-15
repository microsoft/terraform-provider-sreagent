// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package link_tool_test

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
	server           *httptest.Server
}

func newMockToolServer(t *testing.T) *mockToolServer {
	t.Helper()
	m := &mockToolServer{
		tools: make(map[string]mockToolRecord),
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
	return providertest.ProviderFactories()
}

func providerBlock(endpoint string) string {
	return providertest.ProviderBlock(endpoint)
}

func TestUnit_LinkToolResource_FullLifecycleContract(t *testing.T) {
	srv := newMockToolServer(t)

	createCfg := providerBlock(srv.url()) + `
resource "sreagent_link_tool" "runbook" {
  name     = "service-runbook"
  template = "https://docs.contoso.com/runbooks/{service}"
}
`

	updateCfg := providerBlock(srv.url()) + `
resource "sreagent_link_tool" "runbook" {
  name        = "service-runbook"
  description = "Open service runbook for a target region."
  template    = "https://docs.contoso.com/runbooks/{service}?region={region}"
  tool_mode   = "Manual"

  parameters = [
    {
      name        = "service"
      description = "Service name."
      required    = true
    },
    {
      name        = "region"
      type        = "string"
      description = "Azure region slug."
    },
  ]
}
`

	replaceCfg := providerBlock(srv.url()) + `
resource "sreagent_link_tool" "runbook" {
  name        = "service-runbook-v2"
  description = "Replaced runbook link."
  template    = "https://docs.contoso.com/v2/{service}"
}
`

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		ProtoV6ProviderFactories: testProviderFactories(),
		ResourceAddress:          "sreagent_link_tool.runbook",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_link_tool.runbook", "name", "service-runbook"),
			resource.TestCheckResourceAttr("sreagent_link_tool.runbook", "template", "https://docs.contoso.com/runbooks/{service}"),
			resource.TestCheckResourceAttr("sreagent_link_tool.runbook", "tool_mode", "Auto"),
			resource.TestCheckNoResourceAttr("sreagent_link_tool.runbook", "description"),
			resource.TestCheckNoResourceAttr("sreagent_link_tool.runbook", "parameters.#"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_link_tool.runbook", "name", "service-runbook"),
			resource.TestCheckResourceAttr("sreagent_link_tool.runbook", "description", "Open service runbook for a target region."),
			resource.TestCheckResourceAttr("sreagent_link_tool.runbook", "template", "https://docs.contoso.com/runbooks/{service}?region={region}"),
			resource.TestCheckResourceAttr("sreagent_link_tool.runbook", "tool_mode", "Manual"),
			resource.TestCheckResourceAttr("sreagent_link_tool.runbook", "parameters.#", "2"),
			resource.TestCheckResourceAttr("sreagent_link_tool.runbook", "parameters.0.name", "service"),
			resource.TestCheckResourceAttr("sreagent_link_tool.runbook", "parameters.0.type", "string"),
			resource.TestCheckResourceAttr("sreagent_link_tool.runbook", "parameters.0.required", "true"),
			resource.TestCheckResourceAttr("sreagent_link_tool.runbook", "parameters.1.name", "region"),
			resource.TestCheckResourceAttr("sreagent_link_tool.runbook", "parameters.1.required", "false"),
		},
		ImportStateID:                        "service-runbook",
		ImportStateVerifyIdentifierAttribute: "name",
		MutateOutOfBand: func() {
			srv.seedRaw("service-runbook", map[string]any{
				"type":        client.ToolTypeLink,
				"description": "Drifted out of band",
				"template":    "https://docs.contoso.com/drifted",
				"toolMode":    "Auto",
			})
		},
		DeleteOutOfBand: func() {
			srv.remove("service-runbook")
		},
		ReplaceConfig: replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_link_tool.runbook", "name", "service-runbook-v2"),
			resource.TestCheckResourceAttr("sreagent_link_tool.runbook", "template", "https://docs.contoso.com/v2/{service}"),
			resource.TestCheckResourceAttr("sreagent_link_tool.runbook", "tool_mode", "Auto"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			for _, n := range []string{"service-runbook", "service-runbook-v2"} {
				if _, ok := srv.get(n); ok {
					return fmt.Errorf("link tool %q still exists after destroy", n)
				}
			}
			return nil
		},
	})
}

func TestUnit_LinkToolResource_PreFlightAndUnmodeledPreservation(t *testing.T) {
	srv := newMockToolServer(t)

	// Seed an existing Python tool sharing the same name namespace.
	srv.seedRaw("shared-name", map[string]any{
		"type":         client.ToolTypePythonFunction,
		"functionCode": "def main(): return 'ok'",
	})

	dupCfg := providerBlock(srv.url()) + `
resource "sreagent_link_tool" "dup" {
  name     = "shared-name"
  template = "https://docs.contoso.com/dup"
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

	// Verify Update preserves unmodeled keys (connector, attributes, customField) and strips ownership/read-only keys.
	createCfg := providerBlock(srv.url()) + `
resource "sreagent_link_tool" "preserve" {
  name     = "preserve-link"
  template = "https://docs.contoso.com/v1"
}
`
	updateCfg := providerBlock(srv.url()) + `
resource "sreagent_link_tool" "preserve" {
  name        = "preserve-link"
  description = "Updated description."
  template    = "https://docs.contoso.com/v2"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{Config: createCfg},
			{
				PreConfig: func() {
					rec, _ := srv.get("preserve-link")
					rec.Properties["connector"] = "portal-conn"
					rec.Properties["attributes"] = map[string]any{"tag": "ops"}
					rec.Properties["createdAt"] = "2026-12-01T00:00:00Z"
					rec.Properties["etag"] = "etag-1"
					srv.seedRaw("preserve-link", rec.Properties)
				},
				Config: updateCfg,
				Check: func(_ *terraform.State) error {
					putProps := srv.lastPutProperties()
					if putProps["connector"] != "portal-conn" {
						return fmt.Errorf("expected unmodeled connector to be preserved, got %v", putProps["connector"])
					}
					if _, ok := putProps["attributes"]; !ok {
						return fmt.Errorf("expected unmodeled attributes to be preserved: %+v", putProps)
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

func TestUnit_LinkToolResource_TypeMismatchAndDataSourceFiltering(t *testing.T) {
	srv := newMockToolServer(t)

	srv.seedRaw("link-b", map[string]any{
		"type":        client.ToolTypeLink,
		"description": "Link B",
		"template":    "https://docs.contoso.com/b",
		"toolMode":    "Auto",
	})
	srv.seedRaw("link-a", map[string]any{
		"type":        client.ToolTypeLink,
		"description": "Link A",
		"template":    "https://docs.contoso.com/a",
		"toolMode":    "Manual",
	})
	srv.seedRaw("py-other", map[string]any{
		"type":         client.ToolTypePythonFunction,
		"description":  "Python tool",
		"functionCode": "def main(): return 1",
	})
	srv.seedRaw("kusto-other", map[string]any{
		"type":     "KustoTool",
		"database": "telemetry",
		"query":    "StormEvents | take 1",
	})

	// Data source list filters to LinkTool only and sorts by name; singular reads LinkTool cleanly.
	dsOK := providerBlock(srv.url()) + `
data "sreagent_link_tool" "one" {
  name = "link-a"
}

data "sreagent_link_tools" "all" {}
`

	// Singular data source rejects PythonFunctionTool with Tool Type Mismatch.
	dsMismatch := providerBlock(srv.url()) + `
data "sreagent_link_tool" "wrong" {
  name = "py-other"
}
`

	// Resource import rejects PythonFunctionTool with Tool Type Mismatch.
	importMismatch := providerBlock(srv.url()) + `
resource "sreagent_link_tool" "wrong" {
  name     = "py-other"
  template = "https://docs.contoso.com/x"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: dsOK,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.sreagent_link_tool.one", "name", "link-a"),
					resource.TestCheckResourceAttr("data.sreagent_link_tool.one", "template", "https://docs.contoso.com/a"),
					resource.TestCheckResourceAttr("data.sreagent_link_tool.one", "tool_mode", "Manual"),
					resource.TestCheckResourceAttr("data.sreagent_link_tools.all", "link_tools.#", "2"),
					resource.TestCheckResourceAttr("data.sreagent_link_tools.all", "link_tools.0.name", "link-a"),
					resource.TestCheckResourceAttr("data.sreagent_link_tools.all", "link_tools.1.name", "link-b"),
				),
			},
			contract.ExpectErrorStep(dsMismatch, regexp.MustCompile(`Tool Type Mismatch`)),
			{
				Config:        importMismatch,
				ResourceName:  "sreagent_link_tool.wrong",
				ImportState:   true,
				ImportStateId: "py-other",
				ExpectError:   regexp.MustCompile(`Tool Type Mismatch`),
			},
		},
	})
}

func TestUnit_LinkToolResource_ExternalOwnershipProtection(t *testing.T) {
	srv := newMockToolServer(t)

	createCfg := providerBlock(srv.url()) + `
resource "sreagent_link_tool" "owned" {
  name     = "plugin-link"
  template = "https://docs.contoso.com/v1"
}
`
	modifyCfg := providerBlock(srv.url()) + `
resource "sreagent_link_tool" "owned" {
  name     = "plugin-link"
  template = "https://docs.contoso.com/v2"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{Config: createCfg},
			{
				PreConfig: func() {
					rec, _ := srv.get("plugin-link")
					rec.Properties["sourcePluginInstallation"] = "contoso/plugin@1.0.0"
					srv.seedRaw("plugin-link", rec.Properties)
				},
				Config:      modifyCfg,
				ExpectError: regexp.MustCompile(`Externally Managed Link Tool`),
			},
			{
				Config:  createCfg,
				Destroy: true,
				Check: func(_ *terraform.State) error {
					if srv.deletes() != 0 {
						return fmt.Errorf("expected 0 remote DELETE calls for externally owned link tool, got %d", srv.deletes())
					}
					if _, ok := srv.get("plugin-link"); !ok {
						return fmt.Errorf("expected remote link tool plugin-link to remain intact after destroy")
					}
					return nil
				},
			},
		},
	})
}

func TestUnit_LinkToolResource_HTMLGuardsAndRetry(t *testing.T) {
	srv := newMockToolServer(t)

	cfg := providerBlock(srv.url()) + `
resource "sreagent_link_tool" "guard" {
  name     = "html-guard-link"
  template = "https://docs.contoso.com/help"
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

func TestUnit_LinkToolResource_ValidateConfigAndCasePreserving(t *testing.T) {
	srv := newMockToolServer(t)

	dupParamCfg := providerBlock(srv.url()) + `
resource "sreagent_link_tool" "bad" {
  name     = "dup-params"
  template = "https://docs.contoso.com/{id}"
  parameters = [
    { name = "id" },
    { name = "id", description = "Duplicate" },
  ]
}
`
	badModeCfg := providerBlock(srv.url()) + `
resource "sreagent_link_tool" "bad" {
  name      = "bad-mode"
  template  = "https://docs.contoso.com/ok"
  tool_mode = "ReadOnly"
}
`

	// Seed mixed-case name on server; config uses lowercase -> PreserveCaseName keeps lowercase without replace diff.
	srv.seedRaw("Mixed-Case-Link", map[string]any{
		"type":     client.ToolTypeLink,
		"template": "https://docs.contoso.com/case",
		"toolMode": "Auto",
	})
	caseCfg := providerBlock(srv.url()) + `
resource "sreagent_link_tool" "cased" {
  name     = "mixed-case-link"
  template = "https://docs.contoso.com/case"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			contract.ExpectErrorStep(dupParamCfg, regexp.MustCompile(`Duplicate Parameter Name`)),
			contract.ExpectErrorStep(badModeCfg, regexp.MustCompile(`Invalid Attribute Value Match`)),
			{
				Config:             caseCfg,
				ResourceName:       "sreagent_link_tool.cased",
				ImportState:        true,
				ImportStateId:      "mixed-case-link",
				ImportStatePersist: true,
			},
			contract.EmptyPlanStep(caseCfg),
		},
	})
}
