// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package plugin_installation_test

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
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

func stringPtr(v string) *string { return &v }

type mockInstallationServer struct {
	mu               sync.Mutex
	items            map[string]*client.PluginInstallation
	marketplacePolls int
	postCount        int
	putCount         int
	deleteCount      int
	returnHTMLStatus int
	server           *httptest.Server
}

func newMockInstallationServer(t *testing.T) *mockInstallationServer {
	t.Helper()
	m := &mockInstallationServer{
		items: make(map[string]*client.PluginInstallation),
	}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockInstallationServer) url() string { return m.server.URL }

func (m *mockInstallationServer) seed(inst client.PluginInstallation) {
	m.mu.Lock()
	defer m.mu.Unlock()
	copied := inst
	m.items[strings.ToLower(inst.Metadata.Name)] = &copied
}

func (m *mockInstallationServer) exists(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.items[strings.ToLower(name)]
	return ok
}

func (m *mockInstallationServer) setAutoUpdate(name string, autoUpdate bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if rec, ok := m.items[strings.ToLower(name)]; ok {
		rec.Spec.AutoUpdate = autoUpdate
	}
}

func (m *mockInstallationServer) remove(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.items, strings.ToLower(name))
}

func (m *mockInstallationServer) setReturnHTMLStatus(status int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.returnHTMLStatus = status
}

func (m *mockInstallationServer) posts() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.postCount
}

func (m *mockInstallationServer) puts() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.putCount
}

func (m *mockInstallationServer) deletes() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.deleteCount
}

func (m *mockInstallationServer) handle(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer mock-sre-token" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	m.mu.Lock()
	if m.returnHTMLStatus != 0 {
		status := m.returnHTMLStatus
		m.mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		_, _ = w.Write([]byte("<!DOCTYPE html><html><body>Gateway fallback</body></html>"))
		return
	}
	m.mu.Unlock()

	// Marketplace cloneStatus polling endpoint.
	if r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/api/v2/extendedAgent/pluginMarketplaces/") {
		mpName := strings.TrimPrefix(r.URL.Path, "/api/v2/extendedAgent/pluginMarketplaces/")
		m.mu.Lock()
		m.marketplacePolls++
		status := "Ready"
		if m.marketplacePolls == 1 {
			status = "Cloning"
		}
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(client.PluginMarketplaceEnvelope{
			Name: mpName,
			Type: "Marketplace",
			Properties: client.PluginMarketplaceProperties{
				SourceType:  "github",
				SourceURL:   "contoso/sre-plugins",
				CloneStatus: status,
			},
		})
		return
	}

	// Install pipeline endpoint: POST /api/v2/plugins/marketplaces/{marketplace}/plugins/{plugin}/install.
	if r.Method == http.MethodPost && strings.HasPrefix(r.URL.Path, "/api/v2/plugins/marketplaces/") && strings.HasSuffix(r.URL.Path, "/install") {
		trimmed := strings.TrimPrefix(r.URL.Path, "/api/v2/plugins/marketplaces/")
		trimmed = strings.TrimSuffix(trimmed, "/install")
		parts := strings.Split(trimmed, "/plugins/")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			http.NotFound(w, r)
			return
		}
		marketplaceName, pluginName := parts[0], parts[1]

		var req client.PluginInstallRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		autoUpdate := req.AutoUpdate != nil && *req.AutoUpdate
		installName := marketplaceName + "_" + pluginName

		// Intentionally return unsorted skills to verify deterministic state sorting.
		imported := []client.PluginInstallationImportedSkill{
			{
				SkillName:         pluginName + "-zeta",
				SourceSkillName:   pluginName + "-zeta",
				SourceSkillSubDir: "skills",
				ImportedAt:        stringPtr("2026-12-15T20:14:45Z"),
			},
			{
				SkillName:         pluginName + "-alpha",
				SourceSkillName:   pluginName + "-alpha",
				SourceSkillSubDir: "skills",
				ImportedAt:        stringPtr("2026-12-15T20:14:45Z"),
			},
		}

		inst := &client.PluginInstallation{
			Metadata: client.PluginInstallationMetadata{
				Name:      installName,
				Tags:      []string{"env:test"},
				CreatedAt: stringPtr("2026-12-15T20:14:45Z"),
				UpdatedAt: stringPtr("2026-12-15T20:14:45Z"),
			},
			Spec: client.PluginInstallationSpec{
				MarketplaceName: stringPtr(marketplaceName),
				PluginName:      pluginName,
				Description:     stringPtr("Description for " + pluginName + "."),
				Version:         stringPtr("0.2.0"),
				Source: &client.PluginInstallationSource{
					Type: "relative",
					Repo: stringPtr("contoso/sre-plugins"),
					URL:  stringPtr("./plugins/" + pluginName),
				},
				ImportedSkills: imported,
				SourceCommit:   stringPtr("83857471d6783b43728344f8f142ef8daa5653b0"),
				AutoUpdate:     autoUpdate,
			},
			McpConnectorStatus: &client.PluginInstallationMcpConnectorStatus{
				KnownStatus:   true,
				Configured:    []string{"conn-b", "conn-a"},
				Missing:       []string{},
				SetupRequired: false,
			},
		}

		m.mu.Lock()
		m.postCount++
		m.items[strings.ToLower(installName)] = inst
		m.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(client.PluginInstallResult{
			Success:          true,
			InstallationName: installName,
			SkillCount:       len(imported),
			ImportedSkills: []client.PluginInstallSkillInfo{
				{SkillName: pluginName + "-zeta", SourceSkillName: pluginName + "-zeta", SourceSkillSubDir: "skills"},
				{SkillName: pluginName + "-alpha", SourceSkillName: pluginName + "-alpha", SourceSkillSubDir: "skills"},
			},
		})
		return
	}

	// List endpoint: GET /api/v2/plugins/installations.
	if r.URL.Path == "/api/v2/plugins/installations" && r.Method == http.MethodGet {
		m.mu.Lock()
		values := make([]client.PluginInstallation, 0, len(m.items))
		for _, rec := range m.items {
			values = append(values, *rec)
		}
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"value": values})
		return
	}

	// Item endpoints: /api/v2/plugins/installations/{name}.
	if !strings.HasPrefix(r.URL.Path, "/api/v2/plugins/installations/") {
		http.NotFound(w, r)
		return
	}
	name := strings.TrimPrefix(r.URL.Path, "/api/v2/plugins/installations/")
	key := strings.ToLower(name)

	switch r.Method {
	case http.MethodGet:
		m.mu.Lock()
		rec, ok := m.items[key]
		m.mu.Unlock()
		if !ok {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(rec)

	case http.MethodPut:
		var body struct {
			Metadata client.PluginInstallationMetadata `json:"metadata"`
			Spec     client.PluginInstallationSpec     `json:"spec"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		m.mu.Lock()
		m.putCount++
		rec, ok := m.items[key]
		if !ok {
			m.mu.Unlock()
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
			return
		}
		rec.Spec.AutoUpdate = body.Spec.AutoUpdate
		updated := *rec
		m.mu.Unlock()

		// Mirror live server behavior: PUT returns document without mcpConnectorStatus.
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{
			"metadata": updated.Metadata,
			"spec":     updated.Spec,
		})

	case http.MethodDelete:
		m.mu.Lock()
		m.deleteCount++
		_, existed := m.items[key]
		delete(m.items, key)
		m.mu.Unlock()
		if existed {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		http.NotFound(w, r)
	}
}

func mockProviderFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return providertest.ProviderFactories()
}

func TestPluginInstallationResource_LifecycleAndDataSources(t *testing.T) {
	t.Parallel()

	srv := newMockInstallationServer(t)

	createCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_installation" "test" {
  marketplace_name = "contoso-plugins"
  plugin_name      = "plugin-authoring"
}
`, srv.url())

	updateCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_installation" "test" {
  marketplace_name = "contoso-plugins"
  plugin_name      = "plugin-authoring"
  auto_update      = true
}

data "sreagent_plugin_installation" "read" {
  name       = sreagent_plugin_installation.test.name
  depends_on = [sreagent_plugin_installation.test]
}

data "sreagent_plugin_installations" "all" {
  depends_on = [sreagent_plugin_installation.test]
}
`, srv.url())

	replaceCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_installation" "test" {
  marketplace_name = "contoso-plugins"
  plugin_name      = "pr-description"
  auto_update      = false
}
`, srv.url())

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		ProtoV6ProviderFactories: mockProviderFactories(),
		ResourceAddress:          "sreagent_plugin_installation.test",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "name", "contoso-plugins_plugin-authoring"),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "marketplace_name", "contoso-plugins"),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "plugin_name", "plugin-authoring"),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "auto_update", "false"),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "description", "Description for plugin-authoring."),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "version", "0.2.0"),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "source_type", "relative"),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "source_repo", "contoso/sre-plugins"),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "source_url", "./plugins/plugin-authoring"),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "source_commit", "83857471d6783b43728344f8f142ef8daa5653b0"),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "imported_skills.#", "2"),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "imported_skills.0.skill_name", "plugin-authoring-alpha"),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "imported_skills.1.skill_name", "plugin-authoring-zeta"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "name", "contoso-plugins_plugin-authoring"),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "auto_update", "true"),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "source_commit", "83857471d6783b43728344f8f142ef8daa5653b0"),
			resource.TestCheckResourceAttr("data.sreagent_plugin_installation.read", "name", "contoso-plugins_plugin-authoring"),
			resource.TestCheckResourceAttr("data.sreagent_plugin_installation.read", "auto_update", "true"),
			resource.TestCheckResourceAttr("data.sreagent_plugin_installation.read", "mcp_connector_status.known_status", "true"),
			resource.TestCheckResourceAttr("data.sreagent_plugin_installation.read", "mcp_connector_status.configured.#", "2"),
			resource.TestCheckResourceAttr("data.sreagent_plugin_installation.read", "mcp_connector_status.configured.0", "conn-a"),
			resource.TestCheckResourceAttr("data.sreagent_plugin_installation.read", "mcp_connector_status.configured.1", "conn-b"),
			resource.TestCheckResourceAttr("data.sreagent_plugin_installation.read", "mcp_connector_status.setup_required", "false"),
			resource.TestCheckResourceAttr("data.sreagent_plugin_installations.all", "plugin_installations.#", "1"),
			resource.TestCheckResourceAttr("data.sreagent_plugin_installations.all", "plugin_installations.0.name", "contoso-plugins_plugin-authoring"),
		},
		ImportStateID:                        "contoso-plugins_plugin-authoring",
		ImportStateVerifyIdentifierAttribute: "name",
		MutateOutOfBand: func() {
			srv.setAutoUpdate("contoso-plugins_plugin-authoring", false)
		},
		DeleteOutOfBand: func() {
			srv.remove("contoso-plugins_plugin-authoring")
		},
		ReplaceConfig: replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "name", "contoso-plugins_pr-description"),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "plugin_name", "pr-description"),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "auto_update", "false"),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "imported_skills.0.skill_name", "pr-description-alpha"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			if srv.exists("contoso-plugins_plugin-authoring") {
				return fmt.Errorf("contoso-plugins_plugin-authoring still exists after destroy")
			}
			if srv.exists("contoso-plugins_pr-description") {
				return fmt.Errorf("contoso-plugins_pr-description still exists after destroy")
			}
			if srv.puts() < 2 {
				return fmt.Errorf("expected at least 2 in-place PUTs (update + drift recovery), got %d", srv.puts())
			}
			if srv.posts() < 3 {
				return fmt.Errorf("expected at least 3 POST installs (create + recreate + replace), got %d", srv.posts())
			}
			if srv.deletes() < 2 {
				return fmt.Errorf("expected at least 2 DELETE calls (replace + final destroy), got %d", srv.deletes())
			}
			return nil
		},
	})
}

func TestPluginInstallationResource_CreateConflictHTMLGuardAndValidation(t *testing.T) {
	t.Parallel()

	t.Run("create fails if installation already exists", func(t *testing.T) {
		t.Parallel()
		srv := newMockInstallationServer(t)
		srv.seed(client.PluginInstallation{
			Metadata: client.PluginInstallationMetadata{Name: "contoso_existing"},
			Spec: client.PluginInstallationSpec{
				MarketplaceName: stringPtr("contoso"),
				PluginName:      "existing",
				Source:          &client.PluginInstallationSource{Type: "relative"},
			},
		})

		cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_installation" "dup" {
  marketplace_name = "contoso"
  plugin_name      = "existing"
}
`, srv.url())

		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: mockProviderFactories(),
			Steps: []resource.TestStep{
				contract.ExpectErrorStep(cfg, regexp.MustCompile(`Plugin Installation Already Exists`)),
			},
		})
		if srv.posts() != 0 {
			t.Fatalf("expected 0 POST calls on duplicate install, got %d", srv.posts())
		}
	})

	t.Run("HTML 404 on Read preserves state", func(t *testing.T) {
		t.Parallel()
		srv := newMockInstallationServer(t)
		cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_installation" "html" {
  marketplace_name = "contoso"
  plugin_name      = "html-test"
}
`, srv.url())

		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: mockProviderFactories(),
			Steps: []resource.TestStep{
				{
					Config: cfg,
					Check:  resource.TestCheckResourceAttr("sreagent_plugin_installation.html", "name", "contoso_html-test"),
				},
				{
					PreConfig: func() {
						srv.setReturnHTMLStatus(http.StatusNotFound)
					},
					Config:      cfg,
					ExpectError: regexp.MustCompile(`route unavailable`),
				},
				{
					PreConfig: func() {
						srv.setReturnHTMLStatus(0)
					},
					Config: cfg,
				},
			},
		})
	})

	t.Run("invalid marketplace_name or plugin_name rejected", func(t *testing.T) {
		t.Parallel()
		srv := newMockInstallationServer(t)

		badMarketplace := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_installation" "bad" {
  marketplace_name = "../escape"
  plugin_name      = "ok"
}
`, srv.url())

		badPlugin := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_installation" "bad" {
  marketplace_name = "ok"
  plugin_name      = "bad/plugin"
}
`, srv.url())

		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: mockProviderFactories(),
			Steps: []resource.TestStep{
				contract.ExpectErrorStep(badMarketplace, regexp.MustCompile(`Invalid Plugin marketplace Name`)),
				contract.ExpectErrorStep(badPlugin, regexp.MustCompile(`Invalid Plugin Name`)),
			},
		})
	})

	t.Run("list data source sorts deterministically and handles standalone installs", func(t *testing.T) {
		t.Parallel()
		srv := newMockInstallationServer(t)
		srv.seed(client.PluginInstallation{
			Metadata: client.PluginInstallationMetadata{Name: "z-standalone"},
			Spec: client.PluginInstallationSpec{
				MarketplaceName: nil,
				PluginName:      "standalone-plug",
				Source: &client.PluginInstallationSource{
					Type: "github",
					Repo: stringPtr("contoso/direct-plugin"),
				},
				AutoUpdate:       true,
				LastAutoUpdateAt: stringPtr("2026-12-15T19:00:00Z"),
				AutoUpdateRef:    stringPtr("main"),
			},
		})
		srv.seed(client.PluginInstallation{
			Metadata: client.PluginInstallationMetadata{Name: "a-mkt_plug"},
			Spec: client.PluginInstallationSpec{
				MarketplaceName: stringPtr("a-mkt"),
				PluginName:      "plug",
				Source:          &client.PluginInstallationSource{Type: "relative"},
			},
		})

		cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

data "sreagent_plugin_installations" "all" {}

data "sreagent_plugin_installation" "standalone" {
  name = "z-standalone"
}
`, srv.url())

		resource.UnitTest(t, resource.TestCase{
			ProtoV6ProviderFactories: mockProviderFactories(),
			Steps: []resource.TestStep{
				{
					Config: cfg,
					Check: resource.ComposeAggregateTestCheckFunc(
						resource.TestCheckResourceAttr("data.sreagent_plugin_installations.all", "plugin_installations.#", "2"),
						resource.TestCheckResourceAttr("data.sreagent_plugin_installations.all", "plugin_installations.0.name", "a-mkt_plug"),
						resource.TestCheckResourceAttr("data.sreagent_plugin_installations.all", "plugin_installations.1.name", "z-standalone"),
						resource.TestCheckNoResourceAttr("data.sreagent_plugin_installation.standalone", "marketplace_name"),
						resource.TestCheckResourceAttr("data.sreagent_plugin_installation.standalone", "plugin_name", "standalone-plug"),
						resource.TestCheckResourceAttr("data.sreagent_plugin_installation.standalone", "auto_update_ref", "main"),
						resource.TestCheckResourceAttr("data.sreagent_plugin_installation.standalone", "last_auto_update_at", "2026-12-15T19:00:00Z"),
					),
				},
			},
		})
	})
}
