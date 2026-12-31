// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package python_tool_test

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
	"github.com/microsoft/terraform-provider-sreagent/internal/services/python_tool"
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
	tools            map[string]mockToolRecord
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
	if t, _ := props["type"].(string); client.IsPythonToolType(t) {
		if _, ok := props["timeoutSeconds"]; !ok || props["timeoutSeconds"] == nil {
			props["timeoutSeconds"] = 120
		}
		if _, ok := props["authEnabled"]; !ok || props["authEnabled"] == nil {
			props["authEnabled"] = false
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
		if payload.Properties["type"] == client.ToolTypePythonLegacy {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"status":400,"errors":{"$":["Read unrecognized type discriminator id 'PythonTool'."]}}`))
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
	return providertest.ProviderFactories(python_tool.NewResource, python_tool.NewDataSource)
}

func providerBlock(endpoint string) string {
	return providertest.ProviderBlock(endpoint)
}

func TestUnit_PythonToolResource_FullLifecycleContract(t *testing.T) {
	t.Parallel()

	srv := newMockToolServer(t)

	createCfg := providerBlock(srv.url()) + `
resource "sreagent_python_tool" "calc" {
  name          = "calc-error-rate"
  function_code = "def main():\n    return {'ok': True}"
}
`

	updateCfg := providerBlock(srv.url()) + `
resource "sreagent_python_tool" "calc" {
  name            = "calc-error-rate"
  description     = "Compute error percentage from request totals."
  function_code   = "def main(total: int, errors: int):\n    return {'rate': errors / total if total else 0}"
  timeout_seconds = 60
  dependencies    = ["requests>=2.31.0", "pyyaml"]
  auth_enabled    = true
  auth_scopes     = ["https://management.azure.com/.default"]
  tool_mode       = "Manual"

  parameters = {
    total = {
      type        = "integer"
      description = "Total request count."
      required    = true
    }
    errors = {
      type        = "integer"
      description = "Failed request count."
      required    = true
    }
  }
}
`

	replaceCfg := providerBlock(srv.url()) + `
resource "sreagent_python_tool" "calc" {
  name          = "calc-error-rate-v2"
  description   = "Replaced Python tool."
  function_code = "def main():\n    return 'v2'"
}
`

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		ProtoV6ProviderFactories: testProviderFactories(),
		ResourceAddress:          "sreagent_python_tool.calc",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "name", "calc-error-rate"),
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "function_code", "def main():\n    return {'ok': True}"),
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "timeout_seconds", "120"),
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "auth_enabled", "false"),
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "tool_mode", "Auto"),
			resource.TestCheckNoResourceAttr("sreagent_python_tool.calc", "description"),
			resource.TestCheckNoResourceAttr("sreagent_python_tool.calc", "dependencies.#"),
			resource.TestCheckNoResourceAttr("sreagent_python_tool.calc", "auth_scopes.#"),
			resource.TestCheckNoResourceAttr("sreagent_python_tool.calc", "parameters.%"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "name", "calc-error-rate"),
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "description", "Compute error percentage from request totals."),
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "timeout_seconds", "60"),
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "auth_enabled", "true"),
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "tool_mode", "Manual"),
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "dependencies.#", "2"),
			resource.TestCheckTypeSetElemAttr("sreagent_python_tool.calc", "dependencies.*", "requests>=2.31.0"),
			resource.TestCheckTypeSetElemAttr("sreagent_python_tool.calc", "dependencies.*", "pyyaml"),
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "auth_scopes.#", "1"),
			resource.TestCheckTypeSetElemAttr("sreagent_python_tool.calc", "auth_scopes.*", "https://management.azure.com/.default"),
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "parameters.%", "2"),
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "parameters.total.type", "integer"),
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "parameters.total.description", "Total request count."),
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "parameters.total.required", "true"),
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "parameters.errors.type", "integer"),
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "parameters.errors.description", "Failed request count."),
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "parameters.errors.required", "true"),
		},
		ImportStateID:                        "calc-error-rate",
		ImportStateVerifyIdentifierAttribute: "name",
		MutateOutOfBand: func() {
			srv.seedRaw("calc-error-rate", map[string]any{
				"type":           client.ToolTypePythonFunction,
				"description":    "Drifted out of band",
				"functionCode":   "def main(): return 'drifted'",
				"timeoutSeconds": 300,
				"authEnabled":    false,
				"toolMode":       "Auto",
			})
		},
		DeleteOutOfBand: func() {
			srv.remove("calc-error-rate")
		},
		ReplaceConfig: replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "name", "calc-error-rate-v2"),
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "timeout_seconds", "120"),
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "auth_enabled", "false"),
			resource.TestCheckResourceAttr("sreagent_python_tool.calc", "tool_mode", "Auto"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			for _, n := range []string{"calc-error-rate", "calc-error-rate-v2"} {
				if _, ok := srv.get(n); ok {
					return fmt.Errorf("python tool %q still exists after destroy", n)
				}
			}
			return nil
		},
	})
}

func TestUnit_PythonToolResource_PreFlightAndUnmodeledPreservation(t *testing.T) {
	t.Parallel()

	srv := newMockToolServer(t)

	// Seed an existing LinkTool occupying the same name namespace.
	srv.seedRaw("shared-name", map[string]any{
		"type":     client.ToolTypeLink,
		"template": "https://docs.contoso.com/shared",
	})

	dupCfg := providerBlock(srv.url()) + `
resource "sreagent_python_tool" "dup" {
  name          = "shared-name"
  function_code = "def main(): return 1"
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

	// Verify Update preserves unmodeled keys and strips excluded read-only metadata.
	createCfg := providerBlock(srv.url()) + `
resource "sreagent_python_tool" "preserve" {
  name          = "preserve-py"
  function_code = "def main(): return 'v1'"
}
`
	updateCfg := providerBlock(srv.url()) + `
resource "sreagent_python_tool" "preserve" {
  name          = "preserve-py"
  description   = "Updated description."
  function_code = "def main(): return 'v2'"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{Config: createCfg},
			{
				PreConfig: func() {
					rec, _ := srv.get("preserve-py")
					rec.Properties["connector"] = "portal-conn"
					rec.Properties["attributes"] = map[string]any{"tier": "prod"}
					rec.Properties["updatedAt"] = "2026-12-01T00:00:00Z"
					srv.seedRaw("preserve-py", rec.Properties)
				},
				Config: updateCfg,
				Check: func(_ *terraform.State) error {
					putProps := srv.lastPutProperties()
					if putProps["type"] != client.ToolTypePythonFunction {
						return fmt.Errorf("PUT properties.type = %v, want %s", putProps["type"], client.ToolTypePythonFunction)
					}
					if putProps["connector"] != "portal-conn" {
						return fmt.Errorf("expected unmodeled connector to be preserved, got %v", putProps["connector"])
					}
					if _, ok := putProps["attributes"]; !ok {
						return fmt.Errorf("expected unmodeled attributes to be preserved: %+v", putProps)
					}
					if _, found := putProps["updatedAt"]; found {
						return fmt.Errorf("excluded read-only key updatedAt was copied into PUT")
					}
					return nil
				},
			},
		},
	})
}

func TestUnit_PythonToolResource_TypeMismatchLegacyAndDataSource(t *testing.T) {
	t.Parallel()

	srv := newMockToolServer(t)

	srv.seedRaw("py-modern", map[string]any{
		"type":           client.ToolTypePythonFunction,
		"description":    "Modern Python tool",
		"functionCode":   "def main(total): return total",
		"timeoutSeconds": 90,
		"authEnabled":    false,
		"toolMode":       "Auto",
		"parameters": []map[string]any{
			{
				"name":        "total",
				"type":        "integer",
				"description": "Total requests.",
				"required":    true,
			},
		},
	})
	srv.seedRaw("py-legacy", map[string]any{
		"type":           client.ToolTypePythonLegacy,
		"description":    "Legacy PythonTool discriminator",
		"functionCode":   "def main(): return 'legacy'",
		"timeoutSeconds": 120,
		"authEnabled":    false,
		"toolMode":       "Manual",
	})
	srv.seedRaw("link-other", map[string]any{
		"type":     client.ToolTypeLink,
		"template": "https://docs.contoso.com/other",
	})

	dsOK := providerBlock(srv.url()) + `
data "sreagent_python_tool" "modern" {
  name = "py-modern"
}

data "sreagent_python_tool" "legacy" {
  name = "py-legacy"
}
`

	dsMismatch := providerBlock(srv.url()) + `
data "sreagent_python_tool" "wrong" {
  name = "link-other"
}
`

	importMismatch := providerBlock(srv.url()) + `
resource "sreagent_python_tool" "wrong" {
  name          = "link-other"
  function_code = "def main(): return 1"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: dsOK,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.sreagent_python_tool.modern", "name", "py-modern"),
					resource.TestCheckResourceAttr("data.sreagent_python_tool.modern", "parameters.%", "1"),
					resource.TestCheckResourceAttr("data.sreagent_python_tool.modern", "parameters.total.type", "integer"),
					resource.TestCheckResourceAttr("data.sreagent_python_tool.modern", "parameters.total.required", "true"),
					resource.TestCheckResourceAttr("data.sreagent_python_tool.legacy", "name", "py-legacy"),
					resource.TestCheckResourceAttr("data.sreagent_python_tool.legacy", "function_code", "def main(): return 'legacy'"),
					resource.TestCheckResourceAttr("data.sreagent_python_tool.legacy", "tool_mode", "Manual"),
					resource.TestCheckResourceAttr("data.sreagent_python_tool.legacy", "parameters.%", "0"),
				),
			},
			contract.ExpectErrorStep(dsMismatch, regexp.MustCompile(`Tool Type Mismatch`)),
			{
				Config:        importMismatch,
				ResourceName:  "sreagent_python_tool.wrong",
				ImportState:   true,
				ImportStateId: "link-other",
				ExpectError:   regexp.MustCompile(`Tool Type Mismatch`),
			},
		},
	})
}

func TestUnit_PythonToolResource_ExternalOwnershipProtection(t *testing.T) {
	t.Parallel()

	srv := newMockToolServer(t)

	createCfg := providerBlock(srv.url()) + `
resource "sreagent_python_tool" "owned" {
  name          = "plugin-py"
  function_code = "def main(): return 'v1'"
}
`
	modifyCfg := providerBlock(srv.url()) + `
resource "sreagent_python_tool" "owned" {
  name          = "plugin-py"
  function_code = "def main(): return 'v2'"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{Config: createCfg},
			{
				PreConfig: func() {
					rec, _ := srv.get("plugin-py")
					rec.Properties["workspacePath"] = "/workspace/tools/plugin-py"
					srv.seedRaw("plugin-py", rec.Properties)
				},
				Config:      modifyCfg,
				ExpectError: regexp.MustCompile(`Externally Managed Python Tool`),
			},
			{
				Config:  createCfg,
				Destroy: true,
				Check: func(_ *terraform.State) error {
					if srv.deletes() != 0 {
						return fmt.Errorf("expected 0 remote DELETE calls for externally owned python tool, got %d", srv.deletes())
					}
					if _, ok := srv.get("plugin-py"); !ok {
						return fmt.Errorf("expected remote python tool plugin-py to remain intact after destroy")
					}
					return nil
				},
			},
		},
	})
}

func TestUnit_PythonToolResource_HTMLGuardsAndRetry(t *testing.T) {
	t.Parallel()

	srv := newMockToolServer(t)

	cfg := providerBlock(srv.url()) + `
resource "sreagent_python_tool" "guard" {
  name          = "html-guard-py"
  function_code = "def main(): return 'ok'"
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

func TestUnit_PythonToolResource_ParametersMapOperations(t *testing.T) {
	t.Parallel()

	srv := newMockToolServer(t)

	oneParamCfg := providerBlock(srv.url()) + `
resource "sreagent_python_tool" "params" {
  name          = "param-map-py"
  function_code = "def main(total, errors=0): return total - errors"

  parameters = {
    total = {
      type        = "integer"
      description = "Total count."
      required    = true
    }
  }
}
`

	twoParamsCfg := providerBlock(srv.url()) + `
resource "sreagent_python_tool" "params" {
  name          = "param-map-py"
  function_code = "def main(total, errors=0): return total - errors"

  parameters = {
    total = {
      type        = "integer"
      description = "Total count."
      required    = true
    }
    errors = {
      type        = "integer"
      description = "Error count."
      required    = false
    }
  }
}
`

	modifiedCfg := providerBlock(srv.url()) + `
resource "sreagent_python_tool" "params" {
  name          = "param-map-py"
  function_code = "def main(total, errors=0): return total - errors"

  parameters = {
    total = {
      type        = "number"
      description = "Updated total count."
      required    = true
    }
    errors = {
      type        = "integer"
      description = "Updated error count."
      required    = true
    }
  }
}
`

	reorderedCfg := providerBlock(srv.url()) + `
resource "sreagent_python_tool" "params" {
  name          = "param-map-py"
  function_code = "def main(total, errors=0): return total - errors"

  parameters = {
    errors = {
      type        = "integer"
      description = "Updated error count."
      required    = true
    }
    total = {
      type        = "number"
      description = "Updated total count."
      required    = true
    }
  }
}
`

	removedOneCfg := providerBlock(srv.url()) + `
resource "sreagent_python_tool" "params" {
  name          = "param-map-py"
  function_code = "def main(total): return total"

  parameters = {
    total = {
      type        = "number"
      description = "Updated total count."
      required    = true
    }
  }
}
`

	emptyMapCfg := providerBlock(srv.url()) + `
resource "sreagent_python_tool" "params" {
  name          = "param-map-py"
  function_code = "def main(): return 0"
  parameters    = {}
}
`

	omittedCfg := providerBlock(srv.url()) + `
resource "sreagent_python_tool" "params" {
  name          = "param-map-py"
  function_code = "def main(): return 0"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			// 1. Initial single parameter.
			{
				Config: oneParamCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_python_tool.params", "parameters.%", "1"),
					resource.TestCheckResourceAttr("sreagent_python_tool.params", "parameters.total.type", "integer"),
					resource.TestCheckResourceAttr("sreagent_python_tool.params", "parameters.total.required", "true"),
				),
			},
			// 2. Add second key; wire payload must be deterministically sorted by name (errors before total).
			{
				Config: twoParamsCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_python_tool.params", "parameters.%", "2"),
					resource.TestCheckResourceAttr("sreagent_python_tool.params", "parameters.errors.required", "false"),
					func(_ *terraform.State) error {
						putProps := srv.lastPutProperties()
						rawParams, _ := putProps["parameters"].([]any)
						if len(rawParams) != 2 {
							return fmt.Errorf("expected 2 wire parameters, got %v", putProps["parameters"])
						}
						p0, _ := rawParams[0].(map[string]any)
						p1, _ := rawParams[1].(map[string]any)
						if p0["name"] != "errors" || p1["name"] != "total" {
							return fmt.Errorf("expected sorted wire parameters [errors, total], got [%v, %v]", p0["name"], p1["name"])
						}
						return nil
					},
				),
			},
			// 3. Modify parameters in-place.
			{
				Config: modifiedCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_python_tool.params", "parameters.%", "2"),
					resource.TestCheckResourceAttr("sreagent_python_tool.params", "parameters.total.type", "number"),
					resource.TestCheckResourceAttr("sreagent_python_tool.params", "parameters.total.description", "Updated total count."),
					resource.TestCheckResourceAttr("sreagent_python_tool.params", "parameters.errors.description", "Updated error count."),
					resource.TestCheckResourceAttr("sreagent_python_tool.params", "parameters.errors.required", "true"),
				),
			},
			// 4. Reorder keys in HCL -> empty plan (zero diff).
			contract.EmptyPlanStep(reorderedCfg),
			// 5. Remove one key.
			{
				Config: removedOneCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_python_tool.params", "parameters.%", "1"),
					resource.TestCheckResourceAttr("sreagent_python_tool.params", "parameters.total.type", "number"),
					resource.TestCheckNoResourceAttr("sreagent_python_tool.params", "parameters.errors.type"),
				),
			},
			// 6. Empty map {} preserved as non-null empty map.
			{
				Config: emptyMapCfg,
				Check:  resource.TestCheckResourceAttr("sreagent_python_tool.params", "parameters.%", "0"),
			},
			// 7. Omit parameters -> null map preserved.
			{
				Config: omittedCfg,
				Check:  resource.TestCheckNoResourceAttr("sreagent_python_tool.params", "parameters.%"),
			},
		},
	})
}

func TestUnit_PythonToolResource_ValidateConfig(t *testing.T) {
	t.Parallel()

	srv := newMockToolServer(t)

	cases := []struct {
		name      string
		hcl       string
		wantError string
	}{
		{
			name: "blank parameter key",
			hcl: `
resource "sreagent_python_tool" "bad" {
  name          = "blank-param-key"
  function_code = "def main(x): return x"
  parameters = {
    "   " = {
      type = "string"
    }
  }
}
`,
			wantError: `Invalid Blank Value`,
		},
		{
			name: "auth_scopes without auth_enabled",
			hcl: `
resource "sreagent_python_tool" "bad" {
  name          = "bad-scopes"
  function_code = "def main(): return 1"
  auth_scopes   = ["https://management.azure.com/.default"]
}
`,
			wantError: `Invalid auth_scopes Without auth_enabled`,
		},
		{
			name: "timeout_seconds below 1",
			hcl: `
resource "sreagent_python_tool" "bad" {
  name            = "bad-timeout"
  function_code   = "def main(): return 1"
  timeout_seconds = 0
}
`,
			wantError: `Invalid Attribute Value`,
		},
		{
			name: "invalid tool_mode",
			hcl: `
resource "sreagent_python_tool" "bad" {
  name          = "bad-mode"
  function_code = "def main(): return 1"
  tool_mode     = "Review"
}
`,
			wantError: `Invalid Attribute Value Match`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			providertest.ExpectConfigError(t, testProviderFactories(), providerBlock(srv.url())+tc.hcl, regexp.MustCompile(tc.wantError))
		})
	}
}

func TestUnit_PythonToolResource_WarningsDoNotBlockApply(t *testing.T) {
	srv := newMockToolServer(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.url()) + `
resource "sreagent_python_tool" "warned" {
  name            = "warned"
  function_code   = "print('no entry point')"
  timeout_seconds = 1000
}
`,
			Check: resource.TestCheckResourceAttr("sreagent_python_tool.warned", "timeout_seconds", "1000"),
		}},
	})
}
