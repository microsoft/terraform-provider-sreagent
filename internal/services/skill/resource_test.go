// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package skill_test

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
	"github.com/microsoft/terraform-provider-sreagent/internal/services/skill"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

// mockSkillServer is a thread-safe in-memory SRE Agent data-plane server for unit contract tests.
type mockSkillServer struct {
	mu               sync.Mutex
	skills           map[string]client.SkillEnvelope
	caseFoldLookup   bool
	putCount         int
	deleteCount      int
	failNext502      int
	returnHTMLStatus int // 0 = disabled, otherwise HTTP status returned with text/html body
	listEnvelopeMode string
	server           *httptest.Server
}

func newMockSkillServer(t *testing.T) *mockSkillServer {
	t.Helper()
	m := &mockSkillServer{
		skills:           make(map[string]client.SkillEnvelope),
		listEnvelopeMode: "value",
	}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockSkillServer) url() string {
	return m.server.URL
}

func (m *mockSkillServer) seed(env client.SkillEnvelope) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if env.Type == "" {
		env.Type = "Skill"
	}
	m.skills[env.Name] = env
}

func (m *mockSkillServer) get(name string) (client.SkillEnvelope, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	env, ok := m.skills[name]
	return env, ok
}

func (m *mockSkillServer) remove(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.skills, name)
}

func (m *mockSkillServer) puts() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.putCount
}

func (m *mockSkillServer) deletes() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.deleteCount
}

func (m *mockSkillServer) setFailNext502(n int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.failNext502 = n
}

func (m *mockSkillServer) setReturnHTMLStatus(status int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.returnHTMLStatus = status
}

func (m *mockSkillServer) handle(w http.ResponseWriter, r *http.Request) {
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

	const prefix = "/api/v2/extendedAgent/skills"
	if r.URL.Path == prefix && r.Method == http.MethodGet {
		m.mu.Lock()
		items := make([]client.SkillEnvelope, 0, len(m.skills))
		for _, s := range m.skills {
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
		env, ok := m.skills[name]
		if !ok && m.caseFoldLookup {
			for k, v := range m.skills {
				if strings.EqualFold(k, name) {
					env = v
					ok = true
					break
				}
			}
		}
		m.mu.Unlock()
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"skill not found"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(env)

	case http.MethodPut:
		var env client.SkillEnvelope
		if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		env.Name = name
		if env.Type == "" {
			env.Type = "Skill"
		}
		m.mu.Lock()
		m.skills[name] = env
		m.putCount++
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(env)

	case http.MethodDelete:
		m.mu.Lock()
		_, existed := m.skills[name]
		delete(m.skills, name)
		m.deleteCount++
		m.mu.Unlock()
		if !existed {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":"skill not found"}`))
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

func TestUnit_SkillResource_FullLifecycleContract(t *testing.T) {
	srv := newMockSkillServer(t)

	createCfg := providerBlock(srv.url()) + `
resource "sreagent_skill" "triage" {
  name          = "incident-triage"
  description   = "Initial triage workflow."
  skill_content = "# Incident Triage\n\nStep 1: Inspect resource health."
  tools         = ["RunAzCliReadCommands"]

  additional_files = [
    {
      file_path = "references/checklist.md"
      content   = "- Check error rate\n- Check latency"
    },
  ]
}
`

	updateCfg := providerBlock(srv.url()) + `
resource "sreagent_skill" "triage" {
  name          = "incident-triage"
  description   = "Updated triage workflow."
  skill_content = "# Incident Triage v2\n\nStep 1: Inspect health and activity logs."
  tools         = ["RunAzCliReadCommands", "GetResourceHealth"]

  additional_files = [
    {
      file_path = "references/checklist.md"
      content   = "- Check error rate\n- Check saturation"
    },
    {
      file_path = "references/queries.md"
      content   = "Check recent error spikes."
    },
  ]
}
`

	replaceCfg := providerBlock(srv.url()) + `
resource "sreagent_skill" "triage" {
  name          = "incident-triage-v2"
  description   = "Updated triage workflow."
  skill_content = "# Incident Triage v2\n\nStep 1: Inspect health and activity logs."
  tools         = ["RunAzCliReadCommands", "GetResourceHealth"]

  additional_files = [
    {
      file_path = "references/checklist.md"
      content   = "- Check error rate\n- Check saturation"
    },
  ]
}
`

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		ProtoV6ProviderFactories: testProviderFactories(),
		ResourceAddress:          "sreagent_skill.triage",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_skill.triage", "name", "incident-triage"),
			resource.TestCheckResourceAttr("sreagent_skill.triage", "description", "Initial triage workflow."),
			resource.TestCheckResourceAttr("sreagent_skill.triage", "skill_content", "# Incident Triage\n\nStep 1: Inspect resource health."),
			resource.TestCheckResourceAttr("sreagent_skill.triage", "tools.#", "1"),
			resource.TestCheckTypeSetElemAttr("sreagent_skill.triage", "tools.*", "RunAzCliReadCommands"),
			resource.TestCheckResourceAttr("sreagent_skill.triage", "additional_files.#", "1"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_skill.triage", "name", "incident-triage"),
			resource.TestCheckResourceAttr("sreagent_skill.triage", "description", "Updated triage workflow."),
			resource.TestCheckResourceAttr("sreagent_skill.triage", "tools.#", "2"),
			resource.TestCheckTypeSetElemAttr("sreagent_skill.triage", "tools.*", "GetResourceHealth"),
			resource.TestCheckResourceAttr("sreagent_skill.triage", "additional_files.#", "2"),
		},
		ImportStateID:                        "incident-triage",
		ImportStateVerifyIdentifierAttribute: "name",
		MutateOutOfBand: func() {
			env, ok := srv.get("incident-triage")
			if !ok {
				t.Fatalf("expected incident-triage to exist before out-of-band edit")
			}
			env.Properties.Description = "Mutated out of band"
			env.Properties.Tools = []string{"ExternalTool"}
			srv.seed(env)
		},
		DeleteOutOfBand: func() {
			srv.remove("incident-triage")
		},
		ReplaceConfig: replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_skill.triage", "name", "incident-triage-v2"),
			resource.TestCheckResourceAttr("sreagent_skill.triage", "additional_files.#", "1"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			if _, ok := srv.get("incident-triage"); ok {
				return fmt.Errorf("skill incident-triage still exists after destroy")
			}
			if _, ok := srv.get("incident-triage-v2"); ok {
				return fmt.Errorf("skill incident-triage-v2 still exists after destroy")
			}
			return nil
		},
	})
}

func TestUnit_SkillResource_CreateAlreadyExistsRefused(t *testing.T) {
	srv := newMockSkillServer(t)
	srv.seed(client.SkillEnvelope{
		Name: "existing-skill",
		Properties: client.SkillProperties{
			Description:  "Pre-existing skill",
			SkillContent: "# Existing",
		},
	})

	cfg := providerBlock(srv.url()) + `
resource "sreagent_skill" "dup" {
  name          = "existing-skill"
  description   = "Should not overwrite."
  skill_content = "# New"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			contract.ExpectErrorStep(cfg, regexp.MustCompile(`Skill Already Exists[\s\S]*terraform\s+import`)),
		},
	})

	if srv.puts() != 0 {
		t.Fatalf("expected 0 PUT calls when pre-flight GET finds existing skill, got %d", srv.puts())
	}
}

func TestUnit_SkillResource_IdempotentDestroyAfterOutOfBand404(t *testing.T) {
	srv := newMockSkillServer(t)

	cfg := providerBlock(srv.url()) + `
resource "sreagent_skill" "ephemeral" {
  name          = "ephemeral-skill"
  description   = "Will be removed out of band before destroy."
  skill_content = "# Ephemeral"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check:  resource.TestCheckResourceAttr("sreagent_skill.ephemeral", "name", "ephemeral-skill"),
			},
			{
				PreConfig: func() {
					srv.remove("ephemeral-skill")
				},
				Config:  cfg,
				Destroy: true,
			},
		},
	})
}

func TestUnit_SkillResource_GatewayResilienceAndHTML404PreservesState(t *testing.T) {
	srv := newMockSkillServer(t)

	cfg := providerBlock(srv.url()) + `
resource "sreagent_skill" "resilient" {
  name          = "resilient-skill"
  description   = "Verifies gateway retry and HTML error handling."
  skill_content = "# Resilient"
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
				Check:  resource.TestCheckResourceAttr("sreagent_skill.resilient", "name", "resilient-skill"),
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

func TestUnit_SkillResource_ExternallyOwnedRefused(t *testing.T) {
	cases := []struct {
		name      string
		skillName string
		props     client.SkillProperties
		wantMatch string
	}{
		{
			name:      "plugin-installed skill refused on Read",
			skillName: "plugin-owned-skill",
			props: client.SkillProperties{
				Description:     "Managed by a plugin",
				SkillContent:    "# Plugin Skill",
				OwnershipFields: client.OwnershipFields{SourcePluginInstallation: "contoso/plugin@1.0.0"},
			},
			wantMatch: `Externally Managed Skill[\s\S]*sourcePluginInstallation`,
		},
		{
			name:      "workspace-backed skill refused on Read",
			skillName: "workspace-owned-skill",
			props: client.SkillProperties{
				Description:     "Backed by workspace",
				SkillContent:    "# Workspace Skill",
				OwnershipFields: client.OwnershipFields{WorkspacePath: "/workspace/skills/workspace-owned-skill"},
			},
			wantMatch: `Externally Managed Skill[\s\S]*workspacePath`,
		},
		{
			name:      "repository-managed skill refused on Read",
			skillName: "repo-owned-skill",
			props: client.SkillProperties{
				Description:     "Synced from a source code repository",
				SkillContent:    "# Repo Skill",
				OwnershipFields: client.OwnershipFields{SourceCodeRepo: "https://github.com/contoso/sre-skills"},
			},
			wantMatch: `Externally Managed Skill[\s\S]*sourceCodeRepo`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := newMockSkillServer(t)

			cfg := providerBlock(srv.url()) + fmt.Sprintf(`
resource "sreagent_skill" "managed" {
  name          = %q
  description   = "Initially managed by Terraform."
  skill_content = "# Managed"
}
`, tc.skillName)

			updateCfg := providerBlock(srv.url()) + fmt.Sprintf(`
resource "sreagent_skill" "managed" {
  name          = %q
  description   = "Attempted update to externally managed skill."
  skill_content = "# Managed"
}
`, tc.skillName)

			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: providertest.ProviderFactories(),
				Steps: []resource.TestStep{
					{
						Config: cfg,
						Check:  resource.TestCheckResourceAttr("sreagent_skill.managed", "name", tc.skillName),
					},
					{
						PreConfig: func() {
							srv.seed(client.SkillEnvelope{
								Name:       tc.skillName,
								Properties: tc.props,
							})
						},
						Config:      updateCfg,
						ExpectError: regexp.MustCompile(tc.wantMatch),
					},
					// Destroying an externally owned skill removes only Terraform state and skips remote DELETE.
					{
						Config:  cfg,
						Destroy: true,
					},
				},
			})

			if srv.deletes() != 0 {
				t.Fatalf("expected 0 remote DELETE calls for externally owned skill, got %d", srv.deletes())
			}
			if _, ok := srv.get(tc.skillName); !ok {
				t.Fatalf("expected externally owned skill %q to remain intact on server", tc.skillName)
			}
		})
	}
}

func TestUnit_SkillResource_CaseInsensitiveNamePreserved(t *testing.T) {
	srv := newMockSkillServer(t)
	srv.caseFoldLookup = true

	cfg := providertest.ProviderBlock(srv.url()) + `
resource "sreagent_skill" "cased" {
  name          = "incident-triage"
  description   = "Case preservation test."
  skill_content = "# Case Test"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check:  resource.TestCheckResourceAttr("sreagent_skill.cased", "name", "incident-triage"),
			},
			// Simulate server returning different casing on GET; Terraform must preserve prior casing with an empty plan.
			{
				PreConfig: func() {
					srv.remove("incident-triage")
					srv.seed(client.SkillEnvelope{
						Name: "Incident-Triage",
						Properties: client.SkillProperties{
							Description:  "Case preservation test.",
							SkillContent: "# Case Test",
						},
					})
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

func TestUnit_SkillResource_ImportInvalidID(t *testing.T) {
	t.Parallel()

	invalidIDs := []string{
		"",
		"   ",
		"../escape",
		"dir/skill",
		`dir\skill`,
		"-leading-hyphen",
		"has space",
	}

	res := skill.NewResource().(tfresource.ResourceWithImportState)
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

func TestUnit_SkillDataSources(t *testing.T) {
	srv := newMockSkillServer(t)
	srv.seed(client.SkillEnvelope{
		Name: "zeta-skill",
		Properties: client.SkillProperties{
			Description:  "Zeta description",
			Tools:        []string{"RunAzCliReadCommands"},
			SkillContent: "# Zeta",
		},
	})
	srv.seed(client.SkillEnvelope{
		Name: "alpha-skill",
		Properties: client.SkillProperties{
			Description:  "Alpha description",
			Tools:        []string{"RunAzCliReadCommands", "GetResourceHealth"},
			SkillContent: "# Alpha",
			AdditionalFiles: []client.SkillAdditionalFile{
				{FilePath: "docs/info.md", Content: "Alpha info"},
			},
		},
	})

	cfg := providerBlock(srv.url()) + `
data "sreagent_skill" "one" {
  name = "alpha-skill"
}

data "sreagent_skills" "all" {}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: testProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.sreagent_skill.one", "name", "alpha-skill"),
					resource.TestCheckResourceAttr("data.sreagent_skill.one", "description", "Alpha description"),
					resource.TestCheckResourceAttr("data.sreagent_skill.one", "skill_content", "# Alpha"),
					resource.TestCheckResourceAttr("data.sreagent_skill.one", "tools.#", "2"),
					resource.TestCheckResourceAttr("data.sreagent_skill.one", "additional_files.#", "1"),
					// sreagent_skills returns deterministically sorted list by name.
					resource.TestCheckResourceAttr("data.sreagent_skills.all", "skills.#", "2"),
					resource.TestCheckResourceAttr("data.sreagent_skills.all", "skills.0.name", "alpha-skill"),
					resource.TestCheckResourceAttr("data.sreagent_skills.all", "skills.1.name", "zeta-skill"),
				),
			},
		},
	})
}
