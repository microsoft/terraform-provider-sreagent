// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package response_plan_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	tfresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/response_plan"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

func stringPtr(v string) *string { return &v }
func boolPtr(v bool) *bool       { return &v }
func int64Ptr(v int64) *int64    { return &v }

// writeViewRejectedKeys lists property keys the public incidentFilters PUT rejects with HTTP 400.
// Remove a key here when the data plane accepts it and the provider models it.
var writeViewRejectedKeys = []string{"investigationStartDelaySeconds"}

// mockResponsePlanServer simulates the SRE Agent data-plane incidentFilters API,
// including server defaults, full-replacement PUT semantics, and title-filter validation.
type mockResponsePlanServer struct {
	mu                sync.Mutex
	plans             map[string]client.ResponsePlanEnvelope
	lastPutProperties map[string]json.RawMessage
	putCount          int
	deleteCount       int
	requestCount      int
	failNext502       int
	returnHTMLStatus  int
	listEnvelopeMode  string
	server            *httptest.Server
}

func newMockResponsePlanServer(t *testing.T) *mockResponsePlanServer {
	t.Helper()
	m := &mockResponsePlanServer{
		plans:            make(map[string]client.ResponsePlanEnvelope),
		listEnvelopeMode: "value",
	}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockResponsePlanServer) url() string {
	return m.server.URL
}

func (m *mockResponsePlanServer) seed(env client.ResponsePlanEnvelope) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if env.Type == "" {
		env.Type = "IncidentFilter"
	}
	if env.Properties.IsEnabled == nil {
		env.Properties.IsEnabled = boolPtr(true)
	}
	if env.Properties.MergeEnabled == nil {
		env.Properties.MergeEnabled = boolPtr(true)
	}
	if env.Properties.MergeWindowHours == nil {
		env.Properties.MergeWindowHours = int64Ptr(3)
	}
	if env.Properties.MaxAutomatedInvestigationAttempts == nil {
		env.Properties.MaxAutomatedInvestigationAttempts = int64Ptr(3)
	}
	if env.Properties.CreatedAt == "" {
		env.Properties.CreatedAt = "2026-12-12T00:00:00Z"
	}
	m.plans[env.Name] = env
}

func (m *mockResponsePlanServer) get(name string) (client.ResponsePlanEnvelope, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	env, ok := m.plans[name]
	return env, ok
}

func (m *mockResponsePlanServer) remove(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.plans, name)
}

func (m *mockResponsePlanServer) puts() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.putCount
}

func (m *mockResponsePlanServer) deletes() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.deleteCount
}

func (m *mockResponsePlanServer) requests() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.requestCount
}

func (m *mockResponsePlanServer) setFailNext502(n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failNext502 = n
}

func (m *mockResponsePlanServer) setReturnHTMLStatus(status int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.returnHTMLStatus = status
}

// deriveServiceNowImpactedService mirrors how the server fills impactedService
// from the assignment groups, or from a placeholder when only other filters are set.
func deriveServiceNowImpactedService(props *client.ResponsePlanProperties) {
	switch {
	case len(props.AssignmentGroups) > 0:
		props.ImpactedService = stringPtr(props.AssignmentGroups[0])
	case (props.State != nil || len(props.CustomFields) > 0) && *props.ImpactedService == "":
		props.ImpactedService = stringPtr(strings.Repeat("0", 32))
	}
}

func (m *mockResponsePlanServer) handle(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer mock-sre-token" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	m.mu.Lock()
	m.requestCount++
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

	const prefix = "/api/v2/incidentManagement/incidentFilters"
	if r.URL.Path == prefix && r.Method == http.MethodGet {
		m.mu.Lock()
		items := make([]client.ResponsePlanEnvelope, 0, len(m.plans))
		for _, plan := range m.plans {
			items = append(items, plan)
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
		env, ok := m.plans[name]
		m.mu.Unlock()
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprintf(w, `{"title":"Not Found","status":404,"detail":"Response plan %s not found"}`, name)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(env)

	case http.MethodPut:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		// Mirror the live IncidentFilterWriteView, which rejects unknown JSON properties.
		var raw struct {
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.Unmarshal(body, &raw); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		for _, rejected := range writeViewRejectedKeys {
			if _, ok := raw.Properties[rejected]; ok {
				w.Header().Set("Content-Type", "application/problem+json")
				w.WriteHeader(http.StatusBadRequest)
				_, _ = fmt.Fprintf(w, `{"status":400,"errors":{"$.%s":["The JSON property '%s' could not be mapped to any .NET member contained in type 'IncidentFilterWriteView'."]}}`, rejected, rejected)
				return
			}
		}
		if _, ok := raw.Properties["incidentType"]; ok {
			http.Error(w, "the provider must not send the legacy incidentType field", http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.lastPutProperties = raw.Properties
		m.mu.Unlock()

		var env client.ResponsePlanEnvelope
		if err := json.Unmarshal(body, &env); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		env.Name = name
		if env.Type == "" {
			env.Type = "IncidentFilter"
		}

		// Simulate live server validation rejecting TitleContains combined with TitleContainsAll/Any.
		if env.Properties.TitleContains != nil && *env.Properties.TitleContains != "" &&
			(len(env.Properties.TitleContainsAll) > 0 || len(env.Properties.TitleContainsAny) > 0) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":"ValidationFailure","message":"TitleContains cannot be combined with TitleContainsAll or TitleContainsAny."}}`))
			return
		}

		m.mu.Lock()
		existing, existed := m.plans[name]

		// Full replacement with live server defaults and stable createdAt.
		if existed {
			env.Properties.CreatedAt = existing.Properties.CreatedAt
		} else {
			env.Properties.CreatedAt = "2026-12-12T00:00:00Z"
		}
		if env.Properties.IsEnabled == nil {
			env.Properties.IsEnabled = boolPtr(true)
		}
		if env.Properties.MergeEnabled == nil {
			env.Properties.MergeEnabled = boolPtr(true)
		}
		if env.Properties.MergeWindowHours == nil {
			env.Properties.MergeWindowHours = int64Ptr(3)
		}
		if env.Properties.MaxAutomatedInvestigationAttempts == nil {
			env.Properties.MaxAutomatedInvestigationAttempts = int64Ptr(3)
		}
		if env.Properties.HandlingAgent != "" {
			env.Properties.HandlingAgents = []string{env.Properties.HandlingAgent}
		}
		if len(env.Properties.IncidentTypes) > 0 {
			first := env.Properties.IncidentTypes[0]
			env.Properties.IncidentType = &first
		}
		if len(env.Properties.OwningTeamIDs) > 0 {
			first := env.Properties.OwningTeamIDs[0]
			env.Properties.OwningTeamID = &first
		}
		// Mirror live server echoing empty strings/slices for omitted optional fields.
		if env.Properties.TitleContains == nil {
			env.Properties.TitleContains = stringPtr("")
		}
		if env.Properties.ImpactedService == nil {
			env.Properties.ImpactedService = stringPtr("")
		}
		if env.Properties.IncidentPlatform == "ServiceNow" {
			deriveServiceNowImpactedService(&env.Properties)
		}
		if env.Properties.AlertID == nil {
			env.Properties.AlertID = stringPtr("")
		}
		if env.Properties.Priorities == nil {
			env.Properties.Priorities = []string{}
		}
		if env.Properties.TitleContainsAll == nil {
			env.Properties.TitleContainsAll = []string{}
		}
		if env.Properties.TitleContainsAny == nil {
			env.Properties.TitleContainsAny = []string{}
		}
		if env.Properties.TitleNotContains == nil {
			env.Properties.TitleNotContains = []string{}
		}
		if env.Properties.IncidentTypes == nil {
			env.Properties.IncidentTypes = []string{}
		}
		if env.Properties.OwningTeamIDs == nil {
			env.Properties.OwningTeamIDs = client.StringOrIntSlice{}
		}

		m.plans[name] = env
		m.putCount++
		m.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(env)

	case http.MethodDelete:
		m.mu.Lock()
		_, existed := m.plans[name]
		delete(m.plans, name)
		m.deleteCount++
		m.mu.Unlock()
		if !existed {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprintf(w, `{"title":"Not Found","status":404,"detail":"Response plan %s not found"}`, name)
			return
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func testProviderFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return providertest.ProviderFactories(response_plan.NewResource, response_plan.NewDataSource)
}

func providerBlock(endpoint string) string {
	return providertest.ProviderBlock(endpoint)
}

func TestUnit_ResponsePlanResource_FullLifecycleContract(t *testing.T) {
	t.Parallel()

	srv := newMockResponsePlanServer(t)

	// Omit enabled and merge/attempt fields on Create to verify server defaults.
	createCfg := providerBlock(srv.url()) + `
resource "sreagent_response_plan" "alerts" {
  name                 = "sev1-api-alerts"
  display_name         = "Sev1 API Alerts"
  incident_platform    = "AzMonitor"
  handling_agent       = "incident-investigator"
  agent_mode           = "review"
  priorities           = ["Sev0", "Sev1"]
  title_contains       = "api-gateway"
  title_not_contains   = ["synthetic"]
  impacted_service     = "checkout-api"
  alert_id             = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/ops-rg/providers/Microsoft.Insights/metricAlerts/api-5xx"
  target_resource_type = "Microsoft.App/containerApps"
  target_resource      = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/ops-rg/providers/Microsoft.App/containerApps/checkout-api"
}
`

	// Update in-place: switch to title_contains_all + title_contains_any, change mode/agent/defaults, clear optional strings.
	updateCfg := providerBlock(srv.url()) + `
resource "sreagent_response_plan" "alerts" {
  name                              = "sev1-api-alerts"
  incident_platform                 = "AzMonitor"
  handling_agent                    = "meta_agent"
  agent_mode                        = "autonomous"
  enabled                           = false
  priorities                        = ["Sev1", "Sev2"]
  title_contains_all                = ["checkout", "timeout"]
  title_contains_any                = ["eu", "us"]
  merge_enabled                     = false
  merge_window_hours                = 6
  max_investigation_attempts        = 2
}
`

	replaceCfg := providerBlock(srv.url()) + `
resource "sreagent_response_plan" "alerts" {
  name              = "sev1-api-alerts-v2"
  incident_platform = "PagerDuty"
  handling_agent    = "meta_agent"
  agent_mode        = "readonly"
  owning_team_ids   = ["team-platform"]
  incident_types    = ["HighUrgency"]
}
`

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		ProtoV6ProviderFactories: testProviderFactories(),
		ResourceAddress:          "sreagent_response_plan.alerts",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "name", "sev1-api-alerts"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "display_name", "Sev1 API Alerts"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "incident_platform", "AzMonitor"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "handling_agent", "incident-investigator"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "agent_mode", "review"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "enabled", "true"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "priorities.#", "2"),
			resource.TestCheckTypeSetElemAttr("sreagent_response_plan.alerts", "priorities.*", "Sev0"),
			resource.TestCheckTypeSetElemAttr("sreagent_response_plan.alerts", "priorities.*", "Sev1"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "title_contains", "api-gateway"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "title_not_contains.#", "1"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "impacted_service", "checkout-api"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "target_resource_type", "Microsoft.App/containerApps"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "merge_enabled", "true"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "merge_window_hours", "3"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "max_investigation_attempts", "3"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "created_at", "2026-12-12T00:00:00Z"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "name", "sev1-api-alerts"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "display_name", "sev1-api-alerts"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "handling_agent", "meta_agent"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "agent_mode", "autonomous"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "enabled", "false"),
			resource.TestCheckNoResourceAttr("sreagent_response_plan.alerts", "title_contains"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "title_contains_all.#", "2"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "title_contains_any.#", "2"),
			resource.TestCheckNoResourceAttr("sreagent_response_plan.alerts", "title_not_contains.#"),
			resource.TestCheckNoResourceAttr("sreagent_response_plan.alerts", "impacted_service"),
			resource.TestCheckNoResourceAttr("sreagent_response_plan.alerts", "alert_id"),
			resource.TestCheckNoResourceAttr("sreagent_response_plan.alerts", "target_resource_type"),
			resource.TestCheckNoResourceAttr("sreagent_response_plan.alerts", "target_resource"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "merge_enabled", "false"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "merge_window_hours", "6"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "max_investigation_attempts", "2"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "created_at", "2026-12-12T00:00:00Z"),
		},
		ImportStateID:                        "sev1-api-alerts",
		ImportStateVerifyIdentifierAttribute: "name",
		MutateOutOfBand: func() {
			env, ok := srv.get("sev1-api-alerts")
			if !ok {
				t.Fatalf("expected sev1-api-alerts to exist before out-of-band edit")
			}
			env.Properties.AgentMode = "review"
			env.Properties.MergeWindowHours = int64Ptr(12)
			srv.seed(env)
		},
		DeleteOutOfBand: func() {
			srv.remove("sev1-api-alerts")
		},
		ReplaceConfig: replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "name", "sev1-api-alerts-v2"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "display_name", "sev1-api-alerts-v2"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "incident_platform", "PagerDuty"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "handling_agent", "meta_agent"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "agent_mode", "readonly"),
			resource.TestCheckResourceAttr("sreagent_response_plan.alerts", "enabled", "true"),
			resource.TestCheckTypeSetElemAttr("sreagent_response_plan.alerts", "owning_team_ids.*", "team-platform"),
			resource.TestCheckTypeSetElemAttr("sreagent_response_plan.alerts", "incident_types.*", "HighUrgency"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			if _, ok := srv.get("sev1-api-alerts"); ok {
				return fmt.Errorf("response plan sev1-api-alerts still exists after destroy")
			}
			if _, ok := srv.get("sev1-api-alerts-v2"); ok {
				return fmt.Errorf("response plan sev1-api-alerts-v2 still exists after destroy")
			}
			return nil
		},
	})
}

func TestUnit_ResponsePlanResource_MinimalConfigPutBodyMatchesWriteView(t *testing.T) {
	t.Parallel()

	srv := newMockResponsePlanServer(t)

	cfg := providerBlock(srv.url()) + `
resource "sreagent_response_plan" "minimal" {
  name              = "minimal-plan"
  incident_platform = "AzMonitor"
  handling_agent    = "meta_agent"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_response_plan.minimal", "agent_mode", "autonomous"),
					func(_ *terraform.State) error {
						srv.mu.Lock()
						defer srv.mu.Unlock()
						if srv.lastPutProperties == nil {
							return fmt.Errorf("expected a captured PUT body")
						}
						for _, rejected := range writeViewRejectedKeys {
							if _, ok := srv.lastPutProperties[rejected]; ok {
								return fmt.Errorf("PUT body contains %q, which the live write view rejects", rejected)
							}
						}
						return nil
					},
				),
			},
			{
				Config:   cfg,
				PlanOnly: true,
			},
		},
	})
}

func TestUnit_ResponsePlanResource_ServiceNowFilters(t *testing.T) {
	t.Parallel()
	srv := newMockResponsePlanServer(t)
	const address = "sreagent_response_plan.test"
	config := func(serviceNow string) string {
		return providerBlock(srv.url()) + fmt.Sprintf(`
resource "sreagent_response_plan" "test" {
  name              = "servicenow-network"
  incident_platform = "ServiceNow"
  handling_agent    = "meta_agent"
  %s
}

data "sreagent_response_plan" "read" {
  name       = sreagent_response_plan.test.name
  depends_on = [sreagent_response_plan.test]
}
`, serviceNow)
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: config(`service_now = {
    assignment_groups = ["Network Operations", "Database"]
    category          = "network"
    custom_fields     = { u_region = "west", u_app = "checkout" }
  }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "service_now.assignment_groups.#", "2"),
					resource.TestCheckResourceAttr(address, "service_now.category", "network"),
					resource.TestCheckResourceAttr(address, "service_now.custom_fields.u_region", "west"),
					resource.TestCheckNoResourceAttr(address, "impacted_service"),
					resource.TestCheckResourceAttr("data.sreagent_response_plan.read", "service_now.custom_fields.u_app", "checkout"),
				),
			},
			{
				ResourceName:                         address,
				ImportState:                          true,
				ImportStateId:                        "servicenow-network",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "name",
			},
			{
				Config: config(`service_now = { state = "1" }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(address, "service_now.assignment_groups.#"),
					resource.TestCheckResourceAttr(address, "service_now.state", "1"),
					resource.TestCheckNoResourceAttr(address, "impacted_service"),
				),
			},
			{
				Config: config(""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(address, "service_now.%"),
					func(_ *terraform.State) error {
						env, _ := srv.get("servicenow-network")
						if env.Properties.State != nil || len(env.Properties.AssignmentGroups) > 0 || len(env.Properties.CustomFields) > 0 {
							return fmt.Errorf("expected every ServiceNow filter to be cleared, got %+v", env.Properties)
						}
						return nil
					},
				),
			},
		},
	})
}

func TestUnit_ResponsePlanResource_ValidateConfig(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		hcl       string
		wantError string
	}{
		{
			name: "invalid name with slash rejected",
			hcl: `
resource "sreagent_response_plan" "bad" {
  name              = "nested/plan"
  incident_platform = "AzMonitor"
  handling_agent    = "meta_agent"
}
`,
			wantError: `Invalid Response plan Name`,
		},
		{
			name: "blank incident_platform rejected",
			hcl: `
resource "sreagent_response_plan" "bad" {
  name              = "bad-plan"
  incident_platform = "   "
  handling_agent    = "meta_agent"
}
`,
			wantError: `Invalid Attribute Value Match`,
		},
		{
			name: "blank handling_agent rejected",
			hcl: `
resource "sreagent_response_plan" "bad" {
  name              = "bad-plan"
  incident_platform = "AzMonitor"
  handling_agent    = "   "
}
`,
			wantError: `Invalid Blank Value`,
		},
		{
			name: "invalid agent_mode rejected",
			hcl: `
resource "sreagent_response_plan" "bad" {
  name              = "bad-plan"
  incident_platform = "AzMonitor"
  handling_agent    = "meta_agent"
  agent_mode        = "interactive"
}
`,
			wantError: `Attribute agent_mode value must be one of`,
		},
		{
			name: "title_contains combined with title_contains_all rejected",
			hcl: `
resource "sreagent_response_plan" "bad" {
  name               = "bad-plan"
  incident_platform  = "AzMonitor"
  handling_agent     = "meta_agent"
  title_contains     = "api"
  title_contains_all = ["api", "timeout"]
}
`,
			wantError: `Conflicting Title Filters`,
		},
		{
			name: "title_contains combined with title_contains_any rejected",
			hcl: `
resource "sreagent_response_plan" "bad" {
  name               = "bad-plan"
  incident_platform  = "AzMonitor"
  handling_agent     = "meta_agent"
  title_contains     = "api"
  title_contains_any = ["eu", "us"]
}
`,
			wantError: `Conflicting Title Filters`,
		},
		{
			name: "target_resource_type rejected on non-AzMonitor platform",
			hcl: `
resource "sreagent_response_plan" "bad" {
  name                 = "bad-plan"
  incident_platform    = "PagerDuty"
  handling_agent       = "meta_agent"
  target_resource_type = "Microsoft.App/containerApps"
}
`,
			wantError: `Unsupported Azure Monitor Filter Attribute`,
		},
		{
			name: "target_resource rejected on non-AzMonitor platform",
			hcl: `
resource "sreagent_response_plan" "bad" {
  name              = "bad-plan"
  incident_platform = "ServiceNow"
  handling_agent    = "meta_agent"
  target_resource   = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/rg/providers/Microsoft.App/containerApps/app1"
}
`,
			wantError: `Unsupported Azure Monitor Filter Attribute`,
		},
		{
			name: "service_now on another platform rejected",
			hcl: `
resource "sreagent_response_plan" "bad" {
  name              = "bad-plan"
  incident_platform = "PagerDuty"
  handling_agent    = "meta_agent"
  service_now       = { state = "1" }
}
`,
			wantError: `Unsupported ServiceNow Filter Attribute`,
		},
		{
			name: "empty service_now rejected",
			hcl: `
resource "sreagent_response_plan" "bad" {
  name              = "bad-plan"
  incident_platform = "ServiceNow"
  handling_agent    = "meta_agent"
  service_now       = {}
}
`,
			wantError: `Missing ServiceNow Filter`,
		},
		{
			name: "assignment_groups with impacted_service rejected",
			hcl: `
resource "sreagent_response_plan" "bad" {
  name              = "bad-plan"
  incident_platform = "ServiceNow"
  handling_agent    = "meta_agent"
  impacted_service  = "checkout"
  service_now       = { assignment_groups = ["Network Operations"] }
}
`,
			wantError: `Conflicting ServiceNow Filters`,
		},
		{
			name: "built-in column in custom_fields rejected",
			hcl: `
resource "sreagent_response_plan" "bad" {
  name              = "bad-plan"
  incident_platform = "ServiceNow"
  handling_agent    = "meta_agent"
  service_now       = { custom_fields = { state = "1" } }
}
`,
			wantError: `must start with`,
		},
		{
			name: "merge_window_hours below 1 rejected",
			hcl: `
resource "sreagent_response_plan" "bad" {
  name               = "bad-plan"
  incident_platform  = "AzMonitor"
  handling_agent     = "meta_agent"
  merge_window_hours = 0
}
`,
			wantError: `Attribute merge_window_hours value must be at least 1`,
		},
		{
			name: "merge_window_hours above 24 rejected while merging",
			hcl: `
resource "sreagent_response_plan" "bad" {
  name               = "bad-plan"
  incident_platform  = "AzMonitor"
  handling_agent     = "meta_agent"
  merge_window_hours = 25
}
`,
			wantError: `Invalid Merge Window`,
		},
		{
			name: "max_investigation_attempts below 1 rejected",
			hcl: `
resource "sreagent_response_plan" "bad" {
  name                       = "bad-plan"
  incident_platform          = "AzMonitor"
  handling_agent             = "meta_agent"
  max_investigation_attempts = 0
}
`,
			wantError: `Attribute max_investigation_attempts value must be at least 1`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv := newMockResponsePlanServer(t)
			providertest.ExpectConfigError(t, testProviderFactories(), providerBlock(srv.url())+tc.hcl, regexp.MustCompile(tc.wantError))

			if srv.requests() != 0 {
				t.Fatalf("expected 0 HTTP requests for plan-time validation failure, got %d", srv.requests())
			}
		})
	}
}

func TestUnit_ResponsePlanResource_CreateAlreadyExistsRefused(t *testing.T) {
	t.Parallel()

	srv := newMockResponsePlanServer(t)
	srv.seed(client.ResponsePlanEnvelope{
		Name: "existing-plan",
		Properties: client.ResponsePlanProperties{
			IncidentPlatform: "AzMonitor",
			HandlingAgent:    "meta_agent",
			AgentMode:        "review",
		},
	})

	cfg := providerBlock(srv.url()) + `
resource "sreagent_response_plan" "dup" {
  name              = "existing-plan"
  incident_platform = "AzMonitor"
  handling_agent    = "meta_agent"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			contract.ExpectErrorStep(cfg, regexp.MustCompile(`terraform import sreagent_response_plan\.<resource_name> existing-plan`)),
		},
	})

	if srv.puts() != 0 {
		t.Fatalf("expected 0 PUT calls when pre-flight GET finds an existing response plan, got %d", srv.puts())
	}
}

func TestUnit_ResponsePlanResource_HTMLResponsesPreserveState(t *testing.T) {
	t.Parallel()

	for _, status := range []int{http.StatusOK, http.StatusNotFound} {
		t.Run(fmt.Sprintf("HTML_%d", status), func(t *testing.T) {
			t.Parallel()
			srv := newMockResponsePlanServer(t)
			cfg := providerBlock(srv.url()) + `
resource "sreagent_response_plan" "html_guard" {
  name              = "html-guard-plan"
  incident_platform = "AzMonitor"
  handling_agent    = "meta_agent"
}
`

			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviderFactories(),
				Steps: []resource.TestStep{
					{
						Config: cfg,
						Check: resource.TestCheckResourceAttr(
							"sreagent_response_plan.html_guard", "name", "html-guard-plan",
						),
					},
					{
						PreConfig: func() {
							srv.setReturnHTMLStatus(status)
						},
						Config:      cfg,
						ExpectError: regexp.MustCompile(`SRE Agent data-plane route unavailable`),
					},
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
		})
	}
}

func TestUnit_ResponsePlanResource_ExternallyOwnedRefusedOnRead(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		owner client.OwnershipFields
		want  string
	}{
		{
			name:  "plugin managed",
			owner: client.OwnershipFields{SourcePluginInstallation: "contoso/plugin@1.0.0"},
			want:  `sourcePluginInstallation="contoso/plugin@1.0.0"`,
		},
		{
			name:  "workspace backed",
			owner: client.OwnershipFields{WorkspacePath: "/workspace/plans/ext"},
			want:  `workspacePath="/workspace/plans/ext"`,
		},
		{
			name:  "repository managed",
			owner: client.OwnershipFields{SourceCodeRepo: "https://github.com/contoso/plans"},
			want:  `sourceCodeRepo="https://github.com/contoso/plans"`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv := newMockResponsePlanServer(t)
			cfg := providerBlock(srv.url()) + `
resource "sreagent_response_plan" "ext" {
  name              = "owned-plan"
  incident_platform = "AzMonitor"
  handling_agent    = "meta_agent"
}
`
			updateCfg := providerBlock(srv.url()) + `
resource "sreagent_response_plan" "ext" {
  name              = "owned-plan"
  display_name      = "Attempted Update"
  incident_platform = "AzMonitor"
  handling_agent    = "meta_agent"
}
`
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviderFactories(),
				Steps: []resource.TestStep{
					{
						Config: cfg,
						Check: resource.ComposeAggregateTestCheckFunc(
							resource.TestCheckResourceAttr("sreagent_response_plan.ext", "display_name", "owned-plan"),
							resource.TestCheckResourceAttr("sreagent_response_plan.ext", "agent_mode", "autonomous"),
						),
					},
					{
						PreConfig: func() {
							env, _ := srv.get("owned-plan")
							env.Properties.OwnershipFields = tc.owner
							srv.seed(env)
						},
						Config:      updateCfg,
						ExpectError: regexp.MustCompile(regexp.QuoteMeta(tc.want)),
					},
					// Destroying an externally owned response plan removes only Terraform state and skips remote DELETE.
					{
						Config:  cfg,
						Destroy: true,
					},
				},
			})

			if srv.deletes() != 0 {
				t.Fatalf("expected 0 remote DELETE calls for externally owned response plan, got %d", srv.deletes())
			}
			if _, ok := srv.get("owned-plan"); !ok {
				t.Fatalf("expected externally owned response plan %q to remain intact on server", "owned-plan")
			}
		})
	}
}

func TestUnit_ResponsePlanResource_RetryOn502(t *testing.T) {
	t.Parallel()

	srv := newMockResponsePlanServer(t)
	srv.setFailNext502(2)

	cfg := providerBlock(srv.url()) + `
resource "sreagent_response_plan" "retry_plan" {
  name              = "retry-plan"
  incident_platform = "AzMonitor"
  handling_agent    = "meta_agent"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check:  resource.TestCheckResourceAttr("sreagent_response_plan.retry_plan", "name", "retry-plan"),
			},
		},
	})
}

func TestUnit_ResponsePlanResource_ImportStateInvalidIDs(t *testing.T) {
	t.Parallel()

	invalidIDs := []string{"", "nested/plan", `nested\plan`, "..", "a..b", "bad\nname"}
	r := response_plan.NewResource().(*response_plan.ResponsePlanResource)

	for _, id := range invalidIDs {
		t.Run(fmt.Sprintf("%q", id), func(t *testing.T) {
			t.Parallel()
			var resp tfresource.ImportStateResponse
			r.ImportState(context.Background(), tfresource.ImportStateRequest{ID: id}, &resp)
			if !resp.Diagnostics.HasError() {
				t.Fatalf("ImportState(%q) succeeded, want diagnostic error", id)
			}
		})
	}
}

func TestUnit_ResponsePlanDataSources(t *testing.T) {
	t.Parallel()

	srv := newMockResponsePlanServer(t)
	srv.seed(client.ResponsePlanEnvelope{
		Name: "zeta-plan",
		Properties: client.ResponsePlanProperties{
			Name:             "Zeta Plan",
			IncidentPlatform: "PagerDuty",
			HandlingAgent:    "meta_agent",
			AgentMode:        "review",
			Priorities:       []string{"P1"},
			OwningTeamIDs:    client.StringOrIntSlice{"team-z"},
		},
	})
	srv.seed(client.ResponsePlanEnvelope{
		Name: "alpha-plan",
		Properties: client.ResponsePlanProperties{
			Name:             "Alpha Plan",
			IncidentPlatform: "AzMonitor",
			HandlingAgent:    "incident-investigator",
			AgentMode:        "autonomous",
			TitleContains:    stringPtr("checkout"),
			AzMonitorFilterSettings: &client.AzMonitorFilterSettings{
				TargetResourceType: stringPtr("Microsoft.App/containerApps"),
			},
		},
	})

	cfg := providerBlock(srv.url()) + `
data "sreagent_response_plan" "one" {
  name = "alpha-plan"
}
`

	missingCfg := providerBlock(srv.url()) + `
data "sreagent_response_plan" "missing" {
  name = "does-not-exist"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.sreagent_response_plan.one", "name", "alpha-plan"),
					resource.TestCheckResourceAttr("data.sreagent_response_plan.one", "display_name", "Alpha Plan"),
					resource.TestCheckResourceAttr("data.sreagent_response_plan.one", "incident_platform", "AzMonitor"),
					resource.TestCheckResourceAttr("data.sreagent_response_plan.one", "handling_agent", "incident-investigator"),
					resource.TestCheckResourceAttr("data.sreagent_response_plan.one", "agent_mode", "autonomous"),
					resource.TestCheckResourceAttr("data.sreagent_response_plan.one", "title_contains", "checkout"),
					resource.TestCheckResourceAttr("data.sreagent_response_plan.one", "target_resource_type", "Microsoft.App/containerApps"),
					resource.TestCheckResourceAttr("data.sreagent_response_plan.one", "merge_enabled", "true"),
					resource.TestCheckResourceAttr("data.sreagent_response_plan.one", "merge_window_hours", "3"),
				),
			},
			contract.ExpectErrorStep(missingCfg, regexp.MustCompile(`Response Plan Not Found`)),
		},
	})
}

func TestUnit_ResponsePlanResource_LongMergeWindowAllowedWithoutMerging(t *testing.T) {
	t.Parallel()
	srv := newMockResponsePlanServer(t)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{{
			Config: providerBlock(srv.url()) + `
resource "sreagent_response_plan" "long" {
  name               = "long-window"
  incident_platform  = "AzMonitor"
  handling_agent     = "meta_agent"
  merge_enabled      = false
  merge_window_hours = 48
}
`,
			Check: resource.TestCheckResourceAttr("sreagent_response_plan.long", "merge_window_hours", "48"),
		}},
	})
}

func TestUnit_ResponsePlanResource_ReadonlyAgentModeWarns(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	res := response_plan.NewResource()
	var schemaResp tfresource.SchemaResponse
	res.Schema(ctx, tfresource.SchemaRequest{}, &schemaResp)

	serviceNowObjType := schemaResp.Schema.Attributes["service_now"].GetType().(types.ObjectType)
	state := tfsdk.State{Schema: schemaResp.Schema}
	diags := state.Set(ctx, response_plan.ResponsePlanResourceModel{
		Name:             types.StringValue("warn-plan"),
		IncidentPlatform: types.StringValue("AzMonitor"),
		HandlingAgent:    types.StringValue("meta_agent"),
		AgentMode:        types.StringValue("readonly"),
		Priorities:       types.SetNull(types.StringType),
		TitleContainsAll: types.SetNull(types.StringType),
		TitleContainsAny: types.SetNull(types.StringType),
		TitleNotContains: types.SetNull(types.StringType),
		IncidentTypes:    types.SetNull(types.StringType),
		OwningTeamIDs:    types.SetNull(types.StringType),
		ServiceNow:       types.ObjectNull(serviceNowObjType.AttrTypes),
	})
	if diags.HasError() {
		t.Fatalf("building config: %v", diags)
	}

	var valResp tfresource.ValidateConfigResponse
	cfg := tfsdk.Config{Schema: schemaResp.Schema, Raw: state.Raw}
	res.(tfresource.ResourceWithValidateConfig).ValidateConfig(ctx, tfresource.ValidateConfigRequest{Config: cfg}, &valResp)
	if valResp.Diagnostics.HasError() {
		t.Fatalf("expected no errors for readonly agent_mode, got: %v", valResp.Diagnostics)
	}
	if valResp.Diagnostics.WarningsCount() != 1 || valResp.Diagnostics[0].Summary() != "Deprecated Agent Mode" {
		t.Fatalf("expected 1 Deprecated Agent Mode warning, got: %v", valResp.Diagnostics)
	}
}
