// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package azure_devops_settings_test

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
	"github.com/microsoft/terraform-provider-sreagent/internal/services/azure_devops_settings"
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
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	apiClient, err := newAccClient(ctx)
	if err != nil {
		t.Fatal(err)
	}
	settings, err := apiClient.GetAzureDevOpsSettings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if *settings != client.DefaultAzureDevOpsSettings() {
		t.Fatal("refusing to change customized or externally managed Azure DevOps settings")
	}
}

func testAccProviderFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return providertest.AccProviderFactories(azure_devops_settings.NewResource, azure_devops_settings.NewDataSource)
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

// The settings are agent-wide, so this test must not run in parallel with another test that changes them.
func TestAcc_AzureDevOpsSettingsResource_Lifecycle(t *testing.T) {
	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		IsAcceptance:             true,
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		ResourceAddress:          addr,
		CreateConfig: `
provider "sreagent" {}

resource "sreagent_azure_devops_settings" "test" {
  test_plans = false
}
`,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(addr, "test_plans", "false"),
			resource.TestCheckResourceAttr(addr, "work_items", "true"),
		},
		UpdateConfig: `
provider "sreagent" {}

resource "sreagent_azure_devops_settings" "test" {
  wiki = false
}

data "sreagent_azure_devops_settings" "read" {
  depends_on = [sreagent_azure_devops_settings.test]
}
`,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("data.sreagent_azure_devops_settings.read", "test_plans", "true"),
			resource.TestCheckResourceAttr("data.sreagent_azure_devops_settings.read", "wiki", "false"),
		},
		ImportStateID:                        "default",
		ImportStateVerifyIdentifierAttribute: "id",
		CheckDestroy: func(_ *terraform.State) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			apiClient, err := newAccClient(ctx)
			if err != nil {
				return err
			}
			settings, err := apiClient.GetAzureDevOpsSettings(ctx)
			if err != nil {
				return fmt.Errorf("reading Azure DevOps settings after destroy: %w", err)
			}
			if *settings != client.DefaultAzureDevOpsSettings() {
				return fmt.Errorf("Azure DevOps settings were not reset on destroy: %+v", *settings)
			}
			return nil
		},
	})
}
