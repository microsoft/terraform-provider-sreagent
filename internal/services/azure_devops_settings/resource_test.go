// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package azure_devops_settings_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/azure_devops_settings"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

const addr = "sreagent_azure_devops_settings.test"

var groups = []string{"code", "workItems", "pipelines", "search", "testPlans", "wiki"}

type mockSettingsServer struct {
	mu       sync.Mutex
	settings map[string]any
	puts     []map[string]any
	server   *httptest.Server
}

func newMockSettingsServer(t *testing.T) *mockSettingsServer {
	t.Helper()
	m := &mockSettingsServer{settings: map[string]any{}}
	for _, g := range groups {
		m.settings[g] = true
	}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

// handle turns omitted switches back on, as the service does.
func (m *mockSettingsServer) handle(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path != "/api/v2/azuredevops/config" {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"not found"}`))
		return
	}
	if r.Method == http.MethodPut {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		m.puts = append(m.puts, body)
		next := map[string]any{}
		for _, g := range groups {
			next[g] = true
		}
		for k, v := range body {
			next[k] = v
		}
		m.settings = next
	}
	_ = json.NewEncoder(w).Encode(m.settings)
}

func (m *mockSettingsServer) set(key string, value any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.settings[key] = value
}

func (m *mockSettingsServer) checkAllOn(*terraform.State) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, g := range groups {
		if m.settings[g] != true {
			return fmt.Errorf("group %q is still off after destroy", g)
		}
	}
	return nil
}

func TestUnit_AzureDevOpsSettingsResource_Lifecycle(t *testing.T) {
	t.Parallel()

	srv := newMockSettingsServer(t)
	srv.set("futureGroup", "keep-me")
	block := providertest.ProviderBlock(srv.server.URL)

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		ProtoV6ProviderFactories: providertest.ProviderFactories(azure_devops_settings.NewResource, azure_devops_settings.NewDataSource),
		ResourceAddress:          addr,
		CreateConfig:             block + "\nresource \"sreagent_azure_devops_settings\" \"test\" {\n  wiki = false\n}\n",
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(addr, "id", "default"),
			resource.TestCheckResourceAttr(addr, "wiki", "false"),
			resource.TestCheckResourceAttr(addr, "code", "true"),
		},
		UpdateConfig: block + `
resource "sreagent_azure_devops_settings" "test" {
  pipelines  = false
  test_plans = false
}

data "sreagent_azure_devops_settings" "read" {
  depends_on = [sreagent_azure_devops_settings.test]
}
`,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(addr, "wiki", "true"),
			resource.TestCheckResourceAttr("data.sreagent_azure_devops_settings.read", "pipelines", "false"),
			resource.TestCheckResourceAttr("data.sreagent_azure_devops_settings.read", "test_plans", "false"),
			resource.TestCheckResourceAttr("data.sreagent_azure_devops_settings.read", "search", "true"),
		},
		ImportStateID:                        "default",
		ImportStateVerifyIdentifierAttribute: "id",
		MutateOutOfBand:                      func() { srv.set("code", false) },
		CheckDestroy:                         srv.checkAllOn,
	})

	srv.mu.Lock()
	defer srv.mu.Unlock()
	for i, put := range srv.puts {
		for _, g := range groups {
			if _, ok := put[g]; !ok {
				t.Errorf("PUT %d omitted %q, which the server would turn back on", i, g)
			}
		}
		if put["futureGroup"] != "keep-me" {
			t.Errorf("PUT %d dropped an unmodeled server key: %v", i, put)
		}
	}
}

func TestUnit_AzureDevOpsSettingsResource_ExternalOwnershipGuard(t *testing.T) {
	t.Parallel()

	srv := newMockSettingsServer(t)
	block := providertest.ProviderBlock(srv.server.URL)
	managed := block + "\nresource \"sreagent_azure_devops_settings\" \"test\" {\n  wiki = false\n}\n"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(azure_devops_settings.NewResource, azure_devops_settings.NewDataSource),
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { srv.set("wiki", false) },
				Config:      managed,
				ExpectError: regexp.MustCompile(`terraform import`),
			},
			{PreConfig: func() { srv.set("wiki", true) }, Config: managed},
			{
				PreConfig:   func() { srv.set("sourcePluginInstallation", "contoso/sre-plugin@1.0.0") },
				Config:      block + "\nresource \"sreagent_azure_devops_settings\" \"test\" {}\n",
				ExpectError: regexp.MustCompile(`Externally Managed Azure DevOps Settings[\s\S]*sourcePluginInstallation`),
			},
			{Config: managed, Destroy: true},
		},
	})

	srv.mu.Lock()
	defer srv.mu.Unlock()
	if len(srv.puts) != 1 {
		t.Fatalf("expected no writes after the settings became externally owned, got %d in total", len(srv.puts))
	}
}
