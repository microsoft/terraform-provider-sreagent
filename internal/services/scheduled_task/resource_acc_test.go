// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package scheduled_task_test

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
	"github.com/microsoft/terraform-provider-sreagent/internal/services/scheduled_task"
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
	return providertest.AccProviderFactories(scheduled_task.NewResource, scheduled_task.NewDataSource)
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

func TestAcc_ScheduledTaskResource_CronChange(t *testing.T) {
	name := fmt.Sprintf("tfacc-cron-%d", time.Now().UnixNano())
	config := func(cron string) string {
		return fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_scheduled_task" "test" {
  name            = %q
  cron_expression = %q
  agent_prompt    = "Check system health."
  enabled         = false
}
`, name, cron)
	}
	const addr = "sreagent_scheduled_task.test"
	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		IsAcceptance:             true,
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		ResourceAddress:          addr,
		CreateConfig:             config("0 6 * * *"),
		CreateChecks:             []resource.TestCheckFunc{resource.TestCheckResourceAttrSet(addr, "start_time")},
		UpdateConfig:             config("0 7 * * *"),
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(addr, "cron_expression", "0 7 * * *"),
			resource.TestCheckResourceAttr(addr, "status", "Paused"),
			resource.TestCheckResourceAttrSet(addr, "start_time"),
		},
		ImportStateID:                        name,
		ImportStateVerifyIdentifierAttribute: "name",
		CheckDestroy: func(_ *terraform.State) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			api, err := newAccClient(ctx)
			if err != nil {
				return err
			}
			_, err = api.GetScheduledTask(ctx, name)
			if client.IsNotFound(err) {
				return nil
			}
			return fmt.Errorf("expected scheduled task %q to be absent after destroy, got %v", name, err)
		},
	})
}

func TestAcc_ScheduledTaskResource_Lifecycle(t *testing.T) {
	suffix := fmt.Sprintf("%d", time.Now().UTC().UnixNano()%1_000_000_000)
	nameV1 := "tfacc-task-" + suffix
	nameV2 := "tfacc-task-v2-" + suffix

	// Keep the test task paused on Create and bounded to a far-future window when Active
	// so it never triggers live background executions during acceptance testing.
	createCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_scheduled_task" "test" {
  name                 = %q
  cron_expression      = "0 0 1 1 *"
  agent_prompt         = "Terraform acceptance test scheduled task prompt."
  description          = "Terraform acceptance test scheduled task."
  enabled              = false
  end_time             = "2099-06-01T00:00:00Z"
  max_executions       = 5
  thread_id            = "11111111-2222-3333-4444-555555555555"
  notification_channel = "ops-digest"
  model_tier           = "GeneralPurpose"
}
`, nameV1)

	updateCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_scheduled_task" "test" {
  name            = %q
  cron_expression = "0 9 * * 1-5"
  agent_prompt    = "Updated Terraform acceptance test scheduled task prompt."
  enabled         = true
  agent_mode      = "review"
  start_time      = "2099-01-01T00:00:00Z"
  end_time        = "2099-12-31T23:59:59Z"
  max_executions  = 10
}

data "sreagent_scheduled_task" "read" {
  name       = sreagent_scheduled_task.test.name
  depends_on = [sreagent_scheduled_task.test]
}
`, nameV1)

	replaceCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_scheduled_task" "test" {
  name            = %q
  cron_expression = "0 0 1 1 *"
  agent_prompt    = "Replaced Terraform acceptance test scheduled task prompt."
  description     = "Replaced Terraform acceptance test scheduled task."
  enabled         = false
  agent_mode      = "review"
}
`, nameV2)

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		IsAcceptance:             true,
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		ResourceAddress:          "sreagent_scheduled_task.test",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "name", nameV1),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "cron_expression", "0 0 1 1 *"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "enabled", "false"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "status", "Paused"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "agent_mode", "autonomous"),
			resource.TestCheckResourceAttrSet("sreagent_scheduled_task.test", "start_time"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "end_time", "2099-06-01T00:00:00Z"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "max_executions", "5"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "thread_id", "11111111-2222-3333-4444-555555555555"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "notification_channel", "ops-digest"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "model_tier", "GeneralPurpose"),
			resource.TestCheckResourceAttrSet("sreagent_scheduled_task.test", "created_by"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "name", nameV1),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "cron_expression", "0 9 * * 1-5"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "enabled", "true"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "status", "Active"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "agent_mode", "review"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "start_time", "2099-01-01T00:00:00Z"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "end_time", "2099-12-31T23:59:59Z"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "max_executions", "10"),
			resource.TestCheckNoResourceAttr("sreagent_scheduled_task.test", "thread_id"),
			resource.TestCheckNoResourceAttr("data.sreagent_scheduled_task.read", "thread_id"),
			resource.TestCheckNoResourceAttr("sreagent_scheduled_task.test", "description"),
			resource.TestCheckNoResourceAttr("sreagent_scheduled_task.test", "notification_channel"),
			resource.TestCheckNoResourceAttr("sreagent_scheduled_task.test", "model_tier"),
			resource.TestCheckResourceAttr("data.sreagent_scheduled_task.read", "name", nameV1),
			resource.TestCheckResourceAttr("data.sreagent_scheduled_task.read", "status", "Active"),
			resource.TestCheckResourceAttr("data.sreagent_scheduled_task.read", "agent_mode", "review"),
		},
		ImportStateID:                        nameV1,
		ImportStateVerifyIdentifierAttribute: "name",
		ReplaceConfig:                        replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "name", nameV2),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "enabled", "false"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "status", "Paused"),
			resource.TestCheckResourceAttr("sreagent_scheduled_task.test", "agent_mode", "review"),
			resource.TestCheckNoResourceAttr("sreagent_scheduled_task.test", "end_time"),
			resource.TestCheckNoResourceAttr("sreagent_scheduled_task.test", "max_executions"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			apiClient, err := newAccClient(ctx)
			if err != nil {
				return err
			}

			for _, name := range []string{nameV1, nameV2} {
				_, err := apiClient.GetScheduledTask(ctx, name)
				if err == nil {
					return fmt.Errorf("scheduled task %q still exists on the SRE Agent after destroy", name)
				}
				if !client.IsNotFound(err) {
					return fmt.Errorf("checking scheduled task %q after destroy: %w", name, err)
				}
			}
			return nil
		},
	})
}
