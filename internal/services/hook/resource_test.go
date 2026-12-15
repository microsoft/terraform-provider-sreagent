// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package hook_test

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
	"github.com/microsoft/terraform-provider-sreagent/internal/services/hook"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

func stringPtr(v string) *string { return &v }
func int64Ptr(v int64) *int64    { return &v }

// mockHookServer is a thread-safe in-memory SRE Agent data-plane server for unit contract tests.
type mockHookServer struct {
	mu               sync.Mutex
	hooks            map[string]client.HookEnvelope
	putCount         int
	deleteCount      int
	requestCount     int
	failNext502      int
	returnHTMLStatus int // 0 = disabled, otherwise HTTP status returned with text/html body
	listEnvelopeMode string
	server           *httptest.Server
}

func newMockHookServer(t *testing.T) *mockHookServer {
	t.Helper()
	m := &mockHookServer{
		hooks:            make(map[string]client.HookEnvelope),
		listEnvelopeMode: "value",
	}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockHookServer) url() string {
	return m.server.URL
}

func (m *mockHookServer) seed(env client.HookEnvelope) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if env.Type == "" {
		env.Type = "GlobalHook"
	}
	if env.Properties.ActivationMode == "" {
		env.Properties.ActivationMode = "always"
	}
	if env.Properties.Hook.Timeout == nil {
		env.Properties.Hook.Timeout = int64Ptr(30)
	}
	m.hooks[env.Name] = env
}

func (m *mockHookServer) get(name string) (client.HookEnvelope, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	env, ok := m.hooks[name]
	return env, ok
}

func (m *mockHookServer) remove(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.hooks, name)
}

func (m *mockHookServer) puts() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.putCount
}

func (m *mockHookServer) deletes() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.deleteCount
}

func (m *mockHookServer) requests() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.requestCount
}

func (m *mockHookServer) setFailNext502(n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failNext502 = n
}

func (m *mockHookServer) setReturnHTMLStatus(status int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.returnHTMLStatus = status
}

func (m *mockHookServer) handle(w http.ResponseWriter, r *http.Request) {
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

	const prefix = "/api/v2/extendedAgent/hooks"
	if r.URL.Path == prefix && r.Method == http.MethodGet {
		m.mu.Lock()
		items := make([]client.HookEnvelope, 0, len(m.hooks))
		for _, h := range m.hooks {
			items = append(items, h)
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
		env, ok := m.hooks[name]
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
		var env client.HookEnvelope
		if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		env.Name = name
		if env.Type == "" {
			env.Type = "GlobalHook"
		}
		// Simulate server-defaulted activationMode and hook.timeout returned by the live data plane.
		if env.Properties.ActivationMode == "" {
			env.Properties.ActivationMode = "always"
		}
		if env.Properties.Hook.Timeout == nil {
			env.Properties.Hook.Timeout = int64Ptr(30)
		}

		m.mu.Lock()
		m.hooks[name] = env
		m.putCount++
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(env)

	case http.MethodDelete:
		m.mu.Lock()
		_, existed := m.hooks[name]
		delete(m.hooks, name)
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

func TestUnit_HookResource_FullLifecycleContract(t *testing.T) {
	srv := newMockHookServer(t)

	// Omit activation_mode and timeout on Create to verify server defaults ("always" and 30).
	createCfg := providerBlock(srv.url()) + `
resource "sreagent_hook" "guard" {
  name        = "post-tool-check"
  event_type  = "PostToolUse"
  description = "Flag risky shell commands after execution."
  type        = "prompt"
  prompt      = "Warn if the last tool call looks destructive."
  matcher     = "Bash.*"
  fail_mode   = "Allow"
}
`

	updateCfg := providerBlock(srv.url()) + `
resource "sreagent_hook" "guard" {
  name            = "post-tool-check"
  event_type      = "Start"
  activation_mode = "onDemand"
  description     = "Review initial context for incident and portal runs."
  type            = "prompt"
  prompt          = "Confirm scope before running read-only diagnostics."
  fail_mode       = "Block"
  timeout         = 45
  model           = "gpt-4.1"
  sources         = ["Incident", "Portal"]
}
`

	replaceCfg := providerBlock(srv.url()) + `
resource "sreagent_hook" "guard" {
  name        = "post-tool-check-v2"
  event_type  = "PreToolUse"
  description = "Inspect shell invocations with a Python script."
  type        = "command"
  script      = "#!/usr/bin/env python3\nimport json\nprint(json.dumps({'decision': 'allow'}))"
  matcher     = "Bash.*"
  fail_mode   = "Allow"
  timeout     = 20
}
`

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		ProtoV6ProviderFactories: testProviderFactories(),
		ResourceAddress:          "sreagent_hook.guard",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_hook.guard", "name", "post-tool-check"),
			resource.TestCheckResourceAttr("sreagent_hook.guard", "event_type", "PostToolUse"),
			resource.TestCheckResourceAttr("sreagent_hook.guard", "activation_mode", "always"),
			resource.TestCheckResourceAttr("sreagent_hook.guard", "description", "Flag risky shell commands after execution."),
			resource.TestCheckResourceAttr("sreagent_hook.guard", "type", "prompt"),
			resource.TestCheckResourceAttr("sreagent_hook.guard", "prompt", "Warn if the last tool call looks destructive."),
			resource.TestCheckResourceAttr("sreagent_hook.guard", "matcher", "Bash.*"),
			resource.TestCheckResourceAttr("sreagent_hook.guard", "fail_mode", "Allow"),
			resource.TestCheckResourceAttr("sreagent_hook.guard", "timeout", "30"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_hook.guard", "name", "post-tool-check"),
			resource.TestCheckResourceAttr("sreagent_hook.guard", "event_type", "Start"),
			resource.TestCheckResourceAttr("sreagent_hook.guard", "activation_mode", "onDemand"),
			resource.TestCheckResourceAttr("sreagent_hook.guard", "fail_mode", "Block"),
			resource.TestCheckResourceAttr("sreagent_hook.guard", "timeout", "45"),
			resource.TestCheckResourceAttr("sreagent_hook.guard", "model", "gpt-4.1"),
			resource.TestCheckResourceAttr("sreagent_hook.guard", "sources.#", "2"),
			resource.TestCheckTypeSetElemAttr("sreagent_hook.guard", "sources.*", "Incident"),
			resource.TestCheckTypeSetElemAttr("sreagent_hook.guard", "sources.*", "Portal"),
			resource.TestCheckNoResourceAttr("sreagent_hook.guard", "matcher"),
		},
		ImportStateID:                        "post-tool-check",
		ImportStateVerifyIdentifierAttribute: "name",
		MutateOutOfBand: func() {
			env, ok := srv.get("post-tool-check")
			if !ok {
				t.Fatalf("expected post-tool-check to exist before out-of-band edit")
			}
			env.Properties.Description = stringPtr("Mutated out of band")
			env.Properties.Hook.Timeout = int64Ptr(90)
			env.Properties.Hook.Sources = []string{"Teams"}
			srv.seed(env)
		},
		DeleteOutOfBand: func() {
			srv.remove("post-tool-check")
		},
		ReplaceConfig: replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_hook.guard", "name", "post-tool-check-v2"),
			resource.TestCheckResourceAttr("sreagent_hook.guard", "event_type", "PreToolUse"),
			resource.TestCheckResourceAttr("sreagent_hook.guard", "type", "command"),
			resource.TestCheckResourceAttr("sreagent_hook.guard", "timeout", "20"),
			resource.TestCheckResourceAttr("sreagent_hook.guard", "matcher", "Bash.*"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			if _, ok := srv.get("post-tool-check"); ok {
				return fmt.Errorf("hook post-tool-check still exists after destroy")
			}
			if _, ok := srv.get("post-tool-check-v2"); ok {
				return fmt.Errorf("hook post-tool-check-v2 still exists after destroy")
			}
			return nil
		},
	})
}

func TestUnit_HookResource_StopAndCommandVariants(t *testing.T) {
	srv := newMockHookServer(t)

	cfg := providerBlock(srv.url()) + `
resource "sreagent_hook" "stop_check" {
  name           = "stop-quality-gate"
  event_type     = "Stop"
  type           = "prompt"
  prompt         = "Confirm root cause evidence is cited before stopping."
  max_rejections = 3
}

resource "sreagent_hook" "cmd_check" {
  name       = "pre-tool-command"
  event_type = "PreToolUse"
  type       = "command"
  command    = "echo '{\"decision\":\"allow\"}'"
  matcher    = "*"
}

resource "sreagent_hook" "bash_script" {
  name       = "post-tool-bash"
  event_type = "PostToolUse"
  type       = "command"
  script     = "#!/bin/bash\necho '{\"decision\":\"allow\"}'"
  matcher    = "Bash.*"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_hook.stop_check", "max_rejections", "3"),
					resource.TestCheckResourceAttr("sreagent_hook.stop_check", "activation_mode", "always"),
					resource.TestCheckResourceAttr("sreagent_hook.stop_check", "timeout", "30"),
					resource.TestCheckResourceAttr("sreagent_hook.cmd_check", "command", `echo '{"decision":"allow"}'`),
					resource.TestCheckResourceAttr("sreagent_hook.bash_script", "script", "#!/bin/bash\necho '{\"decision\":\"allow\"}'"),
				),
			},
			contract.EmptyPlanStep(cfg),
		},
	})
}

func TestUnit_HookResource_ValidateConfig(t *testing.T) {
	cases := []struct {
		name      string
		hcl       string
		wantError string
	}{
		{
			name: "prompt hook missing prompt",
			hcl: `
resource "sreagent_hook" "bad" {
  name       = "bad-hook"
  event_type = "Stop"
  type       = "prompt"
}
`,
			wantError: `Missing Prompt for Prompt Hook`,
		},
		{
			name: "prompt hook with command",
			hcl: `
resource "sreagent_hook" "bad" {
  name       = "bad-hook"
  event_type = "Stop"
  type       = "prompt"
  prompt     = "Check output."
  command    = "echo ok"
}
`,
			wantError: `Unexpected Command on Prompt Hook`,
		},
		{
			name: "prompt hook with script",
			hcl: `
resource "sreagent_hook" "bad" {
  name       = "bad-hook"
  event_type = "Stop"
  type       = "prompt"
  prompt     = "Check output."
  script     = "#!/bin/bash\necho ok"
}
`,
			wantError: `Unexpected Script on Prompt Hook`,
		},
		{
			name: "command hook missing command and script",
			hcl: `
resource "sreagent_hook" "bad" {
  name       = "bad-hook"
  event_type = "Stop"
  type       = "command"
}
`,
			wantError: `Missing Command or Script for Command Hook`,
		},
		{
			name: "command hook with both command and script",
			hcl: `
resource "sreagent_hook" "bad" {
  name       = "bad-hook"
  event_type = "Stop"
  type       = "command"
  command    = "echo ok"
  script     = "#!/bin/bash\necho ok"
}
`,
			wantError: `Conflicting Command and Script`,
		},
		{
			name: "command hook with prompt",
			hcl: `
resource "sreagent_hook" "bad" {
  name       = "bad-hook"
  event_type = "Stop"
  type       = "command"
  command    = "echo ok"
  prompt     = "Check output."
}
`,
			wantError: `Unexpected Prompt on Command Hook`,
		},
		{
			name: "script without valid shebang",
			hcl: `
resource "sreagent_hook" "bad" {
  name       = "bad-hook"
  event_type = "Stop"
  type       = "command"
  script     = "echo ok"
}
`,
			wantError: `Invalid Hook Script Shebang`,
		},
		{
			name: "PostToolUse missing matcher",
			hcl: `
resource "sreagent_hook" "bad" {
  name       = "bad-hook"
  event_type = "PostToolUse"
  type       = "prompt"
  prompt     = "Check tool call."
}
`,
			wantError: `Missing Matcher for PostToolUse Hook`,
		},
		{
			name: "max_rejections on non-Stop event",
			hcl: `
resource "sreagent_hook" "bad" {
  name           = "bad-hook"
  event_type     = "Start"
  type           = "prompt"
  prompt         = "Check start."
  max_rejections = 2
}
`,
			wantError: `Invalid max_rejections for Event Type`,
		},
		{
			name: "sources on non-Start event",
			hcl: `
resource "sreagent_hook" "bad" {
  name       = "bad-hook"
  event_type = "Stop"
  type       = "prompt"
  prompt     = "Check stop."
  sources    = ["Incident"]
}
`,
			wantError: `Invalid sources for Event Type`,
		},
		{
			name: "invalid fail_mode",
			hcl: `
resource "sreagent_hook" "bad" {
  name       = "bad-hook"
  event_type = "Stop"
  type       = "prompt"
  prompt     = "Check stop."
  fail_mode  = "Deny"
}
`,
			wantError: `Attribute fail_mode value must be one of`,
		},
		{
			name: "timeout less than 1",
			hcl: `
resource "sreagent_hook" "bad" {
  name       = "bad-hook"
  event_type = "Stop"
  type       = "prompt"
  prompt     = "Check stop."
  timeout    = 0
}
`,
			wantError: `Attribute timeout value must be at least 1`,
		},
		{
			name: "max_rejections out of range",
			hcl: `
resource "sreagent_hook" "bad" {
  name           = "bad-hook"
  event_type     = "Stop"
  type           = "prompt"
  prompt         = "Check stop."
  max_rejections = 26
}
`,
			wantError: `Attribute max_rejections value must be between 1 and 25`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := newMockHookServer(t)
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

func TestUnit_HookResource_CreateAlreadyExistsRefused(t *testing.T) {
	srv := newMockHookServer(t)
	srv.seed(client.HookEnvelope{
		Name: "existing-hook",
		Properties: client.HookProperties{
			EventType:      "Stop",
			ActivationMode: "always",
			Hook: client.HookDefinition{
				Type:   "prompt",
				Prompt: stringPtr("Existing unmanaged hook."),
			},
		},
	})

	cfg := providerBlock(srv.url()) + `
resource "sreagent_hook" "dup" {
  name       = "existing-hook"
  event_type = "Stop"
  type       = "prompt"
  prompt     = "Should not overwrite an existing hook."
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			contract.ExpectErrorStep(cfg, regexp.MustCompile(`Hook Already Exists[\s\S]*terraform\s+import`)),
		},
	})

	if srv.puts() != 0 {
		t.Fatalf("expected 0 PUT calls when pre-flight GET finds existing hook, got %d", srv.puts())
	}
}

func TestUnit_HookResource_IdempotentDestroyAfterOutOfBand404(t *testing.T) {
	srv := newMockHookServer(t)

	cfg := providerBlock(srv.url()) + `
resource "sreagent_hook" "ephemeral" {
  name       = "ephemeral-hook"
  event_type = "Stop"
  type       = "prompt"
  prompt     = "Temporary hook used to verify idempotent destroy after out-of-band deletion."
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check:  resource.TestCheckResourceAttr("sreagent_hook.ephemeral", "name", "ephemeral-hook"),
			},
			{
				PreConfig: func() {
					srv.remove("ephemeral-hook")
				},
				Config:  cfg,
				Destroy: true,
			},
		},
	})
}

func TestUnit_HookResource_GatewayResilienceAndHTML404PreservesState(t *testing.T) {
	srv := newMockHookServer(t)

	cfg := providerBlock(srv.url()) + `
resource "sreagent_hook" "resilient" {
  name       = "resilient-hook"
  event_type = "Stop"
  type       = "prompt"
  prompt     = "Hook used to verify gateway retry behavior and HTML 404 state preservation."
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
				Check:  resource.TestCheckResourceAttr("sreagent_hook.resilient", "name", "resilient-hook"),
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

func TestUnit_HookResource_ExternallyOwnedRefused(t *testing.T) {
	cases := []struct {
		name      string
		hookName  string
		ownership client.OwnershipFields
		wantMatch string
	}{
		{
			name:      "plugin-installed hook refused on Read",
			hookName:  "plugin-owned-hook",
			ownership: client.OwnershipFields{SourcePluginInstallation: "contoso/plugin@1.0.0"},
			wantMatch: `Externally Managed Hook[\s\S]*sourcePluginInstallation`,
		},
		{
			name:      "workspace-backed hook refused on Read",
			hookName:  "workspace-owned-hook",
			ownership: client.OwnershipFields{WorkspacePath: "/workspace/hooks/workspace-owned-hook"},
			wantMatch: `Externally Managed Hook[\s\S]*workspacePath`,
		},
		{
			name:      "repository-managed hook refused on Read",
			hookName:  "repo-owned-hook",
			ownership: client.OwnershipFields{SourceCodeRepo: "https://github.com/contoso/sre-hooks"},
			wantMatch: `Externally Managed Hook[\s\S]*sourceCodeRepo`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := newMockHookServer(t)

			cfg := providerBlock(srv.url()) + fmt.Sprintf(`
resource "sreagent_hook" "managed" {
  name       = %q
  event_type = "Stop"
  type       = "prompt"
  prompt     = "Initially managed by Terraform."
}
`, tc.hookName)

			updateCfg := providerBlock(srv.url()) + fmt.Sprintf(`
resource "sreagent_hook" "managed" {
  name       = %q
  event_type = "Stop"
  type       = "prompt"
  prompt     = "Attempted update to externally managed hook."
}
`, tc.hookName)

			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: testProviderFactories(),
				Steps: []resource.TestStep{
					{
						Config: cfg,
						Check:  resource.TestCheckResourceAttr("sreagent_hook.managed", "name", tc.hookName),
					},
					{
						PreConfig: func() {
							srv.seed(client.HookEnvelope{
								Name: tc.hookName,
								Properties: client.HookProperties{
									EventType:       "Stop",
									ActivationMode:  "always",
									Hook:            client.HookDefinition{Type: "prompt", Prompt: stringPtr("Initially managed by Terraform."), Timeout: int64Ptr(30)},
									OwnershipFields: tc.ownership,
								},
							})
						},
						Config:      updateCfg,
						ExpectError: regexp.MustCompile(tc.wantMatch),
					},
					// Destroying an externally owned hook removes only Terraform state and skips remote DELETE.
					{
						Config:  cfg,
						Destroy: true,
					},
				},
			})

			if srv.deletes() != 0 {
				t.Fatalf("expected 0 remote DELETE calls for externally owned hook, got %d", srv.deletes())
			}
			if _, ok := srv.get(tc.hookName); !ok {
				t.Fatalf("expected externally owned hook %q to remain intact on server", tc.hookName)
			}
		})
	}
}

func TestUnit_HookResource_ImportInvalidID(t *testing.T) {
	t.Parallel()

	invalidIDs := []string{
		"",
		"   ",
		"../escape",
		"dir/hook",
		`dir\hook`,
		"-leading-hyphen",
		"has space",
	}

	res := hook.NewResource().(tfresource.ResourceWithImportState)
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

func TestUnit_HookDataSources(t *testing.T) {
	srv := newMockHookServer(t)
	srv.seed(client.HookEnvelope{
		Name: "zeta-hook",
		Properties: client.HookProperties{
			EventType:      "Stop",
			ActivationMode: "always",
			Description:    stringPtr("Zeta stop gate"),
			Hook: client.HookDefinition{
				Type:          "prompt",
				Prompt:        stringPtr("Confirm summary is complete."),
				MaxRejections: int64Ptr(2),
				Timeout:       int64Ptr(30),
			},
		},
	})
	srv.seed(client.HookEnvelope{
		Name: "alpha-hook",
		Properties: client.HookProperties{
			EventType:      "Start",
			ActivationMode: "onDemand",
			Description:    stringPtr("Alpha start hook"),
			Hook: client.HookDefinition{
				Type:     "prompt",
				Prompt:   stringPtr("Gather initial context."),
				FailMode: stringPtr("Allow"),
				Timeout:  int64Ptr(45),
				Model:    stringPtr("gpt-4.1"),
				Sources:  []string{"Incident", "Portal"},
			},
		},
	})

	cfg := providerBlock(srv.url()) + `
data "sreagent_hook" "one" {
  name = "alpha-hook"
}

data "sreagent_hooks" "all" {}
`

	missingCfg := providerBlock(srv.url()) + `
data "sreagent_hook" "missing" {
  name = "does-not-exist"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.sreagent_hook.one", "name", "alpha-hook"),
					resource.TestCheckResourceAttr("data.sreagent_hook.one", "event_type", "Start"),
					resource.TestCheckResourceAttr("data.sreagent_hook.one", "activation_mode", "onDemand"),
					resource.TestCheckResourceAttr("data.sreagent_hook.one", "description", "Alpha start hook"),
					resource.TestCheckResourceAttr("data.sreagent_hook.one", "type", "prompt"),
					resource.TestCheckResourceAttr("data.sreagent_hook.one", "prompt", "Gather initial context."),
					resource.TestCheckResourceAttr("data.sreagent_hook.one", "fail_mode", "Allow"),
					resource.TestCheckResourceAttr("data.sreagent_hook.one", "timeout", "45"),
					resource.TestCheckResourceAttr("data.sreagent_hook.one", "model", "gpt-4.1"),
					resource.TestCheckResourceAttr("data.sreagent_hook.one", "sources.#", "2"),
					resource.TestCheckTypeSetElemAttr("data.sreagent_hook.one", "sources.*", "Incident"),
					resource.TestCheckTypeSetElemAttr("data.sreagent_hook.one", "sources.*", "Portal"),
					// sreagent_hooks returns deterministically sorted list by name.
					resource.TestCheckResourceAttr("data.sreagent_hooks.all", "hooks.#", "2"),
					resource.TestCheckResourceAttr("data.sreagent_hooks.all", "hooks.0.name", "alpha-hook"),
					resource.TestCheckResourceAttr("data.sreagent_hooks.all", "hooks.1.name", "zeta-hook"),
					resource.TestCheckResourceAttr("data.sreagent_hooks.all", "hooks.1.max_rejections", "2"),
				),
			},
			contract.ExpectErrorStep(missingCfg, regexp.MustCompile(`Hook Not Found`)),
		},
	})
}
