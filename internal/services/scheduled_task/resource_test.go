// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package scheduled_task_test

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
	"time"

	tfresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/scheduled_task"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

func stringPtr(v string) *string { return &v }
func int64Ptr(v int64) *int64    { return &v }

// mockScheduledTaskServer simulates the SRE Agent data-plane scheduled tasks API,
// including server-defaulted fields and PUT merge semantics observed on live agents.
type mockScheduledTaskServer struct {
	mu               sync.Mutex
	tasks            map[string]client.ScheduledTaskEnvelope
	putCount         int
	deleteCount      int
	requestCount     int
	failNext502      int
	returnHTMLStatus int
	listEnvelopeMode string
	server           *httptest.Server
}

func newMockScheduledTaskServer(t *testing.T) *mockScheduledTaskServer {
	t.Helper()
	m := &mockScheduledTaskServer{
		tasks:            make(map[string]client.ScheduledTaskEnvelope),
		listEnvelopeMode: "value",
	}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockScheduledTaskServer) url() string {
	return m.server.URL
}

func (m *mockScheduledTaskServer) seed(env client.ScheduledTaskEnvelope) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if env.Type == "" {
		env.Type = "ScheduledTask"
	}
	if env.Properties.Description == nil {
		env.Properties.Description = stringPtr("")
	}
	if env.Properties.AgentMode == "" {
		env.Properties.AgentMode = "autonomous"
	}
	if env.Properties.Status == "" {
		env.Properties.Status = "Active"
	}
	if env.Properties.StartTime == nil {
		env.Properties.StartTime = stringPtr("2026-12-12T00:00:00Z")
	}
	if env.Properties.CreatedBy == "" {
		env.Properties.CreatedBy = "api"
	}
	m.tasks[env.Name] = env
}

func (m *mockScheduledTaskServer) get(name string) (client.ScheduledTaskEnvelope, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	env, ok := m.tasks[name]
	return env, ok
}

func (m *mockScheduledTaskServer) remove(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.tasks, name)
}

func (m *mockScheduledTaskServer) puts() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.putCount
}

func (m *mockScheduledTaskServer) deletes() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.deleteCount
}

func (m *mockScheduledTaskServer) requests() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.requestCount
}

func (m *mockScheduledTaskServer) setFailNext502(n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failNext502 = n
}

func (m *mockScheduledTaskServer) setReturnHTMLStatus(status int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.returnHTMLStatus = status
}

func (m *mockScheduledTaskServer) handle(w http.ResponseWriter, r *http.Request) {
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

	const prefix = "/api/v2/extendedAgent/scheduledtasks"
	if r.URL.Path == prefix && r.Method == http.MethodGet {
		m.mu.Lock()
		items := make([]client.ScheduledTaskEnvelope, 0, len(m.tasks))
		for _, task := range m.tasks {
			items = append(items, task)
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
		env, ok := m.tasks[name]
		m.mu.Unlock()
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(env)

	case http.MethodPut:
		var env client.ScheduledTaskEnvelope
		// The service keeps an omitted threadId. Only an explicit null clears it.
		if prior, ok := m.get(name); ok && prior.Properties.ThreadID != nil {
			env.Properties.ThreadID = stringPtr(*prior.Properties.ThreadID)
		}
		if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		env.Name = name
		if env.Type == "" {
			env.Type = "ScheduledTask"
		}

		m.mu.Lock()
		existing, existed := m.tasks[name]

		// Simulate live server defaults and merge quirks.
		if env.Properties.Description == nil {
			env.Properties.Description = stringPtr("")
		}
		if env.Properties.AgentMode == "" {
			env.Properties.AgentMode = "autonomous"
		}
		if env.Properties.Status == "" {
			if existed {
				env.Properties.Status = existing.Properties.Status
			} else {
				env.Properties.Status = "Active"
			}
		}
		if env.Properties.StartTime == nil {
			if existed && existing.Properties.StartTime != nil {
				env.Properties.StartTime = existing.Properties.StartTime
			} else {
				env.Properties.StartTime = stringPtr("2026-12-12T00:00:00Z")
			}
		}
		if existed {
			if env.Properties.CronExpression != existing.Properties.CronExpression {
				if start, err := time.Parse(time.RFC3339Nano, *env.Properties.StartTime); err == nil && start.Before(time.Now()) {
					env.Properties.StartTime = stringPtr(time.Now().UTC().Format(time.RFC3339Nano))
				}
			}
			// Live server ignores agent updates and preserves endTime/maxExecutions/modelTier/notificationChannel when null.
			env.Properties.Agent = existing.Properties.Agent
			if env.Properties.EndTime == nil {
				env.Properties.EndTime = existing.Properties.EndTime
			}
			if env.Properties.MaxExecutions == nil {
				env.Properties.MaxExecutions = existing.Properties.MaxExecutions
			}
			if env.Properties.NotificationChannel == nil {
				env.Properties.NotificationChannel = existing.Properties.NotificationChannel
			}
			if env.Properties.ModelTier == nil {
				env.Properties.ModelTier = existing.Properties.ModelTier
			}
		}
		if env.Properties.ModelTier != nil && *env.Properties.ModelTier == "" {
			env.Properties.ModelTier = nil
		}
		if env.Properties.CreatedBy == "" {
			env.Properties.CreatedBy = "api"
		}

		m.tasks[name] = env
		m.putCount++
		m.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(env)

	case http.MethodDelete:
		m.mu.Lock()
		_, existed := m.tasks[name]
		delete(m.tasks, name)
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
	return providertest.ProviderFactories(scheduled_task.NewResource, scheduled_task.NewDataSource)
}

func providerBlock(endpoint string) string {
	return providertest.ProviderBlock(endpoint)
}

func TestUnit_ScheduledTaskResource_FullLifecycleContract(t *testing.T) {
	t.Parallel()

	srv := newMockScheduledTaskServer(t)

	// Omit agent_mode and start_time on Create to verify server defaults ("autonomous" and server UTC timestamp).
	createCfg := providerBlock(srv.url()) + `
resource "sreagent_scheduled_task" "digest" {
  name                 = "daily-health-digest"
  cron_expression      = "0 9 * * 1-5"
  agent_prompt         = "Summarize overnight Azure resource health events."
  description          = "Weekday morning digest."
  enabled              = false
  end_time             = "2099-06-01T00:00:00Z"
  max_executions       = 5
  thread_id            = "11111111-2222-3333-4444-555555555555"
  notification_channel = "ops-digest"
  model_tier           = "GeneralPurpose"
}
`

	// Update in-place: toggle enabled to true, set agent_mode, update end_time & max_executions,
	// and clear description, thread_id, notification_channel, and model_tier.
	updateCfg := providerBlock(srv.url()) + `
resource "sreagent_scheduled_task" "digest" {
  name            = "daily-health-digest"
  cron_expression = "30 10 * * 1-5"
  agent_prompt    = "Summarize overnight resource health and failed deployments."
  enabled         = true
  agent_mode      = "review"
  start_time      = "2099-01-01T00:00:00Z"
  end_time        = "2099-12-31T23:59:59Z"
  max_executions  = 10
}
`

	replaceCfg := providerBlock(srv.url()) + `
resource "sreagent_scheduled_task" "digest" {
  name            = "daily-health-digest-v2"
  cron_expression = "0 6 * * 1"
  agent_prompt    = "Run weekly compliance summary."
  description     = "Replaced scheduled task bound to a subagent."
  enabled         = false
  agent_mode      = "readonly"
  agent           = "compliance-auditor"
}
`

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		ProtoV6ProviderFactories: testProviderFactories(),
		ResourceAddress:          "sreagent_scheduled_task.digest",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "name", "daily-health-digest"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "cron_expression", "0 9 * * 1-5"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "description", "Weekday morning digest."),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "enabled", "false"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "status", "Paused"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "agent_mode", "autonomous"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "start_time", "2026-12-12T00:00:00Z"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "end_time", "2099-06-01T00:00:00Z"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "max_executions", "5"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "thread_id", "11111111-2222-3333-4444-555555555555"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "notification_channel", "ops-digest"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "model_tier", "GeneralPurpose"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "created_by", "api"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "name", "daily-health-digest"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "cron_expression", "30 10 * * 1-5"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "enabled", "true"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "status", "Active"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "agent_mode", "review"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "start_time", "2099-01-01T00:00:00Z"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "end_time", "2099-12-31T23:59:59Z"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "max_executions", "10"),
			resource.TestCheckNoResourceAttr("sreagent_scheduled_task.digest", "description"),
			resource.TestCheckNoResourceAttr("sreagent_scheduled_task.digest", "thread_id"),
			resource.TestCheckNoResourceAttr("sreagent_scheduled_task.digest", "notification_channel"),
			resource.TestCheckNoResourceAttr("sreagent_scheduled_task.digest", "model_tier"),
		},
		ImportStateID:                        "daily-health-digest",
		ImportStateVerifyIdentifierAttribute: "name",
		MutateOutOfBand: func() {
			env, ok := srv.get("daily-health-digest")
			if !ok {
				t.Fatalf("expected daily-health-digest to exist before out-of-band edit")
			}
			env.Properties.Status = "Paused"
			env.Properties.AgentPrompt = "Out-of-band edited prompt"
			srv.seed(env)
		},
		DeleteOutOfBand: func() {
			srv.remove("daily-health-digest")
		},
		ReplaceConfig: replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "name", "daily-health-digest-v2"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "enabled", "false"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "status", "Paused"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "agent_mode", "readonly"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.digest", "agent", "compliance-auditor"),
			resource.TestCheckNoResourceAttr("sreagent_scheduled_task.digest", "end_time"),
			resource.TestCheckNoResourceAttr("sreagent_scheduled_task.digest", "max_executions"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			if _, ok := srv.get("daily-health-digest"); ok {
				return fmt.Errorf("scheduled task daily-health-digest still exists after destroy")
			}
			if _, ok := srv.get("daily-health-digest-v2"); ok {
				return fmt.Errorf("scheduled task daily-health-digest-v2 still exists after destroy")
			}
			return nil
		},
	})
}

func TestUnit_ScheduledTaskResource_CronChangeMovesPastStartTime(t *testing.T) {
	t.Parallel()

	config := func(url, cron, startTime string) string {
		return providerBlock(url) + fmt.Sprintf(`
resource "sreagent_scheduled_task" "test" {
  name            = "cron-change"
  cron_expression = %q
  agent_prompt    = "Check system health."
  enabled         = false
%s
}
`, cron, startTime)
	}

	for name, startTime := range map[string]string{
		"start_time from the server": "",
		"start_time configured":      `  start_time = "2020-01-01T00:00:00Z"`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := newMockScheduledTaskServer(t)
			checks := []resource.TestCheckFunc{
				resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "cron_expression", "0 7 * * *"),
			}
			if startTime != "" {
				checks = append(checks, resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "start_time", "2020-01-01T00:00:00Z"))
			} else {
				checks = append(checks, func(s *terraform.State) error {
					task, ok := srv.get("cron-change")
					if !ok || task.Properties.StartTime == nil {
						return fmt.Errorf("missing updated task start time")
					}
					return resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "start_time", *task.Properties.StartTime)(s)
				})
			}
			updated := config(srv.url(), "0 7 * * *", startTime)
			steps := []resource.TestStep{
				{Config: config(srv.url(), "0 6 * * *", startTime)},
				contract.ExpectActionStep(updated, "sreagent_scheduled_task.test", plancheck.ResourceActionUpdate, checks...),
			}
			if startTime != "" {
				otherEdit := strings.Replace(updated, "Check system health.", "Check availability.", 1)
				steps = append(steps, contract.ExpectActionStep(otherEdit, "sreagent_scheduled_task.test", plancheck.ResourceActionUpdate,
					func(_ *terraform.State) error {
						task, ok := srv.get("cron-change")
						if !ok || task.Properties.StartTime == nil || *task.Properties.StartTime == "2020-01-01T00:00:00Z" {
							return fmt.Errorf("unrelated update reset the adjusted start time")
						}
						return nil
					}),
					resource.TestStep{
						PreConfig: func() {
							task, _ := srv.get("cron-change")
							task.Properties.StartTime = stringPtr("2021-01-01T00:00:00Z")
							srv.seed(task)
						},
						Config: otherEdit,
						ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
							plancheck.ExpectResourceAction("sreagent_scheduled_task.test", plancheck.ResourceActionUpdate),
						}},
					})
			}
			resource.UnitTest(t, resource.TestCase{ProtoV6ProviderFactories: testProviderFactories(), Steps: steps})
		})
	}
}

func TestUnit_ScheduledTaskResource_ReplaceOnAgentChangeAndClearQuirks(t *testing.T) {
	t.Parallel()

	srv := newMockScheduledTaskServer(t)

	initialCfg := providerBlock(srv.url()) + `
resource "sreagent_scheduled_task" "quirk" {
  name            = "replace-quirk-task"
  cron_expression = "0 0 1 1 *"
  agent_prompt    = "Check system health."
  enabled         = false
  agent           = "subagent-a"
  end_time        = "2099-12-31T23:59:59Z"
  max_executions  = 5
}
`

	changeAgentCfg := providerBlock(srv.url()) + `
resource "sreagent_scheduled_task" "quirk" {
  name            = "replace-quirk-task"
  cron_expression = "0 0 1 1 *"
  agent_prompt    = "Check system health."
  enabled         = false
  agent           = "subagent-b"
  end_time        = "2099-12-31T23:59:59Z"
  max_executions  = 5
}
`

	clearEndTimeAndMaxExecCfg := providerBlock(srv.url()) + `
resource "sreagent_scheduled_task" "quirk" {
  name            = "replace-quirk-task"
  cron_expression = "0 0 1 1 *"
  agent_prompt    = "Check system health."
  enabled         = false
  agent           = "subagent-b"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: initialCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_scheduled_task.quirk", "agent", "subagent-a"),
					resource.TestCheckResourceAttr("sreagent_scheduled_task.quirk", "end_time", "2099-12-31T23:59:59Z"),
					resource.TestCheckResourceAttr("sreagent_scheduled_task.quirk", "max_executions", "5"),
				),
			},
			contract.ExpectActionStep(
				changeAgentCfg,
				"sreagent_scheduled_task.quirk",
				plancheck.ResourceActionReplace,
				resource.TestCheckResourceAttr("sreagent_scheduled_task.quirk", "agent", "subagent-b"),
			),
			contract.ExpectActionStep(
				clearEndTimeAndMaxExecCfg,
				"sreagent_scheduled_task.quirk",
				plancheck.ResourceActionReplace,
				resource.TestCheckNoResourceAttr("sreagent_scheduled_task.quirk", "end_time"),
				resource.TestCheckNoResourceAttr("sreagent_scheduled_task.quirk", "max_executions"),
			),
		},
	})
}

func TestUnit_ScheduledTaskResource_ValidateConfig(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		hcl       string
		wantError string
	}{
		{
			name: "6-field cron expression rejected",
			hcl: `
resource "sreagent_scheduled_task" "bad" {
  name            = "bad-task"
  cron_expression = "0 0 9 * * 1-5"
  agent_prompt    = "Summarize health."
}
`,
			wantError: `Invalid Cron Expression`,
		},
		{
			name: "cron with leading whitespace rejected",
			hcl: `
resource "sreagent_scheduled_task" "bad" {
  name            = "bad-task"
  cron_expression = " 0 9 * * 1-5"
  agent_prompt    = "Summarize health."
}
`,
			wantError: `Invalid Cron Expression`,
		},
		{
			name: "invalid cron token rejected",
			hcl: `
resource "sreagent_scheduled_task" "bad" {
  name            = "bad-task"
  cron_expression = "0 9 * * ?!"
  agent_prompt    = "Summarize health."
}
`,
			wantError: `Invalid Cron Expression`,
		},
		{
			name: "non-UTC start_time rejected",
			hcl: `
resource "sreagent_scheduled_task" "bad" {
  name            = "bad-task"
  cron_expression = "0 9 * * 1-5"
  agent_prompt    = "Summarize health."
  start_time      = "2099-01-01T02:00:00+02:00"
}
`,
			wantError: `Invalid UTC Timestamp`,
		},
		{
			name: "malformed end_time rejected",
			hcl: `
resource "sreagent_scheduled_task" "bad" {
  name            = "bad-task"
  cron_expression = "0 9 * * 1-5"
  agent_prompt    = "Summarize health."
  end_time        = "not-a-timestampZ"
}
`,
			wantError: `Invalid UTC Timestamp`,
		},
		{
			name: "end_time before start_time rejected",
			hcl: `
resource "sreagent_scheduled_task" "bad" {
  name            = "bad-task"
  cron_expression = "0 9 * * 1-5"
  agent_prompt    = "Summarize health."
  start_time      = "2099-06-01T00:00:00Z"
  end_time        = "2099-01-01T00:00:00Z"
}
`,
			wantError: `Invalid Time Window`,
		},
		{
			name: "end_time equal to start_time rejected",
			hcl: `
resource "sreagent_scheduled_task" "bad" {
  name            = "bad-task"
  cron_expression = "0 9 * * 1-5"
  agent_prompt    = "Summarize health."
  start_time      = "2099-06-01T00:00:00Z"
  end_time        = "2099-06-01T00:00:00Z"
}
`,
			wantError: `Invalid Time Window`,
		},
		{
			name: "invalid agent_mode rejected",
			hcl: `
resource "sreagent_scheduled_task" "bad" {
  name            = "bad-task"
  cron_expression = "0 9 * * 1-5"
  agent_prompt    = "Summarize health."
  agent_mode      = "interactive"
}
`,
			wantError: `Invalid Agent Mode`,
		},
		{
			name: "invalid model_tier rejected",
			hcl: `
resource "sreagent_scheduled_task" "bad" {
  name            = "bad-tier"
  cron_expression = "0 9 * * *"
  agent_prompt    = "Check health."
  model_tier      = "standard"
}
`,
			wantError: `Attribute model_tier value must be one of`,
		},
		{
			name: "invalid thread_id rejected",
			hcl: `
resource "sreagent_scheduled_task" "bad" {
  name            = "bad-thread"
  cron_expression = "0 9 * * *"
  agent_prompt    = "Check health."
  thread_id       = "not-a-guid"
}
`,
			wantError: `Invalid GUID`,
		},
		{
			name: "max_executions less than 1 rejected",
			hcl: `
resource "sreagent_scheduled_task" "bad" {
  name            = "bad-task"
  cron_expression = "0 9 * * 1-5"
  agent_prompt    = "Summarize health."
  max_executions  = 0
}
`,
			wantError: `Attribute max_executions value must be at least 1`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv := newMockScheduledTaskServer(t)
			providertest.ExpectConfigError(t, testProviderFactories(), providerBlock(srv.url())+tc.hcl, regexp.MustCompile(tc.wantError))

			if srv.requests() != 0 {
				t.Fatalf("expected 0 HTTP requests for plan-time validation failure, got %d", srv.requests())
			}
		})
	}
}

func TestUnit_ScheduledTaskResource_CreateAlreadyExistsRefused(t *testing.T) {
	t.Parallel()

	srv := newMockScheduledTaskServer(t)
	srv.seed(client.ScheduledTaskEnvelope{
		Name: "existing-task",
		Properties: client.ScheduledTaskProperties{
			CronExpression: "0 9 * * *",
			AgentPrompt:    "Existing unmanaged scheduled task.",
			Status:         "Paused",
		},
	})

	cfg := providerBlock(srv.url()) + `
resource "sreagent_scheduled_task" "dup" {
  name            = "existing-task"
  cron_expression = "0 9 * * *"
  agent_prompt    = "Should not overwrite existing task."
  enabled         = false
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			contract.ExpectErrorStep(cfg, regexp.MustCompile(`Scheduled Task Already Exists[\s\S]*terraform\s+import`)),
		},
	})

	if srv.puts() != 0 {
		t.Fatalf("expected 0 PUT calls when pre-flight GET finds existing scheduled task, got %d", srv.puts())
	}
}

func TestUnit_ScheduledTaskResource_IdempotentDestroyAfterOutOfBand404(t *testing.T) {
	t.Parallel()

	srv := newMockScheduledTaskServer(t)

	cfg := providerBlock(srv.url()) + `
resource "sreagent_scheduled_task" "ephemeral" {
  name            = "ephemeral-task"
  cron_expression = "0 0 1 1 *"
  agent_prompt    = "Temporary task used to verify idempotent destroy after out-of-band deletion."
  enabled         = false
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check:  resource.TestCheckResourceAttr("sreagent_scheduled_task.ephemeral", "name", "ephemeral-task"),
			},
			{
				PreConfig: func() {
					srv.remove("ephemeral-task")
				},
				Config:  cfg,
				Destroy: true,
			},
		},
	})
}

func TestUnit_ScheduledTaskResource_GatewayResilienceAndHTML404PreservesState(t *testing.T) {
	t.Parallel()

	srv := newMockScheduledTaskServer(t)

	cfg := providerBlock(srv.url()) + `
resource "sreagent_scheduled_task" "resilient" {
  name            = "resilient-task"
  cron_expression = "0 0 1 1 *"
  agent_prompt    = "Task used to verify gateway retry behavior and HTML 404 state preservation."
  enabled         = false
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
				Check:  resource.TestCheckResourceAttr("sreagent_scheduled_task.resilient", "name", "resilient-task"),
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

func TestUnit_ScheduledTaskResource_ExternalOwnershipRefused(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		owner client.OwnershipFields
		want  string
	}{
		{
			name:  "plugin owned",
			owner: client.OwnershipFields{SourcePluginInstallation: "contoso/plugin@1.0.0"},
			want:  `Externally Managed Scheduled Task[\s\S]*sourcePluginInstallation`,
		},
		{
			name:  "workspace backed",
			owner: client.OwnershipFields{WorkspacePath: "/workspace/tasks/managed"},
			want:  `Externally Managed Scheduled Task[\s\S]*workspacePath`,
		},
		{
			name:  "repo managed",
			owner: client.OwnershipFields{SourceCodeRepo: "https://github.com/contoso/tasks"},
			want:  `Externally Managed Scheduled Task[\s\S]*sourceCodeRepo`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv := newMockScheduledTaskServer(t)

			cfg := providerBlock(srv.url()) + `
resource "sreagent_scheduled_task" "owned" {
  name            = "owned-task"
  cron_expression = "0 0 1 1 *"
  agent_prompt    = "Task whose ownership becomes external after creation."
  enabled         = false
}
`

			updateCfg := providerBlock(srv.url()) + `
resource "sreagent_scheduled_task" "owned" {
  name            = "owned-task"
  cron_expression = "0 0 1 1 *"
  agent_prompt    = "Attempted update to externally managed scheduled task."
  enabled         = false
}
`

			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviderFactories(),
				Steps: []resource.TestStep{
					{
						Config: cfg,
						Check:  resource.TestCheckResourceAttr("sreagent_scheduled_task.owned", "name", "owned-task"),
					},
					{
						PreConfig: func() {
							env, _ := srv.get("owned-task")
							env.Properties.OwnershipFields = tc.owner
							srv.seed(env)
						},
						Config:      updateCfg,
						ExpectError: regexp.MustCompile(tc.want),
					},
					// Destroying an externally owned scheduled task removes only Terraform state and skips remote DELETE.
					{
						Config:  cfg,
						Destroy: true,
					},
				},
			})

			if srv.deletes() != 0 {
				t.Fatalf("expected 0 remote DELETE calls for externally owned scheduled task, got %d", srv.deletes())
			}
			if _, ok := srv.get("owned-task"); !ok {
				t.Fatalf("expected externally owned scheduled task %q to remain intact on server", "owned-task")
			}
		})
	}
}

func TestUnit_ScheduledTaskResource_TerminalStatusesProduceEmptyPlan(t *testing.T) {
	t.Parallel()

	srv := newMockScheduledTaskServer(t)

	initialCfg := providerBlock(srv.url()) + `
resource "sreagent_scheduled_task" "terminal" {
  name            = "terminal-status-task"
  cron_expression = "0 9 * * *"
  agent_prompt    = "Initial prompt."
  enabled         = true
}
`

	updatedPromptCfg := providerBlock(srv.url()) + `
resource "sreagent_scheduled_task" "terminal" {
  name            = "terminal-status-task"
  cron_expression = "0 9 * * *"
  agent_prompt    = "Updated prompt while terminal."
  enabled         = true
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: initialCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_scheduled_task.terminal", "enabled", "true"),
					resource.TestCheckResourceAttr("sreagent_scheduled_task.terminal", "status", "Active"),
				),
			},
			// A Completed task with enabled = true MUST produce an empty plan.
			{
				PreConfig: func() {
					env, _ := srv.get("terminal-status-task")
					env.Properties.Status = "Completed"
					srv.seed(env)
				},
				Config: initialCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
			// Updating agent_prompt while Completed must NOT send status=Active or silently reactivate it.
			{
				Config: updatedPromptCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_scheduled_task.terminal", "agent_prompt", "Updated prompt while terminal."),
					resource.TestCheckResourceAttr("sreagent_scheduled_task.terminal", "enabled", "true"),
					resource.TestCheckResourceAttr("sreagent_scheduled_task.terminal", "status", "Completed"),
				),
			},
			// Failed and Expired terminal statuses also produce empty plans with enabled = true.
			{
				PreConfig: func() {
					env, _ := srv.get("terminal-status-task")
					env.Properties.Status = "Failed"
					srv.seed(env)
				},
				Config: updatedPromptCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
			{
				PreConfig: func() {
					env, _ := srv.get("terminal-status-task")
					env.Properties.Status = "Expired"
					srv.seed(env)
				},
				Config: updatedPromptCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		},
	})
}

func TestUnit_ScheduledTaskResource_ImportStateRejectsInvalidIDs(t *testing.T) {
	t.Parallel()

	r := scheduled_task.NewResource().(tfresource.ResourceWithImportState)
	for _, invalidID := range []string{"", "../escape", "nested/task", `bad\task`, "-leading-dash"} {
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

func TestUnit_ScheduledTaskDataSources(t *testing.T) {
	t.Parallel()

	srv := newMockScheduledTaskServer(t)
	srv.seed(client.ScheduledTaskEnvelope{
		Name: "z-weekly-audit",
		Properties: client.ScheduledTaskProperties{
			Description:    stringPtr("Weekly compliance audit."),
			CronExpression: "0 6 * * 1",
			AgentPrompt:    "Check policy compliance.",
			AgentMode:      "readonly",
			Status:         "Paused",
			StartTime:      stringPtr("2026-07-01T00:00:00Z"),
			CreatedBy:      "api",
		},
	})
	srv.seed(client.ScheduledTaskEnvelope{
		Name: "a-daily-digest",
		Properties: client.ScheduledTaskProperties{
			Description:         stringPtr("Daily health digest."),
			CronExpression:      "0 9 * * 1-5",
			AgentPrompt:         "Summarize overnight alerts.",
			Agent:               stringPtr("incident-investigator"),
			AgentMode:           "review",
			Status:              "Active",
			StartTime:           stringPtr("2026-07-01T00:00:00Z"),
			EndTime:             stringPtr("2026-12-31T23:59:59Z"),
			MaxExecutions:       int64Ptr(100),
			NotificationChannel: stringPtr("ops-digest"),
			ModelTier:           stringPtr("GeneralPurpose"),
			CreatedBy:           "api",
		},
	})

	cfg := providerBlock(srv.url()) + `
data "sreagent_scheduled_task" "one" {
  name = "a-daily-digest"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.sreagent_scheduled_task.one", "name", "a-daily-digest"),
					resource.TestCheckResourceAttr("data.sreagent_scheduled_task.one", "cron_expression", "0 9 * * 1-5"),
					resource.TestCheckResourceAttr("data.sreagent_scheduled_task.one", "enabled", "true"),
					resource.TestCheckResourceAttr("data.sreagent_scheduled_task.one", "status", "Active"),
					resource.TestCheckResourceAttr("data.sreagent_scheduled_task.one", "agent_mode", "review"),
					resource.TestCheckResourceAttr("data.sreagent_scheduled_task.one", "agent", "incident-investigator"),
					resource.TestCheckResourceAttr("data.sreagent_scheduled_task.one", "max_executions", "100"),
					resource.TestCheckResourceAttr("data.sreagent_scheduled_task.one", "notification_channel", "ops-digest"),
					resource.TestCheckResourceAttr("data.sreagent_scheduled_task.one", "model_tier", "GeneralPurpose"),
					resource.TestCheckResourceAttr("data.sreagent_scheduled_task.one", "created_by", "api"),
				),
			},
		},
	})
}

func TestUnit_ScheduledTaskDataSource_NotFound(t *testing.T) {
	t.Parallel()

	srv := newMockScheduledTaskServer(t)

	cfg := providerBlock(srv.url()) + `
data "sreagent_scheduled_task" "missing" {
  name = "does-not-exist"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			contract.ExpectErrorStep(cfg, regexp.MustCompile(`Scheduled Task Not Found`)),
		},
	})
}
