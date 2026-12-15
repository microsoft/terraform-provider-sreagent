// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package http_trigger_test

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
	"github.com/microsoft/terraform-provider-sreagent/internal/services/http_trigger"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

func stringPtr(v string) *string { return &v }
func boolPtr(v bool) *bool       { return &v }

// mockHTTPTriggerServer simulates the SRE Agent data-plane HTTP triggers API,
// including acknowledgement-only PUT responses, server-computed fields, and PUT merge semantics.
type mockHTTPTriggerServer struct {
	mu               sync.Mutex
	triggers         map[string]client.HTTPTriggerEnvelope
	putCount         int
	deleteCount      int
	requestCount     int
	failNext502      int
	returnHTMLStatus int
	listEnvelopeMode string
	server           *httptest.Server
}

func newMockHTTPTriggerServer(t *testing.T) *mockHTTPTriggerServer {
	t.Helper()
	m := &mockHTTPTriggerServer{
		triggers:         make(map[string]client.HTTPTriggerEnvelope),
		listEnvelopeMode: "value",
	}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockHTTPTriggerServer) url() string {
	return m.server.URL
}

func (m *mockHTTPTriggerServer) seed(env client.HTTPTriggerEnvelope) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if env.Type == "" {
		env.Type = "HttpTrigger"
	}
	if env.Properties.Name == "" {
		env.Properties.Name = env.Name
	}
	if env.Properties.ID == "" {
		env.Properties.ID = env.Name
	}
	if env.Properties.AgentMode == "" {
		env.Properties.AgentMode = "review"
	}
	if env.Properties.CreatedBy == "" {
		env.Properties.CreatedBy = "api"
	}
	if env.Properties.CreatedAt == "" {
		env.Properties.CreatedAt = "2026-12-12T00:00:00Z"
	}
	if env.Properties.TriggerEnabled == nil {
		env.Properties.TriggerEnabled = boolPtr(true)
	}
	if env.Properties.TriggerURL == "" {
		env.Properties.TriggerURL = m.server.URL + "/api/v1/httptriggers/trigger/" + env.Name
	}
	m.triggers[env.Name] = env
}

func (m *mockHTTPTriggerServer) get(name string) (client.HTTPTriggerEnvelope, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	env, ok := m.triggers[name]
	return env, ok
}

func (m *mockHTTPTriggerServer) remove(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.triggers, name)
}

func (m *mockHTTPTriggerServer) puts() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.putCount
}

func (m *mockHTTPTriggerServer) deletes() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.deleteCount
}

func (m *mockHTTPTriggerServer) requests() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.requestCount
}

func (m *mockHTTPTriggerServer) setFailNext502(n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failNext502 = n
}

func (m *mockHTTPTriggerServer) setReturnHTMLStatus(status int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.returnHTMLStatus = status
}

func (m *mockHTTPTriggerServer) handle(w http.ResponseWriter, r *http.Request) {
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

	const prefix = "/api/v2/extendedAgent/httpTriggers"
	if r.URL.Path == prefix && r.Method == http.MethodGet {
		m.mu.Lock()
		items := make([]client.HTTPTriggerEnvelope, 0, len(m.triggers))
		for _, trig := range m.triggers {
			items = append(items, trig)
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
		env, ok := m.triggers[name]
		m.mu.Unlock()
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprintf(w, `{"error":"HTTP trigger %s not found"}`, name)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(env)

	case http.MethodPut:
		var env client.HTTPTriggerEnvelope
		if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		env.Name = name
		if env.Type == "" {
			env.Type = "HttpTrigger"
		}

		// Simulate live server validation rejecting empty string threadId.
		if env.Properties.ThreadID != nil && *env.Properties.ThreadID == "" {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":"ExtensionConfigurationValidationFailure","message":"The extension configuration is invalid. ThreadId must be a valid GUID."}}`))
			return
		}

		m.mu.Lock()
		existing, existed := m.triggers[name]

		// Simulate live server merge semantics: omitted/null description, agentPrompt, agent,
		// and modelTier preserve prior values on update, while "" clears them.
		if existed {
			if env.Properties.Description == nil {
				env.Properties.Description = existing.Properties.Description
			}
			if env.Properties.AgentPrompt == nil {
				env.Properties.AgentPrompt = existing.Properties.AgentPrompt
			}
			if env.Properties.Agent == nil {
				env.Properties.Agent = existing.Properties.Agent
			}
			if env.Properties.ModelTier == nil {
				env.Properties.ModelTier = existing.Properties.ModelTier
			}
			if env.Properties.AgentMode == "" {
				env.Properties.AgentMode = existing.Properties.AgentMode
			}
			env.Properties.CreatedBy = existing.Properties.CreatedBy
			env.Properties.CreatedAt = existing.Properties.CreatedAt
			env.Properties.TriggerEnabled = existing.Properties.TriggerEnabled
			env.Properties.TriggerURL = existing.Properties.TriggerURL
		} else {
			if env.Properties.AgentMode == "" {
				env.Properties.AgentMode = "review"
			}
			env.Properties.CreatedBy = "api"
			env.Properties.CreatedAt = "2026-12-12T00:00:00Z"
			env.Properties.TriggerEnabled = boolPtr(true)
			env.Properties.TriggerURL = m.server.URL + "/api/v1/httptriggers/trigger/" + name
		}

		// Live server normalizes empty modelTier to null while storing "" for description/agent/agentPrompt.
		if env.Properties.ModelTier != nil && *env.Properties.ModelTier == "" {
			env.Properties.ModelTier = nil
		}
		env.Properties.AgentMode = strings.ToLower(env.Properties.AgentMode)
		env.Properties.Name = name
		env.Properties.ID = name

		m.triggers[name] = env
		m.putCount++
		m.mu.Unlock()

		msg := "HTTP trigger created successfully"
		if existed {
			msg = "HTTP trigger updated successfully"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"triggerId": name,
			"message":   msg,
		})

	case http.MethodDelete:
		m.mu.Lock()
		_, existed := m.triggers[name]
		delete(m.triggers, name)
		m.deleteCount++
		m.mu.Unlock()
		if !existed {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = fmt.Fprintf(w, `{"error":"HTTP trigger %s not found"}`, name)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"message": "HTTP trigger deleted successfully"})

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

func TestUnit_HTTPTriggerResource_FullLifecycleContract(t *testing.T) {
	srv := newMockHTTPTriggerServer(t)

	// Omit agent_mode on Create to verify server default ("review") and server-computed fields.
	createCfg := providerBlock(srv.url()) + `
resource "sreagent_http_trigger" "webhook" {
  name         = "alert-webhook"
  agent_prompt = "Investigate the attached alert payload and summarize probable root cause."
  description  = "Inbound monitoring alert webhook."
  agent        = "incident-investigator"
  model_tier   = "GeneralPurpose"
  thread_id    = "11111111-2222-3333-4444-555555555555"
}
`

	// Update in-place: change prompt, set agent_mode, switch agent, clear description/model_tier/thread_id.
	updateCfg := providerBlock(srv.url()) + `
resource "sreagent_http_trigger" "webhook" {
  name         = "alert-webhook"
  agent_prompt = "Updated prompt for alert webhook triage."
  agent        = "escalation-specialist"
  agent_mode   = "autonomous"
}
`

	replaceCfg := providerBlock(srv.url()) + `
resource "sreagent_http_trigger" "webhook" {
  name       = "alert-webhook-v2"
  agent_mode = "readonly"
  model_tier = "ReasoningFast"
}
`

	wantURLV1 := srv.url() + "/api/v1/httptriggers/trigger/alert-webhook"
	wantURLV2 := srv.url() + "/api/v1/httptriggers/trigger/alert-webhook-v2"

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		ProtoV6ProviderFactories: testProviderFactories(),
		ResourceAddress:          "sreagent_http_trigger.webhook",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "name", "alert-webhook"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "agent_prompt", "Investigate the attached alert payload and summarize probable root cause."),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "description", "Inbound monitoring alert webhook."),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "agent", "incident-investigator"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "agent_mode", "review"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "model_tier", "GeneralPurpose"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "thread_id", "11111111-2222-3333-4444-555555555555"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "trigger_url", wantURLV1),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "trigger_enabled", "true"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "created_by", "api"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "created_at", "2026-12-12T00:00:00Z"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "name", "alert-webhook"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "agent_prompt", "Updated prompt for alert webhook triage."),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "agent", "escalation-specialist"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "agent_mode", "autonomous"),
			resource.TestCheckNoResourceAttr("sreagent_http_trigger.webhook", "description"),
			resource.TestCheckNoResourceAttr("sreagent_http_trigger.webhook", "model_tier"),
			resource.TestCheckNoResourceAttr("sreagent_http_trigger.webhook", "thread_id"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "trigger_url", wantURLV1),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "trigger_enabled", "true"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "created_by", "api"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "created_at", "2026-12-12T00:00:00Z"),
		},
		ImportStateID:                        "alert-webhook",
		ImportStateVerifyIdentifierAttribute: "name",
		MutateOutOfBand: func() {
			env, ok := srv.get("alert-webhook")
			if !ok {
				t.Fatalf("expected alert-webhook to exist before out-of-band edit")
			}
			env.Properties.AgentPrompt = stringPtr("Out-of-band edited prompt")
			env.Properties.Description = stringPtr("Out-of-band description")
			srv.seed(env)
		},
		DeleteOutOfBand: func() {
			srv.remove("alert-webhook")
		},
		ReplaceConfig: replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "name", "alert-webhook-v2"),
			resource.TestCheckNoResourceAttr("sreagent_http_trigger.webhook", "agent_prompt"),
			resource.TestCheckNoResourceAttr("sreagent_http_trigger.webhook", "agent"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "agent_mode", "readonly"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "model_tier", "ReasoningFast"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "trigger_url", wantURLV2),
			resource.TestCheckResourceAttr("sreagent_http_trigger.webhook", "trigger_enabled", "true"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			if _, ok := srv.get("alert-webhook"); ok {
				return fmt.Errorf("HTTP trigger alert-webhook still exists after destroy")
			}
			if _, ok := srv.get("alert-webhook-v2"); ok {
				return fmt.Errorf("HTTP trigger alert-webhook-v2 still exists after destroy")
			}
			return nil
		},
	})
}

func TestUnit_HTTPTriggerResource_ValidateConfig(t *testing.T) {
	cases := []struct {
		name      string
		hcl       string
		wantError string
	}{
		{
			name: "invalid name with slash rejected",
			hcl: `
resource "sreagent_http_trigger" "bad" {
  name = "nested/webhook"
}
`,
			wantError: `Invalid HTTP trigger Name`,
		},
		{
			name: "blank agent_prompt rejected",
			hcl: `
resource "sreagent_http_trigger" "bad" {
  name         = "bad-trigger"
  agent_prompt = "   "
}
`,
			wantError: `Invalid Blank Value`,
		},
		{
			name: "blank description rejected",
			hcl: `
resource "sreagent_http_trigger" "bad" {
  name        = "bad-trigger"
  description = "  "
}
`,
			wantError: `Invalid Blank Value`,
		},
		{
			name: "blank agent rejected",
			hcl: `
resource "sreagent_http_trigger" "bad" {
  name  = "bad-trigger"
  agent = ""
}
`,
			wantError: `Invalid Blank Value`,
		},
		{
			name: "invalid agent_mode rejected",
			hcl: `
resource "sreagent_http_trigger" "bad" {
  name       = "bad-trigger"
  agent_mode = "interactive"
}
`,
			wantError: `Attribute agent_mode value must be one of`,
		},
		{
			name: "invalid model_tier rejected",
			hcl: `
resource "sreagent_http_trigger" "bad" {
  name       = "bad-trigger"
  model_tier = "standard"
}
`,
			wantError: `Attribute model_tier value must be one of`,
		},
		{
			name: "non-GUID thread_id rejected",
			hcl: `
resource "sreagent_http_trigger" "bad" {
  name      = "bad-trigger"
  thread_id = "not-a-guid"
}
`,
			wantError: `Invalid GUID`,
		},
		{
			name: "empty thread_id rejected",
			hcl: `
resource "sreagent_http_trigger" "bad" {
  name      = "bad-trigger"
  thread_id = ""
}
`,
			wantError: `Invalid GUID`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := newMockHTTPTriggerServer(t)
			cfg := providerBlock(srv.url()) + tc.hcl

			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviderFactories(),
				Steps: []resource.TestStep{
					contract.ExpectErrorStep(cfg, regexp.MustCompile(tc.wantError)),
				},
			})

			if srv.requests() != 0 {
				t.Fatalf("expected 0 HTTP requests for plan-time validation failure, got %d", srv.requests())
			}
		})
	}
}

func TestUnit_HTTPTriggerResource_CreateAlreadyExistsRefused(t *testing.T) {
	srv := newMockHTTPTriggerServer(t)
	srv.seed(client.HTTPTriggerEnvelope{
		Name: "existing-webhook",
		Properties: client.HTTPTriggerProperties{
			AgentPrompt: stringPtr("Existing unmanaged webhook."),
			AgentMode:   "review",
		},
	})

	cfg := providerBlock(srv.url()) + `
resource "sreagent_http_trigger" "dup" {
  name         = "existing-webhook"
  agent_prompt = "Should not overwrite existing webhook."
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			contract.ExpectErrorStep(cfg, regexp.MustCompile(`HTTP Trigger Already Exists[\s\S]*terraform\s+import`)),
		},
	})

	if srv.puts() != 0 {
		t.Fatalf("expected 0 PUT calls when pre-flight GET finds existing HTTP trigger, got %d", srv.puts())
	}
}

func TestUnit_HTTPTriggerResource_IdempotentDestroyAfterOutOfBand404(t *testing.T) {
	srv := newMockHTTPTriggerServer(t)

	cfg := providerBlock(srv.url()) + `
resource "sreagent_http_trigger" "ephemeral" {
  name         = "ephemeral-webhook"
  agent_prompt = "Temporary trigger used to verify idempotent destroy after out-of-band deletion."
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check:  resource.TestCheckResourceAttr("sreagent_http_trigger.ephemeral", "name", "ephemeral-webhook"),
			},
			{
				PreConfig: func() {
					srv.remove("ephemeral-webhook")
				},
				Config:  cfg,
				Destroy: true,
			},
		},
	})
}

func TestUnit_HTTPTriggerResource_GatewayResilienceAndHTML404PreservesState(t *testing.T) {
	srv := newMockHTTPTriggerServer(t)

	cfg := providerBlock(srv.url()) + `
resource "sreagent_http_trigger" "resilient" {
  name         = "resilient-webhook"
  agent_prompt = "Trigger used to verify gateway retry behavior and HTML 404 state preservation."
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					srv.setFailNext502(2)
				},
				Config: cfg,
				Check:  resource.TestCheckResourceAttr("sreagent_http_trigger.resilient", "name", "resilient-webhook"),
			},
			{
				PreConfig: func() {
					srv.setReturnHTMLStatus(http.StatusOK)
				},
				Config:      cfg,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`route unavailable`),
			},
			{
				PreConfig: func() {
					srv.setReturnHTMLStatus(http.StatusNotFound)
				},
				Config:      cfg,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`route unavailable`),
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
}

func TestUnit_HTTPTriggerResource_ExternalOwnershipRefused(t *testing.T) {
	cases := []struct {
		name  string
		owner client.OwnershipFields
		want  string
	}{
		{
			name:  "plugin owned",
			owner: client.OwnershipFields{SourcePluginInstallation: "contoso/plugin@1.0.0"},
			want:  `Externally Managed HTTP Trigger[\s\S]*sourcePluginInstallation`,
		},
		{
			name:  "workspace backed",
			owner: client.OwnershipFields{WorkspacePath: "/workspace/triggers/managed"},
			want:  `Externally Managed HTTP Trigger[\s\S]*workspacePath`,
		},
		{
			name:  "repo managed",
			owner: client.OwnershipFields{SourceCodeRepo: "https://github.com/contoso/triggers"},
			want:  `Externally Managed HTTP Trigger[\s\S]*sourceCodeRepo`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := newMockHTTPTriggerServer(t)

			cfg := providerBlock(srv.url()) + `
resource "sreagent_http_trigger" "owned" {
  name         = "owned-webhook"
  agent_prompt = "Trigger whose ownership becomes external after creation."
}
`

			updateCfg := providerBlock(srv.url()) + `
resource "sreagent_http_trigger" "owned" {
  name         = "owned-webhook"
  agent_prompt = "Attempted update to externally managed HTTP trigger."
}
`

			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviderFactories(),
				Steps: []resource.TestStep{
					{
						Config: cfg,
						Check:  resource.TestCheckResourceAttr("sreagent_http_trigger.owned", "name", "owned-webhook"),
					},
					{
						PreConfig: func() {
							env, _ := srv.get("owned-webhook")
							env.Properties.OwnershipFields = tc.owner
							srv.seed(env)
						},
						Config:      updateCfg,
						ExpectError: regexp.MustCompile(tc.want),
					},
					// Destroying an externally owned HTTP trigger removes only Terraform state and skips remote DELETE.
					{
						Config:  cfg,
						Destroy: true,
					},
				},
			})

			if srv.deletes() != 0 {
				t.Fatalf("expected 0 remote DELETE calls for externally owned HTTP trigger, got %d", srv.deletes())
			}
			if _, ok := srv.get("owned-webhook"); !ok {
				t.Fatalf("expected externally owned HTTP trigger %q to remain intact on server", "owned-webhook")
			}
		})
	}
}

func TestUnit_HTTPTriggerResource_ImportStateRejectsInvalidIDs(t *testing.T) {
	t.Parallel()

	r := http_trigger.NewResource().(tfresource.ResourceWithImportState)
	for _, invalidID := range []string{"", "../escape", "nested/trigger", `bad\trigger`, "-leading-dash"} {
		t.Run(fmt.Sprintf("id=%q", invalidID), func(t *testing.T) {
			t.Parallel()
			var resp tfresource.ImportStateResponse
			r.ImportState(context.Background(), tfresource.ImportStateRequest{ID: invalidID}, &resp)
			if !resp.Diagnostics.HasError() {
				t.Fatalf("ImportState(%q) expected error, got none", invalidID)
			}
		})
	}
}

func TestUnit_HTTPTriggerDataSources(t *testing.T) {
	srv := newMockHTTPTriggerServer(t)
	srv.seed(client.HTTPTriggerEnvelope{
		Name: "z-deploy-webhook",
		Properties: client.HTTPTriggerProperties{
			Description:    stringPtr("Post-deployment verification webhook."),
			AgentPrompt:    stringPtr("Verify rollout health after deployment."),
			AgentMode:      "readonly",
			ModelTier:      stringPtr("SmallFast"),
			TriggerEnabled: boolPtr(false),
			CreatedBy:      "api",
			CreatedAt:      "2026-07-02T00:00:00Z",
		},
	})
	srv.seed(client.HTTPTriggerEnvelope{
		Name: "a-alert-webhook",
		Properties: client.HTTPTriggerProperties{
			Description:    stringPtr("Alert triage webhook."),
			AgentPrompt:    stringPtr("Investigate the attached alert payload."),
			Agent:          stringPtr("incident-investigator"),
			AgentMode:      "review",
			ModelTier:      stringPtr("GeneralPurpose"),
			ThreadID:       stringPtr("11111111-2222-3333-4444-555555555555"),
			TriggerEnabled: boolPtr(true),
			CreatedBy:      "api",
			CreatedAt:      "2026-07-01T00:00:00Z",
		},
	})

	cfg := providerBlock(srv.url()) + `
data "sreagent_http_trigger" "one" {
  name = "a-alert-webhook"
}

data "sreagent_http_triggers" "all" {}
`

	wantURL := srv.url() + "/api/v1/httptriggers/trigger/a-alert-webhook"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.sreagent_http_trigger.one", "name", "a-alert-webhook"),
					resource.TestCheckResourceAttr("data.sreagent_http_trigger.one", "agent_prompt", "Investigate the attached alert payload."),
					resource.TestCheckResourceAttr("data.sreagent_http_trigger.one", "description", "Alert triage webhook."),
					resource.TestCheckResourceAttr("data.sreagent_http_trigger.one", "agent", "incident-investigator"),
					resource.TestCheckResourceAttr("data.sreagent_http_trigger.one", "agent_mode", "review"),
					resource.TestCheckResourceAttr("data.sreagent_http_trigger.one", "model_tier", "GeneralPurpose"),
					resource.TestCheckResourceAttr("data.sreagent_http_trigger.one", "thread_id", "11111111-2222-3333-4444-555555555555"),
					resource.TestCheckResourceAttr("data.sreagent_http_trigger.one", "trigger_url", wantURL),
					resource.TestCheckResourceAttr("data.sreagent_http_trigger.one", "trigger_enabled", "true"),
					resource.TestCheckResourceAttr("data.sreagent_http_trigger.one", "created_by", "api"),
					resource.TestCheckResourceAttr("data.sreagent_http_trigger.one", "created_at", "2026-07-01T00:00:00Z"),
					resource.TestCheckResourceAttr("data.sreagent_http_triggers.all", "http_triggers.#", "2"),
					resource.TestCheckResourceAttr("data.sreagent_http_triggers.all", "http_triggers.0.name", "a-alert-webhook"),
					resource.TestCheckResourceAttr("data.sreagent_http_triggers.all", "http_triggers.0.trigger_enabled", "true"),
					resource.TestCheckResourceAttr("data.sreagent_http_triggers.all", "http_triggers.1.name", "z-deploy-webhook"),
					resource.TestCheckResourceAttr("data.sreagent_http_triggers.all", "http_triggers.1.trigger_enabled", "false"),
					resource.TestCheckResourceAttr("data.sreagent_http_triggers.all", "http_triggers.1.agent_mode", "readonly"),
				),
			},
		},
	})
}

func TestUnit_HTTPTriggerDataSource_NotFound(t *testing.T) {
	srv := newMockHTTPTriggerServer(t)

	cfg := providerBlock(srv.url()) + `
data "sreagent_http_trigger" "missing" {
  name = "does-not-exist"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			contract.ExpectErrorStep(cfg, regexp.MustCompile(`HTTP Trigger Not Found`)),
		},
	})
}
