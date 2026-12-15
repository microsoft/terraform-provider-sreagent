// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package plugin_installation_test

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/terraform-provider-sreagent/internal/auth"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	providerconfig "github.com/microsoft/terraform-provider-sreagent/internal/provider/config"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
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
	return map[string]func() (tfprotov6.ProviderServer, error){
		"sreagent": providerserver.NewProtocol6WithError(provider.New("acc")()),
	}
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

func TestAcc_PluginInstallationResource_Lifecycle(t *testing.T) {
	suffix := fmt.Sprintf("%d", time.Now().UTC().UnixNano()%1_000_000_000)
	mktName := "tfacc-pi-mp-" + suffix
	pluginV1 := "plugin-authoring"
	pluginV2 := "pr-description"
	installNameV1 := client.PluginInstallationName(mktName, pluginV1)
	installNameV2 := client.PluginInstallationName(mktName, pluginV2)

	createCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_plugin_marketplace" "test" {
  name        = %q
  source_type = "github"
  source_url  = "github/plugin-marketplace-starter"
  description = "Temporary marketplace for plugin installation acceptance test."
}

resource "sreagent_plugin_installation" "test" {
  marketplace_name = sreagent_plugin_marketplace.test.name
  plugin_name      = %q
  auto_update      = false
}
`, mktName, pluginV1)

	updateCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_plugin_marketplace" "test" {
  name        = %q
  source_type = "github"
  source_url  = "github/plugin-marketplace-starter"
  description = "Temporary marketplace for plugin installation acceptance test."
}

resource "sreagent_plugin_installation" "test" {
  marketplace_name = sreagent_plugin_marketplace.test.name
  plugin_name      = %q
  auto_update      = true
}

data "sreagent_plugin_installation" "read" {
  name       = sreagent_plugin_installation.test.name
  depends_on = [sreagent_plugin_installation.test]
}

data "sreagent_plugin_installations" "list" {
  depends_on = [sreagent_plugin_installation.test]
}
`, mktName, pluginV1)

	replaceCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_plugin_marketplace" "test" {
  name        = %q
  source_type = "github"
  source_url  = "github/plugin-marketplace-starter"
  description = "Temporary marketplace for plugin installation acceptance test."
}

resource "sreagent_plugin_installation" "test" {
  marketplace_name = sreagent_plugin_marketplace.test.name
  plugin_name      = %q
  auto_update      = false
}
`, mktName, pluginV2)

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		IsAcceptance:             true,
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		ResourceAddress:          "sreagent_plugin_installation.test",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "name", installNameV1),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "marketplace_name", mktName),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "plugin_name", pluginV1),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "auto_update", "false"),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "source_type", "relative"),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "source_repo", "github/plugin-marketplace-starter"),
			resource.TestCheckResourceAttrSet("sreagent_plugin_installation.test", "source_commit"),
			resource.TestCheckResourceAttrSet("sreagent_plugin_installation.test", "imported_skills.0.skill_name"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "name", installNameV1),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "auto_update", "true"),
			resource.TestCheckResourceAttrSet("sreagent_plugin_installation.test", "source_commit"),
			resource.TestCheckResourceAttr("data.sreagent_plugin_installation.read", "name", installNameV1),
			resource.TestCheckResourceAttr("data.sreagent_plugin_installation.read", "auto_update", "true"),
			resource.TestCheckResourceAttr("data.sreagent_plugin_installation.read", "mcp_connector_status.known_status", "true"),
			resource.TestCheckResourceAttrSet("data.sreagent_plugin_installations.list", "plugin_installations.#"),
		},
		ImportStateID:                        installNameV1,
		ImportStateVerifyIdentifierAttribute: "name",
		ReplaceConfig:                        replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "name", installNameV2),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "marketplace_name", mktName),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "plugin_name", pluginV2),
			resource.TestCheckResourceAttr("sreagent_plugin_installation.test", "auto_update", "false"),
			resource.TestCheckResourceAttrSet("sreagent_plugin_installation.test", "source_commit"),
			resource.TestCheckResourceAttrSet("sreagent_plugin_installation.test", "imported_skills.0.skill_name"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			apiClient, err := newAccClient(ctx)
			if err != nil {
				return err
			}

			for _, name := range []string{installNameV1, installNameV2} {
				_, err := apiClient.GetPluginInstallation(ctx, name)
				if err == nil {
					return fmt.Errorf("plugin installation %q still exists on the SRE Agent after destroy", name)
				}
				if !client.IsNotFound(err) {
					return fmt.Errorf("checking plugin installation %q after destroy: %w", name, err)
				}
			}

			_, err = apiClient.GetPluginMarketplace(ctx, mktName)
			if err == nil {
				return fmt.Errorf("temporary plugin marketplace %q still exists on the SRE Agent after destroy", mktName)
			}
			if !client.IsNotFound(err) {
				return fmt.Errorf("checking temporary plugin marketplace %q after destroy: %w", mktName, err)
			}

			skills, err := apiClient.ListSkills(ctx)
			if err != nil {
				return fmt.Errorf("listing skills after destroy: %w", err)
			}
			for _, sk := range skills {
				if sk.Properties.SourcePluginInstallation == installNameV1 || sk.Properties.SourcePluginInstallation == installNameV2 {
					return fmt.Errorf("imported skill %q from %q still exists after destroy", sk.Name, sk.Properties.SourcePluginInstallation)
				}
			}

			return nil
		},
	})
}
