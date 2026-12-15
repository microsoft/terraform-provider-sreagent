// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package plugin_marketplace_test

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
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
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

func TestAcc_PluginMarketplaceResource_Lifecycle(t *testing.T) {
	suffix := fmt.Sprintf("%d", time.Now().UTC().UnixNano()%1_000_000_000)
	nameV1 := "tfacc-mp-" + suffix
	nameV2 := "tfacc-mp-v2-" + suffix

	createCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_plugin_marketplace" "test" {
  name        = %q
  source_type = "github"
  source_url  = "github/plugin-marketplace-starter"
  description = "Terraform acceptance test plugin marketplace."

  owner = {
    name  = "Contoso SRE"
    email = "sre@contoso.example"
  }
}
`, nameV1)

	updateCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_plugin_marketplace" "test" {
  name        = %q
  source_type = "git-url"
  source_url  = "https://github.com/microsoft/skills"
}

data "sreagent_plugin_marketplace" "read" {
  name       = sreagent_plugin_marketplace.test.name
  depends_on = [sreagent_plugin_marketplace.test]
}

data "sreagent_plugin_marketplaces" "list" {
  depends_on = [sreagent_plugin_marketplace.test]
}
`, nameV1)

	replaceCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_plugin_marketplace" "test" {
  name        = %q
  source_type = "github"
  source_url  = "github/plugin-marketplace-starter"
  description = "Replaced Terraform acceptance test plugin marketplace."

  owner = {
    name = "Contoso Platform"
  }
}
`, nameV2)

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		IsAcceptance:             true,
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		ResourceAddress:          "sreagent_plugin_marketplace.test",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "name", nameV1),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "source_type", "github"),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "source_url", "github/plugin-marketplace-starter"),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "description", "Terraform acceptance test plugin marketplace."),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "owner.name", "Contoso SRE"),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "owner.email", "sre@contoso.example"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "name", nameV1),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "source_type", "git-url"),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "source_url", "https://github.com/microsoft/skills"),
			resource.TestCheckNoResourceAttr("sreagent_plugin_marketplace.test", "description"),
			resource.TestCheckNoResourceAttr("sreagent_plugin_marketplace.test", "owner.name"),
			resource.TestCheckNoResourceAttr("sreagent_plugin_marketplace.test", "owner.email"),
			resource.TestCheckResourceAttr("data.sreagent_plugin_marketplace.read", "name", nameV1),
			resource.TestCheckResourceAttr("data.sreagent_plugin_marketplace.read", "source_type", "git-url"),
			resource.TestCheckResourceAttr("data.sreagent_plugin_marketplace.read", "source_url", "https://github.com/microsoft/skills"),
			resource.TestCheckResourceAttrSet("data.sreagent_plugin_marketplace.read", "clone_status"),
			resource.TestCheckResourceAttrSet("data.sreagent_plugin_marketplace.read", "clone_operation_id"),
		},
		ImportStateID:                        nameV1,
		ImportStateVerifyIdentifierAttribute: "name",
		ReplaceConfig:                        replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "name", nameV2),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "source_type", "github"),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "source_url", "github/plugin-marketplace-starter"),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "description", "Replaced Terraform acceptance test plugin marketplace."),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "owner.name", "Contoso Platform"),
			resource.TestCheckNoResourceAttr("sreagent_plugin_marketplace.test", "owner.email"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			apiClient, err := newAccClient(ctx)
			if err != nil {
				return err
			}

			for _, name := range []string{nameV1, nameV2} {
				_, err := apiClient.GetPluginMarketplace(ctx, name)
				if err == nil {
					return fmt.Errorf("plugin marketplace %q still exists on the SRE Agent after destroy", name)
				}
				if !client.IsNotFound(err) {
					return fmt.Errorf("checking plugin marketplace %q after destroy: %w", name, err)
				}
			}
			return nil
		},
	})
}

func TestAcc_PluginMarketplaceResource_HostDefaultCredentials(t *testing.T) {
	suffix := fmt.Sprintf("%d", time.Now().UTC().UnixNano()%1_000_000_000)
	name := "tfacc-mp-cred-" + suffix

	cfgHostDefault := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_plugin_marketplace" "test" {
  name        = %q
  source_type = "github"
  source_url  = "github/plugin-marketplace-starter"
  description = "Acceptance test with explicit host-default credentials."

  credentials = {
    auth_method = "host-default"
  }
}

data "sreagent_plugin_marketplace" "read" {
  name       = sreagent_plugin_marketplace.test.name
  depends_on = [sreagent_plugin_marketplace.test]
}
`, name)

	cfgCleared := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_plugin_marketplace" "test" {
  name        = %q
  source_type = "github"
  source_url  = "github/plugin-marketplace-starter"
  description = "Acceptance test with credentials block omitted."
}
`, name)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		CheckDestroy: func(_ *terraform.State) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			apiClient, err := newAccClient(ctx)
			if err != nil {
				return err
			}
			_, err = apiClient.GetPluginMarketplace(ctx, name)
			if err == nil {
				return fmt.Errorf("plugin marketplace %q still exists after destroy", name)
			}
			if !client.IsNotFound(err) {
				return err
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: cfgHostDefault,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("sreagent_plugin_marketplace.test", tfjsonpath.New("credentials").AtMapKey("pat_wo"), knownvalue.Null()),
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "credentials.auth_method", "host-default"),
					resource.TestCheckResourceAttr("data.sreagent_plugin_marketplace.read", "credentials.auth_method", "host-default"),
				),
			},
			contract.EmptyPlanStep(cfgHostDefault),
			{
				Config: cfgCleared,
				Check:  resource.TestCheckNoResourceAttr("sreagent_plugin_marketplace.test", "credentials.auth_method"),
			},
			contract.EmptyPlanStep(cfgCleared),
		},
	})
}
