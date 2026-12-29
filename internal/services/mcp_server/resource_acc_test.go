// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package mcp_server_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/terraform-provider-sreagent/internal/auth"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	providerconfig "github.com/microsoft/terraform-provider-sreagent/internal/provider/config"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/mcp_server"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

func testAccPreCheck(t *testing.T) {
	t.Helper()

	hasEndpoint := strings.TrimSpace(os.Getenv(providerconfig.EnvEndpoint)) != ""
	hasSub := strings.TrimSpace(os.Getenv(providerconfig.EnvSubscriptionID)) != "" ||
		strings.TrimSpace(os.Getenv(providerconfig.EnvArmSubscriptionID)) != ""
	hasRG := strings.TrimSpace(os.Getenv(providerconfig.EnvResourceGroupName)) != ""
	hasAgent := strings.TrimSpace(os.Getenv(providerconfig.EnvAgentName)) != ""

	if !hasEndpoint && (!hasSub || !hasRG || !hasAgent) {
		t.Fatalf("acceptance tests require %s or ARM coordinates (%s/%s, %s, %s)",
			providerconfig.EnvEndpoint,
			providerconfig.EnvSubscriptionID,
			providerconfig.EnvArmSubscriptionID,
			providerconfig.EnvResourceGroupName,
			providerconfig.EnvAgentName,
		)
	}
}

func testAccProviderFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return providertest.AccProviderFactories(mcp_server.NewResource, mcp_server.NewDataSource)
}

func newAccClient(ctx context.Context) (*client.Client, error) {
	resolved, diags := providerconfig.Resolve(providerconfig.ProviderModel{}, os.LookupEnv)
	if diags.HasError() {
		return nil, fmt.Errorf("resolving acceptance test config: %v", diags)
	}

	cred, _, err := auth.NewCredential(resolved.Auth)
	if err != nil {
		return nil, fmt.Errorf("creating Azure credential: %w", err)
	}

	endpoint := resolved.Endpoint
	if endpoint == "" {
		endpoint, err = client.DiscoverAgentEndpoint(ctx, client.ARMDiscoveryOptions{
			SubscriptionID:    resolved.SubscriptionID,
			ResourceGroupName: resolved.ResourceGroupName,
			AgentName:         resolved.AgentName,
			ProviderVersion:   "acc",
			Timeout:           resolved.Timeout,
			Credential:        cred,
		})
		if err != nil {
			return nil, fmt.Errorf("discovering SRE Agent endpoint: %w", err)
		}
	}

	return client.New(client.Options{
		Endpoint:        endpoint,
		TokenScope:      resolved.TokenScope,
		ProviderVersion: "acc",
		Timeout:         resolved.Timeout,
		Credential:      cred,
	})
}

func TestAcc_MCPServerResource_Lifecycle(t *testing.T) {
	suffix := fmt.Sprintf("%d", time.Now().UTC().UnixNano()%1_000_000_000)
	nameV1 := "tfacc-mcp-" + suffix
	nameV2 := "tfacc-mcp-v2-" + suffix

	createCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_mcp_server" "test" {
  name     = %q
  endpoint = "https://learn.microsoft.com/api/mcp"
}
`, nameV1)

	updateCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_mcp_server" "test" {
  name                        = %q
  endpoint                    = "https://learn.microsoft.com/api/mcp"
  auth_type                   = "CustomHeaders"
  headers_wo                  = { "X-Tfacc" = "value" }
  credentials_wo_version      = 1
  require_approval_tools      = ["microsoft_docs_fetch"]
  tools_visible_to_meta_agent = ["microsoft_docs_search"]
}

data "sreagent_mcp_server" "read" {
  name       = sreagent_mcp_server.test.name
  depends_on = [sreagent_mcp_server.test]
}
`, nameV1)

	replaceCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_mcp_server" "test" {
  name                   = %q
  transport              = "stdio"
  command                = "npx"
  args                   = ["-y", "@modelcontextprotocol/server-memory"]
  env                    = { TFACC_PLAIN = "1" }
  env_wo                 = { TFACC_SECRET = "2" }
  credentials_wo_version = 1
}
`, nameV2)

	const address = "sreagent_mcp_server.test"
	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		IsAcceptance:             true,
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		ResourceAddress:          address,
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(address, "name", nameV1),
			resource.TestCheckResourceAttr(address, "transport", "http"),
			resource.TestCheckResourceAttr(address, "auth_type", "None"),
			resource.TestCheckResourceAttr(address, "header_names.#", "0"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckTypeSetElemAttr(address, "header_names.*", "X-Tfacc"),
			resource.TestCheckResourceAttr("data.sreagent_mcp_server.read", "auth_type", "CustomHeaders"),
			resource.TestCheckTypeSetElemAttr("data.sreagent_mcp_server.read", "header_names.*", "X-Tfacc"),
			resource.TestCheckTypeSetElemAttr("data.sreagent_mcp_server.read", "require_approval_tools.*", "microsoft_docs_fetch"),
			resource.TestCheckTypeSetElemAttr("data.sreagent_mcp_server.read", "tools_visible_to_meta_agent.*", "microsoft_docs_search"),
		},
		ImportStateID:                        nameV1,
		ImportStateVerifyIdentifierAttribute: "name",
		ImportStateVerifyIgnore:              []string{"endpoint", "credentials_wo_version"},
		ReplaceConfig:                        replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(address, "name", nameV2),
			resource.TestCheckResourceAttr(address, "transport", "stdio"),
			resource.TestCheckResourceAttr(address, "env.%", "1"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			apiClient, err := newAccClient(ctx)
			if err != nil {
				return err
			}

			for _, name := range []string{nameV1, nameV2} {
				_, err := apiClient.GetMCPServer(ctx, name)
				if err == nil {
					return fmt.Errorf("MCP server %q still exists on the SRE Agent after destroy", name)
				}
				if !client.IsNotFound(err) {
					return fmt.Errorf("checking MCP server %q after destroy: %w", name, err)
				}
			}
			return nil
		},
	})
}
