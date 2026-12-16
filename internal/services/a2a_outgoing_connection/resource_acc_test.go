// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package a2a_outgoing_connection_test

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
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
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

func TestAcc_A2AOutgoingConnectionResource_Lifecycle(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}

	testAccPreCheck(t)

	setupCtx, setupCancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer setupCancel()

	apiClient, err := newAccClient(setupCtx)
	if err != nil {
		t.Fatalf("initializing acceptance client: %v", err)
	}

	if _, err := apiClient.ListA2AOutgoingConnections(setupCtx); err != nil {
		if client.IsNotFound(err) {
			t.Skipf("A2A outgoing connections route returned HTTP 404 (A2A disabled on target agent): %v", err)
		}
		t.Fatalf("probing A2A outgoing connections route: %v", err)
	}

	name := fmt.Sprintf("tfacc-a2a-%d", time.Now().UnixNano()%1000000)
	cardURL := fmt.Sprintf("https://%s.swedencentral.azuresre.ai/.well-known/agent-card.json", name)

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = apiClient.DeleteA2AOutgoingConnection(ctx, name)
	})

	createCfg := fmt.Sprintf(`
provider "sreagent" {
  preview = true
}

resource "sreagent_a2a_outgoing_connection" "test" {
  name           = %q
  description    = "tfacc outgoing peer"
  agent_card_url = %q
  enabled        = true
}
`, name, cardURL)

	updateCfg := fmt.Sprintf(`
provider "sreagent" {
  preview = true
}

resource "sreagent_a2a_outgoing_connection" "test" {
  name           = %q
  description    = "tfacc outgoing peer updated"
  agent_card_url = %q
  enabled        = false
}

data "sreagent_a2a_outgoing_connection" "single" {
  name = sreagent_a2a_outgoing_connection.test.name
}

data "sreagent_a2a_outgoing_connections" "all" {
  depends_on = [sreagent_a2a_outgoing_connection.test]
}
`, name, cardURL)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		CheckDestroy: func(_ *terraform.State) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			_, err := apiClient.GetA2AOutgoingConnection(ctx, name)
			if client.IsNotFound(err) {
				return nil
			}
			return fmt.Errorf("expected A2A outgoing connection %q to be deleted, got err=%v", name, err)
		},
		Steps: []resource.TestStep{
			{
				Config: createCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_a2a_outgoing_connection.test", "name", name),
					resource.TestCheckResourceAttr("sreagent_a2a_outgoing_connection.test", "enabled", "true"),
				),
			},
			contract.EmptyPlanStep(createCfg),
			contract.ExpectActionStep(updateCfg, "sreagent_a2a_outgoing_connection.test", plancheck.ResourceActionUpdate,
				resource.TestCheckResourceAttr("sreagent_a2a_outgoing_connection.test", "enabled", "false"),
				resource.TestCheckResourceAttr("data.sreagent_a2a_outgoing_connection.single", "name", name),
			),
			contract.EmptyPlanStep(updateCfg),
			{
				ResourceName:                         "sreagent_a2a_outgoing_connection.test",
				ImportState:                          true,
				ImportStateId:                        name,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "name",
			},
		},
	})
}
