// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package azure_devops_auth_test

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

func TestAcc_AzureDevOpsAuthResource_ManagedIdentityLifecycle(t *testing.T) {
	miIdentity := strings.TrimSpace(os.Getenv("SREAGENT_ACC_ADO_IDENTITY"))
	if miIdentity == "" {
		miIdentity = "system"
	}

	suffix := fmt.Sprintf("%d", time.Now().UTC().UnixNano()%1_000_000_000)
	orgV1 := "tfacc-ado-" + suffix
	orgV2 := "tfacc-ado-v2-" + suffix

	createCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_azure_devops_auth" "test" {
  name      = %q
  auth_type = "ManagedIdentity"
  identity  = %q
}

data "sreagent_azure_devops_auth" "read" {
  name       = sreagent_azure_devops_auth.test.name
  depends_on = [sreagent_azure_devops_auth.test]
}

data "sreagent_azure_devops_auths" "list" {
  depends_on = [sreagent_azure_devops_auth.test]
}
`, orgV1, miIdentity)

	replaceCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_azure_devops_auth" "test" {
  name      = %q
  auth_type = "ManagedIdentity"
  identity  = %q
}
`, orgV2, miIdentity)

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		IsAcceptance:             true,
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		ResourceAddress:          "sreagent_azure_devops_auth.test",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "name", orgV1),
			resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "auth_type", "ManagedIdentity"),
			resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "identity", miIdentity),
			resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "organization_name", orgV1),
			resource.TestCheckNoResourceAttr("sreagent_azure_devops_auth.test", "pat_wo"),
			resource.TestCheckResourceAttr("data.sreagent_azure_devops_auth.read", "name", orgV1),
			resource.TestCheckResourceAttr("data.sreagent_azure_devops_auth.read", "auth_type", "ManagedIdentity"),
			resource.TestCheckResourceAttrSet("data.sreagent_azure_devops_auths.list", "azure_devops_auths.#"),
		},
		ImportStateID:                        orgV1,
		ImportStateVerifyIdentifierAttribute: "name",
		ReplaceConfig:                        replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "name", orgV2),
			resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "auth_type", "ManagedIdentity"),
			resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "identity", miIdentity),
			resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "organization_name", orgV2),
		},
		CheckDestroy: func(_ *terraform.State) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			apiClient, err := newAccClient(ctx)
			if err != nil {
				return err
			}
			for _, org := range []string{orgV1, orgV2} {
				_, err := apiClient.GetAzureDevOpsAuth(ctx, org)
				if err == nil {
					return fmt.Errorf("Azure DevOps auth %q still exists after destroy", org)
				}
				if !client.IsNotFound(err) {
					return err
				}
			}
			return nil
		},
	})
}

// TestAcc_AzureDevOpsAuthResource_PatLifecycle runs live PAT create, rotate, and delete when
// both SREAGENT_ACC_ADO_PAT and SREAGENT_ACC_ADO_ORG are provided (the data plane probes the
// target Azure DevOps organization synchronously during PUT).
func TestAcc_AzureDevOpsAuthResource_PatLifecycle(t *testing.T) {
	pat := strings.TrimSpace(os.Getenv("SREAGENT_ACC_ADO_PAT"))
	org := strings.TrimSpace(os.Getenv("SREAGENT_ACC_ADO_ORG"))
	if pat == "" || org == "" {
		t.Skip("set SREAGENT_ACC_ADO_PAT and SREAGENT_ACC_ADO_ORG to run live Azure DevOps PAT lifecycle test")
	}

	cfgV1 := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_azure_devops_auth" "test" {
  name           = %q
  auth_type      = "Pat"
  pat_wo         = %q
  pat_wo_version = 1
}
`, org, pat)

	cfgV2 := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_azure_devops_auth" "test" {
  name           = %q
  auth_type      = "Pat"
  pat_wo         = %q
  pat_wo_version = 2
}
`, org, pat)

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
			_, err = apiClient.GetAzureDevOpsAuth(ctx, org)
			if err == nil {
				return fmt.Errorf("Azure DevOps auth %q still exists after destroy", org)
			}
			if !client.IsNotFound(err) {
				return err
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: cfgV1,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("sreagent_azure_devops_auth.test", tfjsonpath.New("pat_wo"), knownvalue.Null()),
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "auth_type", "Pat"),
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "pat_wo_version", "1"),
					assertNoSecretInState(pat),
				),
			},
			{
				Config: cfgV2,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("sreagent_azure_devops_auth.test", tfjsonpath.New("pat_wo"), knownvalue.Null()),
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "pat_wo_version", "2"),
					assertNoSecretInState(pat),
				),
			},
		},
	})
}
