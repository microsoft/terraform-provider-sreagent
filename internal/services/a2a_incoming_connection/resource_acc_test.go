// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package a2a_incoming_connection_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/terraform-provider-sreagent/internal/auth"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	providerconfig "github.com/microsoft/terraform-provider-sreagent/internal/provider/config"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/a2a_incoming_connection"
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
	return providertest.AccProviderFactories(a2a_incoming_connection.NewResource, a2a_incoming_connection.NewDataSource)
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

func TestAcc_A2AIncomingConnectionResource_Lifecycle(t *testing.T) {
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

	if _, err := apiClient.ListA2AIncomingConnections(setupCtx); err != nil {
		var routeErr *client.RouteUnavailableError
		if errors.As(err, &routeErr) && routeErr.EmptyBody {
			t.Skipf("the target agent does not serve the A2A incoming connections route: %v", err)
		}
		t.Fatalf("probing A2A incoming connections route: %v", err)
	}

	tenantID := strings.ToLower(strings.TrimSpace(os.Getenv(providerconfig.EnvTenantID)))
	if tenantID == "" {
		tenantID = strings.ToLower(strings.TrimSpace(os.Getenv(providerconfig.EnvArmTenantID)))
	}
	if tenantID == "" {
		t.Skipf("set %s or %s to the agent's tenant ID", providerconfig.EnvTenantID, providerconfig.EnvArmTenantID)
	}
	objectID := fmt.Sprintf("22222222-2222-2222-2222-%012x", time.Now().UnixNano()&0xffffffffffff)
	callerKey := client.A2ACallerKey(tenantID, objectID)

	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		_ = apiClient.DeleteA2AIncomingConnection(ctx, callerKey)
	})

	createCfg := fmt.Sprintf(`
provider "sreagent" {
  preview = true
}

resource "sreagent_a2a_incoming_connection" "test" {
  tenant_id           = %q
  object_id           = %q
  caller_display_name = "tfacc-incoming"
  enabled             = true
}
`, tenantID, objectID)

	updateCfg := fmt.Sprintf(`
provider "sreagent" {
  preview = true
}

resource "sreagent_a2a_incoming_connection" "test" {
  tenant_id           = %q
  object_id           = %q
  caller_display_name = "tfacc-incoming-updated"
  enabled             = false
}

data "sreagent_a2a_incoming_connection" "single" {
  name = sreagent_a2a_incoming_connection.test.name
}
`, tenantID, objectID)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		CheckDestroy: func(_ *terraform.State) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			_, err := apiClient.GetA2AIncomingConnection(ctx, callerKey)
			if client.IsNotFound(err) {
				return nil
			}
			return fmt.Errorf("expected A2A incoming connection %q to be deleted, got err=%v", callerKey, err)
		},
		Steps: []resource.TestStep{
			{
				Config: createCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_a2a_incoming_connection.test", "name", callerKey),
					resource.TestCheckResourceAttr("sreagent_a2a_incoming_connection.test", "handler", "meta_agent"),
					resource.TestCheckResourceAttr("sreagent_a2a_incoming_connection.test", "enabled", "true"),
				),
			},
			contract.ExpectActionStep(updateCfg, "sreagent_a2a_incoming_connection.test", plancheck.ResourceActionUpdate,
				resource.TestCheckResourceAttr("sreagent_a2a_incoming_connection.test", "enabled", "false"),
				resource.TestCheckResourceAttr("data.sreagent_a2a_incoming_connection.single", "name", callerKey),
			),
			{
				ResourceName:                         "sreagent_a2a_incoming_connection.test",
				ImportState:                          true,
				ImportStateId:                        callerKey,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "name",
			},
		},
	})
}
