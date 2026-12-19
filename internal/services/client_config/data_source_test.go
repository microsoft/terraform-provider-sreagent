// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client_config_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/microsoft/terraform-provider-sreagent/internal/auth"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/client_config"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

func TestUnit_ClientConfigDataSource_DirectEndpoint(t *testing.T) {
	t.Parallel()

	cfg := `
provider "sreagent" {
  endpoint  = "https://my-agent.eastus2.azuresre.ai"
  tenant_id = "11111111-1111-1111-1111-111111111111"
  preview   = true
}

data "sreagent_client_config" "current" {}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(client_config.NewDataSource),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.sreagent_client_config.current", "endpoint", "https://my-agent.eastus2.azuresre.ai"),
					resource.TestCheckNoResourceAttr("data.sreagent_client_config.current", "agent_resource_id"),
					resource.TestCheckNoResourceAttr("data.sreagent_client_config.current", "subscription_id"),
					resource.TestCheckNoResourceAttr("data.sreagent_client_config.current", "resource_group_name"),
					resource.TestCheckNoResourceAttr("data.sreagent_client_config.current", "agent_name"),
					resource.TestCheckResourceAttr("data.sreagent_client_config.current", "tenant_id", "11111111-1111-1111-1111-111111111111"),
					resource.TestCheckResourceAttr("data.sreagent_client_config.current", "token_scope", auth.DefaultDataPlaneScope),
					resource.TestCheckResourceAttr("data.sreagent_client_config.current", "preview", "true"),
				),
			},
		},
	})
}

func TestUnit_ClientConfigDataSource_ARMDiscovery(t *testing.T) {
	t.Parallel()

	armSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"properties":{"agentEndpoint":"https://discovered.swedencentral.azuresre.ai"}}`))
	}))
	t.Cleanup(armSrv.Close)

	agentID := "/subscriptions/00000000-0000-0000-0000-000000000001/resourceGroups/ops-rg/providers/Microsoft.App/agents/my-agent"
	cfg := fmt.Sprintf(`
provider "sreagent" {
  agent_resource_id = %q
}

data "sreagent_client_config" "current" {}
`, agentID)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactoriesWithARMEndpoint(armSrv.URL, client_config.NewDataSource),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.sreagent_client_config.current", "endpoint", "https://discovered.swedencentral.azuresre.ai"),
					resource.TestCheckResourceAttr("data.sreagent_client_config.current", "agent_resource_id", agentID),
					resource.TestCheckResourceAttr("data.sreagent_client_config.current", "subscription_id", "00000000-0000-0000-0000-000000000001"),
					resource.TestCheckResourceAttr("data.sreagent_client_config.current", "resource_group_name", "ops-rg"),
					resource.TestCheckResourceAttr("data.sreagent_client_config.current", "agent_name", "my-agent"),
					resource.TestCheckResourceAttr("data.sreagent_client_config.current", "token_scope", auth.DefaultDataPlaneScope),
					resource.TestCheckResourceAttr("data.sreagent_client_config.current", "preview", "false"),
				),
			},
		},
	})
}
