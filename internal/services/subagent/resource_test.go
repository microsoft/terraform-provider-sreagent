// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package subagent_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	tfresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/subagent"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

func boolPtr(v bool) *bool        { return &v }
func stringPtr(v string) *string  { return &v }
func floatPtr(v float64) *float64 { return &v }
func int64Ptr(v int64) *int64     { return &v }

// mockSubagentServer is a thread-safe in-memory SRE Agent data-plane server for unit contract tests.
type mockSubagentServer struct {
	mu               sync.Mutex
	subagents        map[string]client.SubagentEnvelope
	unmodeledProps   map[string]map[string]json.RawMessage
	putCount         int
	deleteCount      int
	failNext502      int
	returnHTMLStatus int // 0 = disabled, otherwise HTTP status returned with text/html body
	listEnvelopeMode string
	server           *httptest.Server
}

func newMockSubagentServer(t *testing.T) *mockSubagentServer {
	t.Helper()
	m := &mockSubagentServer{
		subagents:        make(map[string]client.SubagentEnvelope),
		unmodeledProps:   make(map[string]map[string]json.RawMessage),
		listEnvelopeMode: "value",
	}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockSubagentServer) url() string {
	return m.server.URL
}

func (m *mockSubagentServer) seed(env client.SubagentEnvelope) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if env.Type == "" {
		env.Type = "ExtendedAgent"
	}
	m.subagents[env.Name] = env
}

func (m *mockSubagentServer) get(name string) (client.SubagentEnvelope, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	env, ok := m.subagents[name]
	return env, ok
}

func (m *mockSubagentServer) remove(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.subagents, name)
}

func (m *mockSubagentServer) puts() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.putCount
}

func (m *mockSubagentServer) deletes() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.deleteCount
}

func (m *mockSubagentServer) setUnmodeledProp(name, key string, raw json.RawMessage) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.unmodeledProps[name] == nil {
		m.unmodeledProps[name] = make(map[string]json.RawMessage)
	}
	m.unmodeledProps[name][key] = raw
}

func (m *mockSubagentServer) getUnmodeledProp(name, key string) (json.RawMessage, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	props, ok := m.unmodeledProps[name]
	if !ok {
		return nil, false
	}
	v, ok := props[key]
	return v, ok
}

func (m *mockSubagentServer) setFailNext502(n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failNext502 = n
}

func (m *mockSubagentServer) setReturnHTMLStatus(status int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.returnHTMLStatus = status
}

func (m *mockSubagentServer) handle(w http.ResponseWriter, r *http.Request) {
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

	const prefix = "/api/v2/extendedAgent/agents"
	if r.URL.Path == prefix && r.Method == http.MethodGet {
		m.mu.Lock()
		items := make([]client.SubagentEnvelope, 0, len(m.subagents))
		for _, s := range m.subagents {
			items = append(items, s)
		}
		mode := m.listEnvelopeMode
		m.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		switch mode {
		case "array":
			_ = json.NewEncoder(w).Encode(items)
		case "values":
			_ = json.NewEncoder(w).Encode(map[string]any{"values": items})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"value": items})
		}
		return
	}

	if !strings.HasPrefix(r.URL.Path, prefix+"/") {
		http.NotFound(w, r)
		return
	}

	name := strings.TrimPrefix(r.URL.Path, prefix+"/")
	switch r.Method {
	case http.MethodGet:
		m.mu.Lock()
		env, ok := m.subagents[name]
		extras := m.unmodeledProps[name]
		m.mu.Unlock()
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if len(extras) == 0 {
			_ = json.NewEncoder(w).Encode(env)
			return
		}
		rawProps, _ := json.Marshal(env.Properties)
		propsMap := map[string]json.RawMessage{}
		_ = json.Unmarshal(rawProps, &propsMap)
		for k, v := range extras {
			propsMap[k] = v
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"name":       env.Name,
			"type":       env.Type,
			"properties": propsMap,
		})

	case http.MethodPut:
		var rawBody struct {
			Name       string                     `json:"name"`
			Type       string                     `json:"type"`
			Properties map[string]json.RawMessage `json:"properties"`
		}
		var env client.SubagentEnvelope
		if err := json.NewDecoder(r.Body).Decode(&rawBody); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		reencoded, _ := json.Marshal(rawBody)
		if err := json.Unmarshal(reencoded, &env); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		env.Name = name
		if env.Type == "" {
			env.Type = "ExtendedAgent"
		}
		// Simulate server-defaulted booleans returned by the live data plane when omitted.
		if env.Properties.AllowParallelToolCalls == nil {
			env.Properties.AllowParallelToolCalls = boolPtr(true)
		}
		if env.Properties.AllowAsSubagent == nil {
			env.Properties.AllowAsSubagent = boolPtr(true)
		}
		if env.Properties.AllowAsTopLevelAgent == nil {
			env.Properties.AllowAsTopLevelAgent = boolPtr(true)
		}
		// Simulate server hook normalization: empty hooks clear to null and omitted timeout defaults to 30.
		if env.Properties.Hooks != nil {
			if env.Properties.Hooks.IsEmpty() {
				env.Properties.Hooks = nil
			} else {
				defaultHookTimeouts := func(entries []client.HookDefinition) {
					for i := range entries {
						if entries[i].Timeout == nil {
							entries[i].Timeout = int64Ptr(30)
						}
					}
				}
				defaultHookTimeouts(env.Properties.Hooks.Start)
				defaultHookTimeouts(env.Properties.Hooks.PreToolUse)
				defaultHookTimeouts(env.Properties.Hooks.PostToolUse)
				defaultHookTimeouts(env.Properties.Hooks.Stop)
			}
		}

		// Record whether unmodeled server properties (such as grandfathered "handoffs" / "agentsAsTools",
		// "instructionsOverride", "customExtensionMeta", or "permissions") were sent on PUT.
		newExtras := make(map[string]json.RawMessage)
		for _, extraKey := range []string{"handoffs", "agentsAsTools", "instructionsOverride", "customExtensionMeta", "permissions"} {
			if val, ok := rawBody.Properties[extraKey]; ok {
				newExtras[extraKey] = val
			}
		}

		m.mu.Lock()
		m.subagents[name] = env
		if len(newExtras) > 0 {
			m.unmodeledProps[name] = newExtras
		} else {
			delete(m.unmodeledProps, name)
		}
		m.putCount++
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(env)

	case http.MethodDelete:
		m.mu.Lock()
		_, existed := m.subagents[name]
		delete(m.subagents, name)
		m.deleteCount++
		m.mu.Unlock()
		if !existed {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
			return
		}
		w.WriteHeader(http.StatusNoContent)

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

func TestUnit_SubagentResource_FullLifecycleContract(t *testing.T) {
	srv := newMockSubagentServer(t)

	createCfg := providerBlock(srv.url()) + `
resource "sreagent_subagent" "investigator" {
  name                = "incident-investigator"
  instructions        = "You are an Azure incident investigation specialist. Inspect resource health, recent deployments, and metrics with read-only tools."
  handoff_description = "Use for read-only Azure resource health and deployment investigation."
  tools               = ["RunAzCliReadCommands"]
  allowed_skills      = ["incident-triage"]
  enable_skills       = true
}
`

	updateCfg := providerBlock(srv.url()) + `
resource "sreagent_subagent" "investigator" {
  name                      = "incident-investigator"
  instructions              = "You are an Azure incident investigation specialist v2. Correlate resource health, logs, and recent deployments before summarizing findings."
  handoff_description       = "Use for read-only Azure health, log, and deployment investigation."
  tools                     = ["RunAzCliReadCommands", "ReadFile"]
  mcp_tools                 = ["kusto_query"]
  common_tools              = ["SearchDocs"]
  allowed_skills            = ["incident-triage", "deployment-correlation"]
  allow_parallel_tool_calls = false
  allow_as_top_level_agent  = false
  enable_skills             = true
  llm_model_name            = "gpt-4.1"
  temperature               = 0.2
}
`

	replaceCfg := providerBlock(srv.url()) + `
resource "sreagent_subagent" "investigator" {
  name                = "incident-investigator-v2"
  instructions        = "You are an Azure incident investigation specialist v2. Correlate resource health, logs, and recent deployments before summarizing findings."
  handoff_description = "Use for read-only Azure health, log, and deployment investigation."
  tools               = ["RunAzCliReadCommands"]
}
`

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		ProtoV6ProviderFactories: testProviderFactories(),
		ResourceAddress:          "sreagent_subagent.investigator",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "name", "incident-investigator"),
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "handoff_description", "Use for read-only Azure resource health and deployment investigation."),
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "tools.#", "1"),
			resource.TestCheckTypeSetElemAttr("sreagent_subagent.investigator", "tools.*", "RunAzCliReadCommands"),
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "allowed_skills.#", "1"),
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "allow_parallel_tool_calls", "true"),
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "allow_as_subagent", "true"),
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "allow_as_top_level_agent", "true"),
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "enable_skills", "true"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "name", "incident-investigator"),
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "handoff_description", "Use for read-only Azure health, log, and deployment investigation."),
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "tools.#", "2"),
			resource.TestCheckTypeSetElemAttr("sreagent_subagent.investigator", "tools.*", "ReadFile"),
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "mcp_tools.#", "1"),
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "common_tools.#", "1"),
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "allowed_skills.#", "2"),
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "allow_parallel_tool_calls", "false"),
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "allow_as_top_level_agent", "false"),
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "llm_model_name", "gpt-4.1"),
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "temperature", "0.2"),
		},
		ImportStateID:                        "incident-investigator",
		ImportStateVerifyIdentifierAttribute: "name",
		MutateOutOfBand: func() {
			env, ok := srv.get("incident-investigator")
			if !ok {
				t.Fatalf("expected incident-investigator to exist before out-of-band edit")
			}
			env.Properties.HandoffDescription = "Mutated out of band"
			env.Properties.Tools = []string{"ExternalTool"}
			env.Properties.AllowParallelToolCalls = boolPtr(true)
			srv.seed(env)
		},
		DeleteOutOfBand: func() {
			srv.remove("incident-investigator")
		},
		ReplaceConfig: replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "name", "incident-investigator-v2"),
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "tools.#", "1"),
			resource.TestCheckResourceAttr("sreagent_subagent.investigator", "allow_parallel_tool_calls", "true"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			if _, ok := srv.get("incident-investigator"); ok {
				return fmt.Errorf("subagent incident-investigator still exists after destroy")
			}
			if _, ok := srv.get("incident-investigator-v2"); ok {
				return fmt.Errorf("subagent incident-investigator-v2 still exists after destroy")
			}
			return nil
		},
	})
}

func TestUnit_SubagentResource_CreateAlreadyExistsRefused(t *testing.T) {
	srv := newMockSubagentServer(t)
	srv.seed(client.SubagentEnvelope{
		Name: "existing-subagent",
		Properties: client.SubagentProperties{
			Instructions:       "Existing unmanaged subagent instructions with sufficient length for validation.",
			HandoffDescription: "Pre-existing subagent",
		},
	})

	cfg := providerBlock(srv.url()) + `
resource "sreagent_subagent" "dup" {
  name                = "existing-subagent"
  instructions        = "Should not overwrite an existing subagent that Terraform does not yet manage."
  handoff_description = "Should not overwrite."
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			contract.ExpectErrorStep(cfg, regexp.MustCompile(`Subagent Already Exists[\s\S]*terraform\s+import`)),
		},
	})

	if srv.puts() != 0 {
		t.Fatalf("expected 0 PUT calls when pre-flight GET finds existing subagent, got %d", srv.puts())
	}
}

func TestUnit_SubagentResource_IdempotentDestroyAfterOutOfBand404(t *testing.T) {
	srv := newMockSubagentServer(t)

	cfg := providerBlock(srv.url()) + `
resource "sreagent_subagent" "ephemeral" {
  name                = "ephemeral-subagent"
  instructions        = "Temporary subagent used to verify idempotent destroy after out-of-band deletion."
  handoff_description = "Will be removed out of band before destroy."
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check:  resource.TestCheckResourceAttr("sreagent_subagent.ephemeral", "name", "ephemeral-subagent"),
			},
			{
				PreConfig: func() {
					srv.remove("ephemeral-subagent")
				},
				Config:  cfg,
				Destroy: true,
			},
		},
	})
}

func TestUnit_SubagentResource_GatewayResilienceAndHTML404PreservesState(t *testing.T) {
	srv := newMockSubagentServer(t)

	cfg := providerBlock(srv.url()) + `
resource "sreagent_subagent" "resilient" {
  name                = "resilient-subagent"
  instructions        = "Subagent used to verify gateway retry behavior and HTML 404 state preservation."
  handoff_description = "Verifies gateway retry and HTML error handling."
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			// Transient 502 on pre-flight GET retries cleanly and succeeds.
			{
				PreConfig: func() {
					srv.setFailNext502(2)
				},
				Config: cfg,
				Check:  resource.TestCheckResourceAttr("sreagent_subagent.resilient", "name", "resilient-subagent"),
			},
			// 200 OK HTML response triggers ErrRouteUnavailable and does NOT silently remove state.
			{
				PreConfig: func() {
					srv.setReturnHTMLStatus(http.StatusOK)
				},
				Config:      cfg,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`route unavailable`),
			},
			// 404 Not Found HTML response ALSO triggers ErrRouteUnavailable (NOT ErrNotFound)
			// and must preserve Terraform state rather than dropping the resource.
			{
				PreConfig: func() {
					srv.setReturnHTMLStatus(http.StatusNotFound)
				},
				Config:      cfg,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`route unavailable`),
			},
			// Restoring JSON responses proves state was never dropped: re-plan is completely empty.
			{
				PreConfig: func() {
					srv.setReturnHTMLStatus(0)
				},
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		},
	})
}

func TestUnit_SubagentResource_ExternallyOwnedRefused(t *testing.T) {
	baseInstructions := "Initially managed by Terraform for verifying external ownership protection."

	cases := []struct {
		name         string
		subagentName string
		props        client.SubagentProperties
		wantMatch    string
	}{
		{
			name:         "plugin-installed subagent refused on Read",
			subagentName: "plugin-owned-subagent",
			props: client.SubagentProperties{
				Instructions:       baseInstructions,
				HandoffDescription: "Managed by a plugin",
				OwnershipFields:    client.OwnershipFields{SourcePluginInstallation: "contoso/plugin@1.0.0"},
			},
			wantMatch: `Externally Managed Subagent[\s\S]*sourcePluginInstallation`,
		},
		{
			name:         "workspace-backed subagent refused on Read",
			subagentName: "workspace-owned-subagent",
			props: client.SubagentProperties{
				Instructions:       baseInstructions,
				HandoffDescription: "Backed by workspace",
				OwnershipFields:    client.OwnershipFields{WorkspacePath: "/workspace/agents/workspace-owned-subagent"},
			},
			wantMatch: `Externally Managed Subagent[\s\S]*workspacePath`,
		},
		{
			name:         "repository-managed subagent refused on Read",
			subagentName: "repo-owned-subagent",
			props: client.SubagentProperties{
				Instructions:       baseInstructions,
				HandoffDescription: "Synced from a source code repository",
				OwnershipFields:    client.OwnershipFields{SourceCodeRepo: "https://github.com/contoso/sre-agents"},
			},
			wantMatch: `Externally Managed Subagent[\s\S]*sourceCodeRepo`,
		},
		{
			name:         "built-in subagent refused on Read",
			subagentName: "builtin-subagent",
			props: client.SubagentProperties{
				Instructions:       baseInstructions,
				HandoffDescription: "Built-in subagent",
				IsBuiltIn:          boolPtr(true),
			},
			wantMatch: `Externally Managed Subagent[\s\S]*isBuiltIn=true`,
		},
		{
			name:         "system subagent refused on Read",
			subagentName: "system-subagent",
			props: client.SubagentProperties{
				Instructions:       baseInstructions,
				HandoffDescription: "System subagent",
				IsSystem:           boolPtr(true),
			},
			wantMatch: `Externally Managed Subagent[\s\S]*isSystem=true`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := newMockSubagentServer(t)

			cfg := providerBlock(srv.url()) + fmt.Sprintf(`
resource "sreagent_subagent" "managed" {
  name                = %q
  instructions        = %q
  handoff_description = "Initially managed by Terraform."
}
`, tc.subagentName, baseInstructions)

			updateCfg := providerBlock(srv.url()) + fmt.Sprintf(`
resource "sreagent_subagent" "managed" {
  name                = %q
  instructions        = %q
  handoff_description = "Attempted update to externally managed subagent."
}
`, tc.subagentName, baseInstructions)

			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviderFactories(),
				Steps: []resource.TestStep{
					{
						Config: cfg,
						Check:  resource.TestCheckResourceAttr("sreagent_subagent.managed", "name", tc.subagentName),
					},
					{
						PreConfig: func() {
							srv.seed(client.SubagentEnvelope{
								Name:       tc.subagentName,
								Properties: tc.props,
							})
						},
						Config:      updateCfg,
						ExpectError: regexp.MustCompile(tc.wantMatch),
					},
					// Destroying an externally owned subagent removes only Terraform state and skips remote DELETE.
					{
						Config:  cfg,
						Destroy: true,
					},
				},
			})

			if srv.deletes() != 0 {
				t.Fatalf("expected 0 remote DELETE calls for externally owned subagent, got %d", srv.deletes())
			}
			if _, ok := srv.get(tc.subagentName); !ok {
				t.Fatalf("expected externally owned subagent %q to remain intact on server", tc.subagentName)
			}
		})
	}
}

func TestUnit_SubagentResource_UpdatePreservesUnmodeledProperties(t *testing.T) {
	srv := newMockSubagentServer(t)

	initialCfg := providerBlock(srv.url()) + `
resource "sreagent_subagent" "portal" {
  name                = "portal-subagent"
  instructions        = "Initial instructions long enough to satisfy the minimum 50 character validation."
  handoff_description = "Initial handoff description."
}
`

	updatedCfg := providerBlock(srv.url()) + `
resource "sreagent_subagent" "portal" {
  name                = "portal-subagent"
  instructions        = "Updated instructions long enough to satisfy the minimum 50 character validation."
  handoff_description = "Initial handoff description."
  hooks = {
    pre_tool_use = [
      {
        type    = "command"
        command = "echo check"
      },
    ]
  }
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: initialCfg,
				Check:  resource.TestCheckResourceAttr("sreagent_subagent.portal", "name", "portal-subagent"),
			},
			{
				PreConfig: func() {
					srv.setUnmodeledProp("portal-subagent", "instructionsOverride", json.RawMessage(`"override-template"`))
					srv.setUnmodeledProp("portal-subagent", "customExtensionMeta", json.RawMessage(`{"owner":"platform"}`))
					srv.setUnmodeledProp("portal-subagent", "permissions", json.RawMessage(`{"allow":["ReadFile"]}`))
				},
				Config: updatedCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_subagent.portal", "instructions", "Updated instructions long enough to satisfy the minimum 50 character validation."),
					resource.TestCheckResourceAttr("sreagent_subagent.portal", "hooks.pre_tool_use.#", "1"),
				),
			},
		},
	})

	overrideRaw, ok := srv.getUnmodeledProp("portal-subagent", "instructionsOverride")
	if !ok || !strings.Contains(string(overrideRaw), "override-template") {
		t.Fatalf("expected unmodeled instructionsOverride property to survive Terraform update, got ok=%v raw=%s", ok, string(overrideRaw))
	}
	metaRaw, ok := srv.getUnmodeledProp("portal-subagent", "customExtensionMeta")
	if !ok || !strings.Contains(string(metaRaw), "platform") {
		t.Fatalf("expected unmodeled customExtensionMeta property to survive Terraform update, got ok=%v raw=%s", ok, string(metaRaw))
	}
	permissionsRaw, ok := srv.getUnmodeledProp("portal-subagent", "permissions")
	if !ok || !strings.Contains(string(permissionsRaw), "ReadFile") {
		t.Fatalf("expected unmodeled permissions property to survive Terraform update, got ok=%v raw=%s", ok, string(permissionsRaw))
	}
}

func TestUnit_SubagentResource_UpdatePreservesGrandfatheredHandoffsAndAgentsAsTools(t *testing.T) {
	srv := newMockSubagentServer(t)

	initialCfg := providerBlock(srv.url()) + `
resource "sreagent_subagent" "legacy" {
  name                = "legacy-subagent"
  instructions        = "Initial instructions long enough to satisfy the minimum 50 character validation."
  handoff_description = "Initial handoff description."
}
`

	updatedCfg := providerBlock(srv.url()) + `
resource "sreagent_subagent" "legacy" {
  name                = "legacy-subagent"
  instructions        = "Updated instructions long enough to satisfy the minimum 50 character validation."
  handoff_description = "Updated handoff description."
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: initialCfg,
				Check:  resource.TestCheckResourceAttr("sreagent_subagent.legacy", "name", "legacy-subagent"),
			},
			{
				PreConfig: func() {
					srv.setUnmodeledProp("legacy-subagent", "handoffs", json.RawMessage(`["legacy-target"]`))
					srv.setUnmodeledProp("legacy-subagent", "agentsAsTools", json.RawMessage(`[{"agentName":"legacy-helper","toolName":"help","toolDescription":"Legacy helper"}]`))
				},
				Config: updatedCfg,
				Check:  resource.TestCheckResourceAttr("sreagent_subagent.legacy", "handoff_description", "Updated handoff description."),
			},
		},
	})

	handoffsRaw, ok := srv.getUnmodeledProp("legacy-subagent", "handoffs")
	if !ok || !strings.Contains(string(handoffsRaw), "legacy-target") {
		t.Fatalf("expected grandfathered unmodeled handoffs property to survive Terraform update, got ok=%v raw=%s", ok, string(handoffsRaw))
	}
	agentsAsToolsRaw, ok := srv.getUnmodeledProp("legacy-subagent", "agentsAsTools")
	if !ok || !strings.Contains(string(agentsAsToolsRaw), "legacy-helper") {
		t.Fatalf("expected grandfathered unmodeled agentsAsTools property to survive Terraform update, got ok=%v raw=%s", ok, string(agentsAsToolsRaw))
	}
}

func TestUnit_SubagentResource_V2DeclarativeFieldsLifecycleAndClear(t *testing.T) {
	srv := newMockSubagentServer(t)

	createCfg := providerBlock(srv.url()) + `
resource "sreagent_subagent" "v2" {
  name                = "v2-investigator"
  instructions        = "You are a V2 declarative subagent specialist. Inspect Azure resources with read-only tools and report findings."
  handoff_description = "Use for V2 declarative field lifecycle tests."
  common_prompts      = ["citation-rules"]
  connectors          = ["kusto-prod"]
}
`

	updateCfg := providerBlock(srv.url()) + `
resource "sreagent_subagent" "v2" {
  name                = "v2-investigator"
  instructions        = "You are a V2 declarative subagent specialist. Inspect Azure resources with read-only tools and report findings."
  handoff_description = "Use for V2 declarative field lifecycle tests."
  common_prompts      = ["citation-rules", "escalation-format"]
  connectors          = ["kusto-prod", "metrics-prod"]
}
`

	clearCfg := providerBlock(srv.url()) + `
resource "sreagent_subagent" "v2" {
  name                = "v2-investigator"
  instructions        = "You are a V2 declarative subagent specialist. Inspect Azure resources with read-only tools and report findings."
  handoff_description = "Use for V2 declarative field lifecycle tests."
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: createCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_subagent.v2", "common_prompts.#", "1"),
					resource.TestCheckTypeSetElemAttr("sreagent_subagent.v2", "common_prompts.*", "citation-rules"),
					resource.TestCheckResourceAttr("sreagent_subagent.v2", "connectors.#", "1"),
					resource.TestCheckTypeSetElemAttr("sreagent_subagent.v2", "connectors.*", "kusto-prod"),
				),
			},
			contract.EmptyPlanStep(createCfg),
			contract.ExpectActionStep(updateCfg, "sreagent_subagent.v2", plancheck.ResourceActionUpdate,
				resource.TestCheckResourceAttr("sreagent_subagent.v2", "common_prompts.#", "2"),
				resource.TestCheckTypeSetElemAttr("sreagent_subagent.v2", "common_prompts.*", "escalation-format"),
				resource.TestCheckResourceAttr("sreagent_subagent.v2", "connectors.#", "2"),
				resource.TestCheckTypeSetElemAttr("sreagent_subagent.v2", "connectors.*", "metrics-prod"),
			),
			contract.EmptyPlanStep(updateCfg),
			{
				ResourceName:                         "sreagent_subagent.v2",
				ImportState:                          true,
				ImportStateId:                        "v2-investigator",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "name",
			},
			// Clearing optional V2 set fields removes them in place on the server and yields an empty follow-up plan.
			contract.ExpectActionStep(clearCfg, "sreagent_subagent.v2", plancheck.ResourceActionUpdate,
				resource.TestCheckNoResourceAttr("sreagent_subagent.v2", "common_prompts"),
				resource.TestCheckNoResourceAttr("sreagent_subagent.v2", "connectors"),
				func(_ *terraform.State) error {
					env, ok := srv.get("v2-investigator")
					if !ok {
						return fmt.Errorf("expected v2-investigator to exist after clearing")
					}
					if len(env.Properties.CommonPrompts) != 0 || len(env.Properties.Connectors) != 0 {
						return fmt.Errorf("expected cleared V2 properties on server, got %+v", env.Properties)
					}
					return nil
				},
			),
			contract.EmptyPlanStep(clearCfg),
		},
	})
}

func TestUnit_SubagentResource_V2DeclarativeFieldsValidation(t *testing.T) {
	srv := newMockSubagentServer(t)

	base := func(extraHCL string) string {
		return providerBlock(srv.url()) + fmt.Sprintf(`
resource "sreagent_subagent" "invalid" {
  name                = "invalid-v2-subagent"
  instructions        = "Subagent instructions long enough to satisfy the minimum 50 character validation."
  handoff_description = "Tests V2 declarative field validation."
%s
}
`, extraHCL)
	}

	cases := []struct {
		name      string
		extraHCL  string
		wantError string
	}{
		{
			name:      "blank common_prompts element",
			extraHCL:  `  common_prompts = ["  "]`,
			wantError: `Invalid Blank Value`,
		},
		{
			name:      "blank connectors element",
			extraHCL:  `  connectors = [""]`,
			wantError: `Invalid Blank Value`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviderFactories(),
				Steps: []resource.TestStep{
					contract.ExpectErrorStep(base(tc.extraHCL), regexp.MustCompile(tc.wantError)),
				},
			})
		})
	}
}

func TestUnit_SubagentResource_HooksLifecycleAndClear(t *testing.T) {
	srv := newMockSubagentServer(t)

	createCfg := providerBlock(srv.url()) + `
resource "sreagent_subagent" "hooked" {
  name                = "hooked-investigator"
  instructions        = "You are a hooked subagent specialist. Inspect Azure resources with read-only tools and report findings."
  handoff_description = "Use for hooked subagent lifecycle tests."
  tools               = ["RunAzCliReadCommands"]

  hooks = {
    pre_tool_use = [
      {
        type      = "command"
        matcher   = "RunAzCli.*"
        fail_mode = "block"
        script    = "#!/usr/bin/env python3\nprint('ok')"
      },
    ]
    stop = [
      {
        type           = "prompt"
        prompt         = "Verify every finding cites a tool output."
        fail_mode      = "Allow"
        max_rejections = 2
      },
    ]
  }
}
`

	updateCfg := providerBlock(srv.url()) + `
resource "sreagent_subagent" "hooked" {
  name                = "hooked-investigator"
  instructions        = "You are a hooked subagent specialist. Inspect Azure resources with read-only tools and report findings."
  handoff_description = "Use for hooked subagent lifecycle tests."
  tools               = ["RunAzCliReadCommands"]

  hooks = {
    start = [
      {
        type      = "prompt"
        prompt    = "Summarize active incident context before starting."
        fail_mode = "Allow"
        model     = "gpt-4.1"
        sources   = ["Incident", "Portal"]
      },
    ]
    pre_tool_use = [
      {
        type      = "command"
        matcher   = "B.*"
        fail_mode = "block"
        command   = "echo first"
        timeout   = 15
      },
      {
        type      = "command"
        matcher   = "A.*"
        fail_mode = "Allow"
        script    = "#!/bin/bash\nexit 0"
      },
    ]
    post_tool_use = [
      {
        type      = "command"
        matcher   = "*"
        fail_mode = "Allow"
        command   = "echo post-check"
        timeout   = 20
      },
    ]
    stop = [
      {
        type           = "prompt"
        prompt         = "Verify every finding cites an Azure resource ID."
        fail_mode      = "Block"
        timeout        = 45
        max_rejections = 3
      },
    ]
  }
}
`

	clearCfg := providerBlock(srv.url()) + `
resource "sreagent_subagent" "hooked" {
  name                = "hooked-investigator"
  instructions        = "You are a hooked subagent specialist. Inspect Azure resources with read-only tools and report findings."
  handoff_description = "Use for hooked subagent lifecycle tests."
  tools               = ["RunAzCliReadCommands"]
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: createCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.pre_tool_use.#", "1"),
					resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.pre_tool_use.0.type", "command"),
					resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.pre_tool_use.0.matcher", "RunAzCli.*"),
					resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.pre_tool_use.0.fail_mode", "block"),
					resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.pre_tool_use.0.timeout", "30"),
					resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.stop.#", "1"),
					resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.stop.0.max_rejections", "2"),
					resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.stop.0.timeout", "30"),
					resource.TestCheckNoResourceAttr("sreagent_subagent.hooked", "hooks.start"),
					resource.TestCheckNoResourceAttr("sreagent_subagent.hooked", "hooks.post_tool_use"),
				),
			},
			contract.EmptyPlanStep(createCfg),
			contract.ExpectActionStep(updateCfg, "sreagent_subagent.hooked", plancheck.ResourceActionUpdate,
				resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.start.#", "1"),
				resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.start.0.model", "gpt-4.1"),
				resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.start.0.sources.#", "2"),
				resource.TestCheckTypeSetElemAttr("sreagent_subagent.hooked", "hooks.start.0.sources.*", "Incident"),
				resource.TestCheckTypeSetElemAttr("sreagent_subagent.hooked", "hooks.start.0.sources.*", "Portal"),
				// Verify list order is preserved in pre_tool_use.
				resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.pre_tool_use.#", "2"),
				resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.pre_tool_use.0.command", "echo first"),
				resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.pre_tool_use.0.timeout", "15"),
				resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.pre_tool_use.1.matcher", "A.*"),
				resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.pre_tool_use.1.timeout", "30"),
				resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.post_tool_use.#", "1"),
				resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.post_tool_use.0.matcher", "*"),
				resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.post_tool_use.0.timeout", "20"),
				resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.stop.0.timeout", "45"),
				resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.stop.0.max_rejections", "3"),
			),
			contract.EmptyPlanStep(updateCfg),
			{
				ResourceName:                         "sreagent_subagent.hooked",
				ImportState:                          true,
				ImportStateId:                        "hooked-investigator",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "name",
			},
			// Out-of-band hook drift is detected and reconciled.
			{
				PreConfig: func() {
					env, ok := srv.get("hooked-investigator")
					if !ok {
						t.Fatalf("expected hooked-investigator to exist")
					}
					env.Properties.Hooks = &client.SubagentHooks{
						PreToolUse: []client.HookDefinition{
							{Type: "command", Command: stringPtr("echo drifted"), Timeout: int64Ptr(30)},
						},
					}
					srv.seed(env)
				},
				Config: updateCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_subagent.hooked", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.TestCheckResourceAttr("sreagent_subagent.hooked", "hooks.pre_tool_use.0.command", "echo first"),
			},
			contract.EmptyPlanStep(updateCfg),
			// Removing hooks clears them in place on the server.
			contract.ExpectActionStep(clearCfg, "sreagent_subagent.hooked", plancheck.ResourceActionUpdate,
				resource.TestCheckNoResourceAttr("sreagent_subagent.hooked", "hooks"),
				func(_ *terraform.State) error {
					env, ok := srv.get("hooked-investigator")
					if !ok {
						return fmt.Errorf("expected hooked-investigator to exist after clearing hooks")
					}
					if env.Properties.Hooks != nil {
						return fmt.Errorf("expected server hooks to be nil after clearing, got %+v", env.Properties.Hooks)
					}
					return nil
				},
			),
			contract.EmptyPlanStep(clearCfg),
		},
	})
}

func TestUnit_SubagentResource_HooksValidation(t *testing.T) {
	srv := newMockSubagentServer(t)

	base := func(hooksBlock string) string {
		return providerBlock(srv.url()) + fmt.Sprintf(`
resource "sreagent_subagent" "invalid" {
  name                = "invalid-hooks-subagent"
  instructions        = "Subagent instructions long enough to satisfy the minimum 50 character validation."
  handoff_description = "Tests subagent hooks validation."
  hooks = {
%s
  }
}
`, hooksBlock)
	}

	cases := []struct {
		name      string
		hooksHCL  string
		wantError string
	}{
		{
			name:      "prompt hook missing prompt",
			hooksHCL:  `stop = [{ type = "prompt" }]`,
			wantError: `Missing Prompt for Prompt Hook`,
		},
		{
			name:      "prompt hook with command",
			hooksHCL:  `stop = [{ type = "prompt", prompt = "Check.", command = "echo x" }]`,
			wantError: `Unexpected Command on Prompt Hook`,
		},
		{
			name:      "prompt hook with script",
			hooksHCL:  `stop = [{ type = "prompt", prompt = "Check.", script = "#!/bin/bash\necho x" }]`,
			wantError: `Unexpected Script on Prompt Hook`,
		},
		{
			name:      "command hook with prompt",
			hooksHCL:  `pre_tool_use = [{ type = "command", command = "echo x", prompt = "Check." }]`,
			wantError: `Unexpected Prompt on Command Hook`,
		},
		{
			name:      "command hook missing command and script",
			hooksHCL:  `pre_tool_use = [{ type = "command" }]`,
			wantError: `Missing Command or Script for Command Hook`,
		},
		{
			name:      "command hook with both command and script",
			hooksHCL:  `pre_tool_use = [{ type = "command", command = "echo a", script = "#!/bin/bash\necho b" }]`,
			wantError: `Conflicting Command and Script`,
		},
		{
			name:      "command script without valid shebang",
			hooksHCL:  `pre_tool_use = [{ type = "command", script = "echo no-shebang" }]`,
			wantError: `Invalid Hook Script Shebang`,
		},
		{
			name:      "post_tool_use missing matcher",
			hooksHCL:  `post_tool_use = [{ type = "prompt", prompt = "Inspect output." }]`,
			wantError: `Missing Matcher for PostToolUse Hook`,
		},
		{
			name:      "max_rejections outside stop",
			hooksHCL:  `pre_tool_use = [{ type = "prompt", prompt = "Check tool.", max_rejections = 2 }]`,
			wantError: `Invalid max_rejections for Hook Event`,
		},
		{
			name:      "sources outside start",
			hooksHCL:  `stop = [{ type = "prompt", prompt = "Check finish.", sources = ["Incident"] }]`,
			wantError: `Invalid sources for Hook Event`,
		},
		{
			name:      "invalid fail_mode",
			hooksHCL:  `pre_tool_use = [{ type = "command", command = "echo ok", fail_mode = "ignore" }]`,
			wantError: `Invalid Attribute Value Match`,
		},
		{
			name:      "timeout below 1",
			hooksHCL:  `pre_tool_use = [{ type = "command", command = "echo ok", timeout = 0 }]`,
			wantError: `Invalid Attribute Value`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviderFactories(),
				Steps: []resource.TestStep{
					contract.ExpectErrorStep(base(tc.hooksHCL), regexp.MustCompile(tc.wantError)),
				},
			})
		})
	}
}

func TestUnit_SubagentResource_ImportInvalidID(t *testing.T) {
	t.Parallel()

	invalidIDs := []string{
		"",
		"   ",
		"../escape",
		"dir/subagent",
		`dir\subagent`,
		"-leading-hyphen",
		"has space",
	}

	res := subagent.NewResource().(tfresource.ResourceWithImportState)
	for _, id := range invalidIDs {
		t.Run(fmt.Sprintf("id=%q", id), func(t *testing.T) {
			t.Parallel()
			var resp tfresource.ImportStateResponse
			res.ImportState(context.Background(), tfresource.ImportStateRequest{ID: id}, &resp)
			if !resp.Diagnostics.HasError() {
				t.Fatalf("ImportState(%q) expected error diagnostic, got none", id)
			}
		})
	}
}

func TestUnit_SubagentDataSources(t *testing.T) {
	srv := newMockSubagentServer(t)
	srv.seed(client.SubagentEnvelope{
		Name: "zeta-agent",
		Properties: client.SubagentProperties{
			Instructions:           "Zeta subagent instructions with enough text to describe its diagnostic responsibilities.",
			HandoffDescription:     "Zeta handoff description",
			Tools:                  []string{"RunAzCliReadCommands"},
			AllowParallelToolCalls: boolPtr(false),
			AllowAsSubagent:        boolPtr(true),
			AllowAsTopLevelAgent:   boolPtr(true),
		},
	})
	srv.seed(client.SubagentEnvelope{
		Name: "alpha-agent",
		Properties: client.SubagentProperties{
			Instructions:           "Alpha subagent instructions with enough text to describe its diagnostic responsibilities.",
			HandoffDescription:     "Alpha handoff description",
			Tools:                  []string{"RunAzCliReadCommands", "ReadFile"},
			MCPTools:               []string{"kusto_query"},
			CommonPrompts:          []string{"citation-rules"},
			Connectors:             []string{"kusto-prod"},
			AllowedSkills:          []string{"incident-triage"},
			AllowParallelToolCalls: boolPtr(true),
			AllowAsSubagent:        boolPtr(true),
			AllowAsTopLevelAgent:   boolPtr(false),
			EnableSkills:           boolPtr(true),
			LLMModelName:           stringPtr("gpt-4.1"),
			Temperature:            floatPtr(0.1),
			Hooks: &client.SubagentHooks{
				PreToolUse: []client.HookDefinition{
					{
						Type:     "command",
						Matcher:  stringPtr("RunAzCli.*"),
						FailMode: stringPtr("block"),
						Timeout:  int64Ptr(30),
						Script:   stringPtr("#!/bin/bash\nexit 0"),
					},
				},
				Stop: []client.HookDefinition{
					{
						Type:          "prompt",
						Prompt:        stringPtr("Verify evidence citations."),
						FailMode:      stringPtr("Allow"),
						Timeout:       int64Ptr(45),
						MaxRejections: int64Ptr(2),
					},
				},
			},
		},
	})

	cfg := providerBlock(srv.url()) + `
data "sreagent_subagent" "one" {
  name = "alpha-agent"
}

data "sreagent_subagents" "all" {}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.sreagent_subagent.one", "name", "alpha-agent"),
					resource.TestCheckResourceAttr("data.sreagent_subagent.one", "handoff_description", "Alpha handoff description"),
					resource.TestCheckResourceAttr("data.sreagent_subagent.one", "tools.#", "2"),
					resource.TestCheckResourceAttr("data.sreagent_subagent.one", "mcp_tools.#", "1"),
					resource.TestCheckResourceAttr("data.sreagent_subagent.one", "common_prompts.#", "1"),
					resource.TestCheckTypeSetElemAttr("data.sreagent_subagent.one", "common_prompts.*", "citation-rules"),
					resource.TestCheckResourceAttr("data.sreagent_subagent.one", "connectors.#", "1"),
					resource.TestCheckTypeSetElemAttr("data.sreagent_subagent.one", "connectors.*", "kusto-prod"),
					resource.TestCheckResourceAttr("data.sreagent_subagent.one", "allowed_skills.#", "1"),
					resource.TestCheckResourceAttr("data.sreagent_subagent.one", "allow_parallel_tool_calls", "true"),
					resource.TestCheckResourceAttr("data.sreagent_subagent.one", "allow_as_top_level_agent", "false"),
					resource.TestCheckResourceAttr("data.sreagent_subagent.one", "enable_skills", "true"),
					resource.TestCheckResourceAttr("data.sreagent_subagent.one", "llm_model_name", "gpt-4.1"),
					resource.TestCheckResourceAttr("data.sreagent_subagent.one", "temperature", "0.1"),
					resource.TestCheckResourceAttr("data.sreagent_subagent.one", "hooks.pre_tool_use.#", "1"),
					resource.TestCheckResourceAttr("data.sreagent_subagent.one", "hooks.pre_tool_use.0.type", "command"),
					resource.TestCheckResourceAttr("data.sreagent_subagent.one", "hooks.pre_tool_use.0.matcher", "RunAzCli.*"),
					resource.TestCheckResourceAttr("data.sreagent_subagent.one", "hooks.pre_tool_use.0.fail_mode", "block"),
					resource.TestCheckResourceAttr("data.sreagent_subagent.one", "hooks.pre_tool_use.0.timeout", "30"),
					resource.TestCheckResourceAttr("data.sreagent_subagent.one", "hooks.stop.#", "1"),
					resource.TestCheckResourceAttr("data.sreagent_subagent.one", "hooks.stop.0.max_rejections", "2"),
					// sreagent_subagents returns deterministically sorted list by name.
					resource.TestCheckResourceAttr("data.sreagent_subagents.all", "subagents.#", "2"),
					resource.TestCheckResourceAttr("data.sreagent_subagents.all", "subagents.0.name", "alpha-agent"),
					resource.TestCheckResourceAttr("data.sreagent_subagents.all", "subagents.0.common_prompts.#", "1"),
					resource.TestCheckResourceAttr("data.sreagent_subagents.all", "subagents.0.connectors.#", "1"),
					resource.TestCheckResourceAttr("data.sreagent_subagents.all", "subagents.0.hooks.pre_tool_use.#", "1"),
					resource.TestCheckResourceAttr("data.sreagent_subagents.all", "subagents.0.hooks.stop.#", "1"),
					resource.TestCheckResourceAttr("data.sreagent_subagents.all", "subagents.1.name", "zeta-agent"),
					resource.TestCheckResourceAttr("data.sreagent_subagents.all", "subagents.1.common_prompts.#", "0"),
					resource.TestCheckResourceAttr("data.sreagent_subagents.all", "subagents.1.connectors.#", "0"),
					resource.TestCheckNoResourceAttr("data.sreagent_subagents.all", "subagents.1.hooks"),
				),
			},
		},
	})
}
