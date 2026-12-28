// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package builtin_agent_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/builtin_agent"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

const (
	triage       = "azsre_incident_triage"
	investigator = "azsre_incident_investigator"
	addr         = "sreagent_builtin_agent.test"
)

type mockBuiltinAgentServer struct {
	mu         sync.Mutex
	items      map[string]client.BuiltinAgentProperties
	resetCount int
	server     *httptest.Server
}

func shippedProperties(name string) client.BuiltinAgentProperties {
	return client.BuiltinAgentProperties{
		DisplayName:          strings.ReplaceAll(strings.TrimPrefix(name, "azsre_"), "_", " "),
		Description:          "Ships with the product.",
		Instructions:         "Follow the shipped procedure.",
		AllowAsTopLevelAgent: true,
	}
}

func newMockBuiltinAgentServer(t *testing.T) *mockBuiltinAgentServer {
	t.Helper()
	m := &mockBuiltinAgentServer{items: map[string]client.BuiltinAgentProperties{
		triage:       shippedProperties(triage),
		investigator: shippedProperties(investigator),
	}}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockBuiltinAgentServer) mutateTriage(change func(*client.BuiltinAgentProperties)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	props := m.items[triage]
	change(&props)
	m.items[triage] = props
}

func (m *mockBuiltinAgentServer) handle(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+providertest.MockToken {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	name := strings.TrimPrefix(r.URL.Path, "/api/v2/extendedAgent/builtInAgents/")
	props, ok := m.items[name]
	w.Header().Set("Content-Type", "application/json")
	if !ok {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"error":{"code":"BuiltInAgentNotFound","message":"not found"}}`))
		return
	}

	switch r.Method {
	case http.MethodGet:
	case http.MethodPatch:
		var req struct {
			Properties struct {
				CustomInstructions   *string `json:"customInstructions"`
				AllowAsTopLevelAgent *bool   `json:"allowAsTopLevelAgent"`
				AllowAsSubagent      *bool   `json:"allowAsSubagent"`
			} `json:"properties"`
		}
		// Decode over current values: omission preserves them, null restores defaults.
		req.Properties.CustomInstructions = props.CustomInstructions
		req.Properties.AllowAsTopLevelAgent = new(props.AllowAsTopLevelAgent)
		req.Properties.AllowAsSubagent = new(props.AllowAsSubagent)
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		shipped := shippedProperties(name)
		props.CustomInstructions = req.Properties.CustomInstructions
		props.AllowAsTopLevelAgent = shipped.AllowAsTopLevelAgent
		if v := req.Properties.AllowAsTopLevelAgent; v != nil {
			props.AllowAsTopLevelAgent = *v
		}
		props.AllowAsSubagent = shipped.AllowAsSubagent
		if v := req.Properties.AllowAsSubagent; v != nil {
			props.AllowAsSubagent = *v
		}
		m.items[name] = props
	case http.MethodDelete:
		m.resetCount++
		props = shippedProperties(name)
		m.items[name] = props
	default:
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	_ = json.NewEncoder(w).Encode(client.BuiltinAgentEnvelope{Name: name, Type: "BuiltInAgent", Properties: props})
}

func TestUnit_BuiltinAgentResource_LifecycleContract(t *testing.T) {
	t.Parallel()

	srv := newMockBuiltinAgentServer(t)
	block := providertest.ProviderBlock(srv.server.URL)

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		ProtoV6ProviderFactories: providertest.ProviderFactories(builtin_agent.NewResource, builtin_agent.NewDataSource),
		ResourceAddress:          addr,
		CreateConfig: block + `
resource "sreagent_builtin_agent" "test" {
  name                = "azsre_incident_triage"
  custom_instructions = "Page the on-call engineer for Sev1 only."
}
`,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(addr, "custom_instructions", "Page the on-call engineer for Sev1 only."),
			resource.TestCheckNoResourceAttr(addr, "allow_as_top_level_agent"),
			resource.TestCheckNoResourceAttr(addr, "allow_as_subagent"),
		},
		UpdateConfig: block + `
resource "sreagent_builtin_agent" "test" {
  name                     = "azsre_incident_triage"
  custom_instructions      = "Page the on-call engineer for Sev1 and Sev2."
  allow_as_top_level_agent = false
  allow_as_subagent        = true
}

data "sreagent_builtin_agent" "read" {
  name       = sreagent_builtin_agent.test.name
  depends_on = [sreagent_builtin_agent.test]
}
`,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(addr, "allow_as_top_level_agent", "false"),
			resource.TestCheckResourceAttr(addr, "allow_as_subagent", "true"),
			resource.TestCheckResourceAttr("data.sreagent_builtin_agent.read", "display_name", "incident triage"),
			resource.TestCheckResourceAttr("data.sreagent_builtin_agent.read", "instructions", "Follow the shipped procedure."),
			resource.TestCheckResourceAttr("data.sreagent_builtin_agent.read", "allow_as_subagent", "true"),
		},
		ImportStateID:                        triage,
		ImportStateVerifyIdentifierAttribute: "name",
		MutateOutOfBand: func() {
			srv.mutateTriage(func(p *client.BuiltinAgentProperties) { p.AllowAsSubagent = false })
		},
		ReplaceConfig: block + `
resource "sreagent_builtin_agent" "test" {
  name              = "azsre_incident_investigator"
  allow_as_subagent = true
}
`,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(addr, "name", investigator),
			func(_ *terraform.State) error {
				srv.mu.Lock()
				defer srv.mu.Unlock()
				if got := srv.items[triage]; got != shippedProperties(triage) {
					return fmt.Errorf("previous agent was not reset on replacement: %+v", got)
				}
				return nil
			},
		},
		CheckDestroy: func(_ *terraform.State) error {
			srv.mu.Lock()
			defer srv.mu.Unlock()
			for name, got := range srv.items {
				if got != shippedProperties(name) {
					return fmt.Errorf("built-in agent %q was not reset on destroy: %+v", name, got)
				}
			}
			return nil
		},
	})
}

func TestUnit_BuiltinAgentResource_OmittedSettings(t *testing.T) {
	t.Parallel()

	srv := newMockBuiltinAgentServer(t)
	block := providertest.ProviderBlock(srv.server.URL)
	withSetting := block + `
resource "sreagent_builtin_agent" "test" {
  name                     = "azsre_incident_triage"
  allow_as_top_level_agent = false
}
`
	withoutSetting := block + `
resource "sreagent_builtin_agent" "test" {
  name = "azsre_incident_triage"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(builtin_agent.NewResource, builtin_agent.NewDataSource),
		Steps: []resource.TestStep{
			{Config: withSetting},
			{
				Config: withoutSetting,
				Check: func(_ *terraform.State) error {
					srv.mu.Lock()
					defer srv.mu.Unlock()
					if !srv.items[triage].AllowAsTopLevelAgent {
						return fmt.Errorf("removing allow_as_top_level_agent did not restore the shipped value")
					}
					return nil
				},
			},
			{
				PreConfig: func() {
					srv.mutateTriage(func(p *client.BuiltinAgentProperties) { p.AllowAsTopLevelAgent = false })
				},
				Config:             withoutSetting,
				PlanOnly:           true,
				ExpectNonEmptyPlan: false,
			},
			{
				PreConfig: func() {
					text := "Set in the portal."
					srv.mutateTriage(func(p *client.BuiltinAgentProperties) { p.CustomInstructions = &text })
				},
				Config: withoutSetting,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(addr, "custom_instructions"),
					func(_ *terraform.State) error {
						srv.mu.Lock()
						defer srv.mu.Unlock()
						if srv.items[triage].AllowAsTopLevelAgent {
							return fmt.Errorf("clearing instructions reset an untracked portal restriction")
						}
						return nil
					},
				),
			},
		},
	})
}

func TestUnit_BuiltinAgentResource_ExternalOwnershipGuard(t *testing.T) {
	t.Parallel()

	srv := newMockBuiltinAgentServer(t)
	block := providertest.ProviderBlock(srv.server.URL)
	managed := block + `
resource "sreagent_builtin_agent" "test" {
  name              = "azsre_incident_triage"
  allow_as_subagent = true
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(builtin_agent.NewResource, builtin_agent.NewDataSource),
		Steps: []resource.TestStep{
			{Config: managed},
			{
				PreConfig: func() {
					srv.mutateTriage(func(p *client.BuiltinAgentProperties) {
						p.SourcePluginInstallation = "contoso/sre-plugin@1.0.0"
					})
				},
				Config: block + `
resource "sreagent_builtin_agent" "test" {
  name              = "azsre_incident_triage"
  allow_as_subagent = false
}
`,
				ExpectError: regexp.MustCompile(`Externally Managed Built-in agent[\s\S]*sourcePluginInstallation`),
			},
			{Config: managed, Destroy: true},
		},
	})

	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.resetCount != 0 {
		t.Fatalf("expected 0 remote resets for an externally owned built-in agent, got %d", srv.resetCount)
	}
}

func TestUnit_BuiltinAgentResource_Errors(t *testing.T) {
	t.Parallel()

	srv := newMockBuiltinAgentServer(t)
	config := func(body string) string {
		return providertest.ProviderBlock(srv.server.URL) + "\nresource \"sreagent_builtin_agent\" \"test\" {\n" + body + "\n}\n"
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(builtin_agent.NewResource, builtin_agent.NewDataSource),
		Steps: []resource.TestStep{
			contract.ExpectErrorStep(config(`name = "my-agent"`), regexp.MustCompile(`name of a built-in agent`)),
			contract.ExpectErrorStep(config(`name = "azsre_retired_agent"`), regexp.MustCompile(`Built-in Agent Not Found`)),
			contract.ExpectErrorStep(config("name = \"azsre_incident_triage\"\ncustom_instructions = \"Use {{ team }}.\""), regexp.MustCompile(`must not contain`)),
			{
				PreConfig: func() {
					srv.mutateTriage(func(p *client.BuiltinAgentProperties) { p.CustomInstructions = new("Existing instructions.") })
				},
				Config:      config(`name = "azsre_incident_triage"`),
				ExpectError: regexp.MustCompile(`terraform import`),
			},
		},
	})
}
