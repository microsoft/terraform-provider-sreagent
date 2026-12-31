// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package agent_settings_test

import (
	"bytes"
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
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/agent_settings"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

type mockSettingsServer struct {
	mu          sync.Mutex
	exists      bool
	raw         []byte
	htmlStatus  int
	deleteCalls atomic.Int32
	putCalls    atomic.Int32
	lastPutRaw  []byte
}

func newSeededMockSettingsServer(t *testing.T) (*httptest.Server, *mockSettingsServer) {
	t.Helper()
	state := &mockSettingsServer{
		exists: true,
		raw: []byte(`{
			"name": "default",
			"type": "GlobalSettings",
			"tags": null,
			"properties": {
				"customInstructions": "",
				"toolPermissions": {"allow": [], "ask": [], "deny": []},
				"toolStatuses": [
					{"name": "MitigateIncident", "enabled": true},
					{"name": "ResolveIncident", "enabled": true}
				],
				"skillStatuses": [
					{"name": "servicenow_incident_management", "enabled": true}
				],
				"approvalExpirationSetting": {"enabled": false, "approvalExpirationInMinutes": null},
				"portalExtraSetting": {"enabled": true}
			}
		}`),
	}

	// The API stores only overrides and returns names in their canonical casing.
	defaults := map[string]map[string]bool{
		"toolStatuses":  {"MitigateIncident": false, "ResolveIncident": false, "RunAzCliReadCommands": true},
		"skillStatuses": {"servicenow_incident_management": false, "diagnostics": true},
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v2/extendedAgent/toolInventories/builtin" {
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"name":"builtin","type":"ToolInventory","properties":{"tools":[
				{"name":"MitigateIncident","defaultMode":"disabled","locked":false},
				{"name":"ResolveIncident","defaultMode":"disabled","locked":false},
				{"name":"RunAzCliReadCommands","defaultMode":"enabled","locked":false},
				{"name":"RunInTerminal","defaultMode":"always","locked":true}
			]}}`))
			return
		}
		if r.URL.Path != "/api/v2/extendedAgent/globalSettings/default" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>SPA fallback</body></html>"))
			return
		}

		state.mu.Lock()
		defer state.mu.Unlock()

		if state.htmlStatus != 0 {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.WriteHeader(state.htmlStatus)
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>Route unavailable</body></html>"))
			return
		}

		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			if !state.exists {
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
				return
			}
			_, _ = w.Write(state.raw)
		case http.MethodPut:
			buf := &bytes.Buffer{}
			_, _ = buf.ReadFrom(r.Body)
			body := buf.Bytes()

			var topLevel map[string]json.RawMessage
			if err := json.Unmarshal(body, &topLevel); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if _, hasTags := topLevel["tags"]; hasTags {
				http.Error(w, "Expected a GlobalSettings envelope named 'default' with properties and no tags.", http.StatusBadRequest)
				return
			}
			var props map[string]json.RawMessage
			if err := json.Unmarshal(topLevel["properties"], &props); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			if tpRaw, ok := props["toolPermissions"]; ok && !bytes.Equal(bytes.TrimSpace(tpRaw), []byte("null")) {
				var tp map[string]json.RawMessage
				if err := json.Unmarshal(tpRaw, &tp); err != nil {
					http.Error(w, err.Error(), http.StatusBadRequest)
					return
				}
				for _, k := range []string{"allow", "ask", "deny"} {
					if v, present := tp[k]; !present || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
						http.Error(w, fmt.Sprintf("toolPermissions missing %s array", k), http.StatusBadRequest)
						return
					}
				}
			}
			for _, statusKey := range []string{"toolStatuses", "skillStatuses"} {
				if rawStatuses, ok := props[statusKey]; ok {
					var entries []struct {
						Name    string `json:"name"`
						Enabled bool   `json:"enabled"`
					}
					if err := json.Unmarshal(rawStatuses, &entries); err == nil {
						overrides := make([]struct {
							Name    string `json:"name"`
							Enabled bool   `json:"enabled"`
						}, 0, len(entries))
						for _, entry := range entries {
							for canonical, enabled := range defaults[statusKey] {
								if strings.EqualFold(canonical, entry.Name) && enabled != entry.Enabled {
									entry.Name = canonical
									overrides = append(overrides, entry)
									break
								}
							}
						}
						filtered, _ := json.Marshal(overrides)
						props[statusKey] = filtered
					}
				}
			}
			propsJSON, _ := json.Marshal(props)
			storedEnv := fmt.Sprintf(`{"name":"default","type":"GlobalSettings","tags":null,"properties":%s}`, propsJSON)

			state.putCalls.Add(1)
			state.exists = true
			state.raw = []byte(storedEnv)
			state.lastPutRaw = append([]byte(nil), body...)
			_, _ = w.Write(state.raw)
		case http.MethodDelete:
			state.deleteCalls.Add(1)
			http.Error(w, "DELETE is not supported", http.StatusMethodNotAllowed)
		default:
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		}
	}))
	t.Cleanup(srv.Close)

	return srv, state
}

func (m *mockSettingsServer) setRaw(raw string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.exists = true
	m.raw = []byte(raw)
}

func (m *mockSettingsServer) setMissing() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.exists = false
}

func (m *mockSettingsServer) setHTML(status int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.htmlStatus = status
}

func (m *mockSettingsServer) currentRaw() []byte {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]byte(nil), m.raw...)
}

func TestUnit_AgentSettingsResource_LifecycleAndRMW(t *testing.T) {
	t.Parallel()

	srv, state := newSeededMockSettingsServer(t)
	providerBlock := providertest.ProviderBlock(srv.URL)

	createCfg := providerBlock + `
resource "sreagent_agent_settings" "default" {
  custom_instructions = "Always cite the runbook section used during triage."

  tool_permissions = {
    allow = ["RunAzCliReadCommands"]
    deny  = ["RunAzCliWriteCommands"]
  }

  tool_statuses = {
    MitigateIncident = false
  }
}
`

	approvalNoMinutesCfg := providerBlock + `
resource "sreagent_agent_settings" "default" {
  custom_instructions = "Always cite the runbook section used during triage."

  tool_permissions = {
    allow = ["RunAzCliReadCommands"]
    deny  = ["RunAzCliWriteCommands"]
  }

  approval_expiration = {
    enabled = true
  }

  tool_statuses = {
    MitigateIncident = false
  }
}
`

	updateCfg := providerBlock + `
resource "sreagent_agent_settings" "default" {
  custom_instructions = "Summarize root cause and impacted resources concisely."

  tool_permissions = {
    allow = ["RunAzCliReadCommands", "SearchIncidents"]
    ask   = ["MitigateIncident"]
    deny  = ["RunAzCliWriteCommands"]
  }

  approval_expiration = {
    enabled               = true
    expiration_in_minutes = 45
  }

  tool_statuses = {
    mitigateincident     = true
    RunAzCliReadCommands = true
  }

  skill_statuses = {
    servicenow_incident_management = false
    diagnostics                    = true
  }
}

data "sreagent_agent_settings" "current" {
  depends_on = [sreagent_agent_settings.default]
}
`

	clearCfg := providerBlock + `
resource "sreagent_agent_settings" "default" {}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(agent_settings.NewResource, agent_settings.NewDataSource),
		CheckDestroy: func(_ *terraform.State) error {
			if got := state.deleteCalls.Load(); got != 0 {
				return fmt.Errorf("expected 0 remote DELETE calls on singleton destroy, got %d", got)
			}
			// Verify remote settings remain intact after state-only destroy.
			if len(state.currentRaw()) == 0 {
				return fmt.Errorf("expected remote singleton settings to remain intact after destroy")
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: createCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_agent_settings.default", "id", "default"),
					resource.TestCheckResourceAttr("sreagent_agent_settings.default", "custom_instructions", "Always cite the runbook section used during triage."),
					resource.TestCheckResourceAttr("sreagent_agent_settings.default", "tool_permissions.allow.#", "1"),
					resource.TestCheckTypeSetElemAttr("sreagent_agent_settings.default", "tool_permissions.allow.*", "RunAzCliReadCommands"),
					resource.TestCheckNoResourceAttr("sreagent_agent_settings.default", "tool_permissions.ask"),
					resource.TestCheckResourceAttr("sreagent_agent_settings.default", "tool_permissions.deny.#", "1"),
					resource.TestCheckTypeSetElemAttr("sreagent_agent_settings.default", "tool_permissions.deny.*", "RunAzCliWriteCommands"),
					resource.TestCheckNoResourceAttr("sreagent_agent_settings.default", "approval_expiration"),
					resource.TestCheckResourceAttr("sreagent_agent_settings.default", "tool_statuses.%", "1"),
					resource.TestCheckResourceAttr("sreagent_agent_settings.default", "tool_statuses.MitigateIncident", "false"),
					resource.TestCheckNoResourceAttr("sreagent_agent_settings.default", "skill_statuses"),
					func(_ *terraform.State) error {
						// Verify server-seeded ResolveIncident and unmodeled portalExtraSetting survived PUT.
						raw := state.currentRaw()
						if !bytes.Contains(raw, []byte(`"ResolveIncident"`)) {
							return fmt.Errorf("expected server-seeded ResolveIncident to be preserved in %s", raw)
						}
						if !bytes.Contains(raw, []byte(`"servicenow_incident_management"`)) {
							return fmt.Errorf("expected server-seeded skill status to be preserved in %s", raw)
						}
						if !bytes.Contains(raw, []byte(`"portalExtraSetting"`)) {
							return fmt.Errorf("expected unmodeled portalExtraSetting to be preserved in %s", raw)
						}
						return nil
					},
				),
			},
			contract.ExpectActionStep(approvalNoMinutesCfg, "sreagent_agent_settings.default", plancheck.ResourceActionUpdate,
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "approval_expiration.enabled", "true"),
				resource.TestCheckNoResourceAttr("sreagent_agent_settings.default", "approval_expiration.expiration_in_minutes"),
			),
			contract.ExpectActionStep(updateCfg, "sreagent_agent_settings.default", plancheck.ResourceActionUpdate,
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "custom_instructions", "Summarize root cause and impacted resources concisely."),
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "tool_permissions.allow.#", "2"),
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "tool_permissions.ask.#", "1"),
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "tool_permissions.deny.#", "1"),
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "approval_expiration.enabled", "true"),
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "approval_expiration.expiration_in_minutes", "45"),
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "tool_statuses.%", "2"),
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "tool_statuses.mitigateincident", "true"),
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "tool_statuses.RunAzCliReadCommands", "true"),
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "skill_statuses.%", "2"),
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "skill_statuses.diagnostics", "true"),
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "skill_statuses.servicenow_incident_management", "false"),
				// The data source also exposes overrides outside Terraform's configuration.
				resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "id", "default"),
				resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "custom_instructions", "Summarize root cause and impacted resources concisely."),
				resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "approval_expiration.enabled", "true"),
				resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "approval_expiration.expiration_in_minutes", "45"),
				resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "tool_statuses.%", "2"),
				resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "tool_statuses.MitigateIncident", "true"),
				resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "tool_statuses.ResolveIncident", "true"),
				resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "skill_statuses.%", "0"),
			),
			// Import returns full server state including server-seeded tool_statuses.
			{
				ResourceName:            "sreagent_agent_settings.default",
				ImportState:             true,
				ImportStateId:           "default",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"tool_statuses", "skill_statuses"},
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 {
						return fmt.Errorf("expected 1 imported state, got %d", len(states))
					}
					attrs := states[0].Attributes
					if attrs["tool_statuses.MitigateIncident"] != "true" || attrs["tool_statuses.ResolveIncident"] != "true" {
						return fmt.Errorf("expected imported state to include all server tool_statuses, got %v", attrs)
					}
					return nil
				},
			},
			// Only the managed override changed. Its absence must trigger an update.
			{
				PreConfig: func() {
					state.setRaw(`{
						"name": "default",
						"type": "GlobalSettings",
						"tags": null,
						"properties": {
							"customInstructions": "Summarize root cause and impacted resources concisely.",
							"toolPermissions": {"allow": ["RunAzCliReadCommands", "SearchIncidents"], "ask": ["MitigateIncident"], "deny": ["RunAzCliWriteCommands"]},
							"toolStatuses": [
								{"name": "ResolveIncident", "enabled": true}
							],
							"skillStatuses": [],
							"approvalExpirationSetting": {"enabled": true, "approvalExpirationInMinutes": 45},
							"portalExtraSetting": {"enabled": true}
						}
					}`)
				},
				Config: updateCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_agent_settings.default", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_agent_settings.default", "custom_instructions", "Summarize root cause and impacted resources concisely."),
					resource.TestCheckResourceAttr("sreagent_agent_settings.default", "tool_statuses.mitigateincident", "true"),
				),
			},
			// Out-of-band JSON 404 returns an error and preserves state instead of triggering a destructive recreate.
			{
				PreConfig:   func() { state.setMissing() },
				Config:      updateCfg,
				ExpectError: regexp.MustCompile(`Agent Settings Not Found`),
			},
			{
				PreConfig: func() {
					state.mu.Lock()
					state.exists = true
					state.mu.Unlock()
				},
				Config: updateCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
			// Clearing all optional attributes yields consistent null state and empty re-plan.
			contract.ExpectActionStep(clearCfg, "sreagent_agent_settings.default", plancheck.ResourceActionUpdate,
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "id", "default"),
				resource.TestCheckNoResourceAttr("sreagent_agent_settings.default", "custom_instructions"),
				resource.TestCheckNoResourceAttr("sreagent_agent_settings.default", "tool_permissions"),
				resource.TestCheckNoResourceAttr("sreagent_agent_settings.default", "approval_expiration"),
				resource.TestCheckNoResourceAttr("sreagent_agent_settings.default", "tool_statuses"),
				resource.TestCheckNoResourceAttr("sreagent_agent_settings.default", "skill_statuses"),
			),
		},
	})
}

func TestUnit_AgentSettingsResource_RejectsDuplicateStatuses(t *testing.T) {
	t.Parallel()

	srv, state := newSeededMockSettingsServer(t)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(agent_settings.NewResource, agent_settings.NewDataSource),
		Steps: []resource.TestStep{
			contract.ExpectErrorStep(providertest.ProviderBlock(srv.URL)+`
resource "sreagent_agent_settings" "default" {
  tool_statuses = { MitigateIncident = true, mitigateincident = false }
}
`, regexp.MustCompile(`Duplicate Status Name`)),
		},
	})
	if state.putCalls.Load() != 0 {
		t.Fatal("conflicting statuses must not reach PUT")
	}
}

func TestUnit_AgentSettingsResource_HTMLResponseGuards(t *testing.T) {
	t.Parallel()

	srv, state := newSeededMockSettingsServer(t)
	cfg := providertest.ProviderBlock(srv.URL) + `
resource "sreagent_agent_settings" "default" {
  custom_instructions = "Keep responses concise."
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(agent_settings.NewResource, agent_settings.NewDataSource),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check:  resource.TestCheckResourceAttr("sreagent_agent_settings.default", "custom_instructions", "Keep responses concise."),
			},
			{
				PreConfig:   func() { state.setHTML(http.StatusOK) },
				Config:      cfg,
				ExpectError: regexp.MustCompile(`route unavailable`),
			},
			{
				PreConfig:   func() { state.setHTML(http.StatusNotFound) },
				Config:      cfg,
				ExpectError: regexp.MustCompile(`route unavailable`),
			},
			// Restore JSON and verify state was NOT dropped during HTML 200/404 errors.
			{
				PreConfig: func() { state.setHTML(0) },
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

func TestUnit_AgentSettingsResource_ExternalOwnershipProtection(t *testing.T) {
	t.Parallel()

	srv, state := newSeededMockSettingsServer(t)
	cfgV1 := providertest.ProviderBlock(srv.URL) + `
resource "sreagent_agent_settings" "default" {
  custom_instructions = "Managed instructions."
}
`
	cfgV2 := providertest.ProviderBlock(srv.URL) + `
resource "sreagent_agent_settings" "default" {
  custom_instructions = "Attempted overwrite of externally owned settings."
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(agent_settings.NewResource, agent_settings.NewDataSource),
		Steps: []resource.TestStep{
			{
				Config: cfgV1,
				Check:  resource.TestCheckResourceAttr("sreagent_agent_settings.default", "custom_instructions", "Managed instructions."),
			},
			{
				PreConfig: func() {
					state.setRaw(`{
						"name": "default",
						"type": "GlobalSettings",
						"properties": {
							"customInstructions": "Managed instructions.",
							"toolPermissions": {"allow": [], "ask": [], "deny": []},
							"toolStatuses": [],
							"skillStatuses": [],
							"approvalExpirationSetting": {"enabled": false, "approvalExpirationInMinutes": null},
							"sourcePluginInstallation": "contoso/governance-plugin@1.0.0"
						}
					}`)
				},
				Config:      cfgV2,
				ExpectError: regexp.MustCompile(`Externally Managed Agent Settings`),
			},
		},
	})
}

func TestUnit_AgentSettingsResource_ValidationErrors(t *testing.T) {
	t.Parallel()

	srv, _ := newSeededMockSettingsServer(t)
	providerBlock := providertest.ProviderBlock(srv.URL)

	cases := []struct {
		hcl  string
		want string
	}{
		{`
resource "sreagent_agent_settings" "default" {
  custom_instructions = "   "
}
`, `Invalid Blank Value`},
		{`
resource "sreagent_agent_settings" "default" {
  custom_instructions = "Hello {{name}}"
}
`, `Invalid Custom Instructions`},
		{`
resource "sreagent_agent_settings" "default" {
  approval_expiration = {
    enabled               = true
    expiration_in_minutes = 0
  }
}
`, `value must be between 1`},
		{`
resource "sreagent_agent_settings" "default" {
  approval_expiration = {
    enabled               = true
    expiration_in_minutes = 1441
  }
}
`, `value must be between 1`},
		{`
resource "sreagent_agent_settings" "default" {
  tool_permissions = {
    allow = ["Get*", "get*"]
  }
}
`, `differ only by letter case`},
		{`
resource "sreagent_agent_settings" "default" {
  tool_permissions = {
    allow = ["   "]
  }
}
`, `Invalid Blank Value`},
		{`
resource "sreagent_agent_settings" "default" {
  tool_statuses = {
    "" = true
  }
}
`, `Invalid Blank Value`},
	}
	for _, tc := range cases {
		providertest.ExpectConfigError(t, providertest.ProviderFactories(agent_settings.NewResource, agent_settings.NewDataSource), providerBlock+tc.hcl, regexp.MustCompile(tc.want))
	}

	// Terraform evaluates range() to build the 1,001 entries across both lists.
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(agent_settings.NewResource, agent_settings.NewDataSource),
		Steps: []resource.TestStep{
			contract.ExpectErrorStep(providerBlock+`
resource "sreagent_agent_settings" "default" {
  tool_permissions = {
    allow = [for i in range(600) : "allow${i}"]
    deny  = [for i in range(401) : "deny${i}"]
  }
}
`, regexp.MustCompile(`Too Many Tool Permission Entries`)),
		},
	})
}

func TestUnit_AgentSettingsDataSource_NotFoundReturnsDefaults(t *testing.T) {
	t.Parallel()

	srv, state := newSeededMockSettingsServer(t)
	state.setMissing()

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(agent_settings.NewResource, agent_settings.NewDataSource),
		Steps: []resource.TestStep{
			{
				Config: providertest.ProviderBlock(srv.URL) + `
data "sreagent_agent_settings" "current" {}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "id", "default"),
					resource.TestCheckNoResourceAttr("data.sreagent_agent_settings.current", "custom_instructions"),
					resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "tool_permissions.allow.#", "0"),
					resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "tool_permissions.ask.#", "0"),
					resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "tool_permissions.deny.#", "0"),
					resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "approval_expiration.enabled", "false"),
					resource.TestCheckNoResourceAttr("data.sreagent_agent_settings.current", "approval_expiration.expiration_in_minutes"),
					resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "tool_statuses.%", "0"),
					resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "mcp_tool_statuses.%", "0"),
					resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "custom_tool_statuses.%", "0"),
					resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "skill_statuses.%", "0"),
				),
			},
		},
	})
}

func TestUnit_AgentSettingsResource_MCPAndCustomToolStatuses(t *testing.T) {
	t.Parallel()

	var mu sync.Mutex
	mcpOverrides := map[string]string{}
	customOverrides := map[string]string{}
	mcpDefaults := map[string]string{"learn_docs_search": "disabled"}
	customDefaults := map[string]string{"check_health": "disabled"}

	writeOverrides := func(w http.ResponseWriter, m map[string]string) {
		type item struct {
			Name       string `json:"name"`
			Enablement string `json:"enablement"`
		}
		items := make([]item, 0, len(m))
		for k, v := range m {
			items = append(items, item{Name: k, Enablement: v})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"properties": map[string]any{"overrides": items},
		})
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		mu.Lock()
		defer mu.Unlock()
		switch r.URL.Path {
		case "/api/v2/extendedAgent/globalSettings/default":
			_, _ = w.Write([]byte(`{"name":"default","type":"GlobalSettings","properties":{"customInstructions":"","toolPermissions":{"allow":[],"ask":[],"deny":[]},"toolStatuses":[],"skillStatuses":[]}}`))
		case "/api/v2/extendedAgent/toolSettings/mcp", "/api/v2/extendedAgent/toolSettings/custom":
			target := mcpOverrides
			if strings.HasSuffix(r.URL.Path, "/custom") {
				target = customOverrides
			}
			if r.Method == http.MethodPatch {
				var body struct {
					Properties struct {
						Overrides []struct {
							Name       string `json:"name"`
							Enablement string `json:"enablement"`
						} `json:"overrides"`
					} `json:"properties"`
				}
				_ = json.NewDecoder(r.Body).Decode(&body)
				for _, ov := range body.Properties.Overrides {
					target[strings.ToLower(ov.Name)] = ov.Enablement
				}
			}
			writeOverrides(w, target)
		case "/api/v2/extendedAgent/toolInventories/mcp", "/api/v2/extendedAgent/toolInventories/custom":
			src := mcpDefaults
			if strings.HasSuffix(r.URL.Path, "/custom") {
				src = customDefaults
			}
			tools := make([]map[string]string, 0, len(src))
			for k, v := range src {
				tools = append(tools, map[string]string{"name": k, "defaultMode": v})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{
				"properties": map[string]any{"tools": tools},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	cfg := providertest.ProviderBlock(srv.URL) + `
resource "sreagent_agent_settings" "default" {
  mcp_tool_statuses = {
    learn_docs_search = true
  }
  custom_tool_statuses = {
    check_health = true
  }
}

data "sreagent_agent_settings" "current" {
  depends_on = [sreagent_agent_settings.default]
}
`
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(agent_settings.NewResource, agent_settings.NewDataSource),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_agent_settings.default", "mcp_tool_statuses.learn_docs_search", "true"),
					resource.TestCheckResourceAttr("sreagent_agent_settings.default", "custom_tool_statuses.check_health", "true"),
					resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "mcp_tool_statuses.learn_docs_search", "true"),
					resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "custom_tool_statuses.check_health", "true"),
				),
			},
			{
				// Simulate out-of-band reset to default (override cleared) and verify drift detection via inventory.
				PreConfig: func() {
					mu.Lock()
					delete(mcpOverrides, "learn_docs_search")
					mu.Unlock()
				},
				Config:             cfg,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}
