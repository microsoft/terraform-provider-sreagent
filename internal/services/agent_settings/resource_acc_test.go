// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package agent_settings_test

import (
	"bytes"
	"context"
	"encoding/json"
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
	"github.com/microsoft/terraform-provider-sreagent/internal/services/agent_settings"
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
	return providertest.AccProviderFactories(agent_settings.NewResource, agent_settings.NewDataSource)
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

func TestAcc_AgentSettingsResource_Lifecycle(t *testing.T) {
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

	// Destroy only removes state, so restore the original settings after the test.
	originalRaw, err := apiClient.GetAgentSettingsRaw(setupCtx)
	if err != nil {
		t.Fatalf("snapshotting original globalSettings/default before test: %v", err)
	}
	var originalEnv client.AgentSettingsEnvelope
	if err := json.Unmarshal(originalRaw, &originalEnv); err != nil {
		t.Fatalf("decoding original globalSettings/default snapshot: %v", err)
	}

	t.Cleanup(func() {
		restoreCtx, restoreCancel := context.WithTimeout(context.Background(), 60*time.Second)
		defer restoreCancel()

		if err := apiClient.PutAgentSettingsRaw(restoreCtx, originalRaw); err != nil {
			t.Errorf("failed to restore original globalSettings/default: %v", err)
			return
		}
		afterRaw, err := apiClient.GetAgentSettingsRaw(restoreCtx)
		if err != nil {
			t.Errorf("failed to verify restored globalSettings/default: %v", err)
			return
		}
		if !bytes.Equal(originalRaw, afterRaw) {
			t.Error("restored globalSettings/default differs from the original settings")
		}
	})

	// Exercise both a stored override and an enabled tool omitted from the API response.
	const managedTool = "MitigateIncident"
	var unmanagedTool string
	for _, entry := range originalEnv.Properties.ToolStatuses {
		if !strings.EqualFold(entry.Name, managedTool) && !strings.EqualFold(entry.Name, "RunAzCliReadCommands") {
			unmanagedTool = entry.Name
			break
		}
	}

	var managedSkill string
	if len(originalEnv.Properties.SkillStatuses) > 0 {
		managedSkill = originalEnv.Properties.SkillStatuses[0].Name
	}

	createSkillBlock := "\n"
	updateSkillBlock := "\n"
	if managedSkill != "" {
		createSkillBlock = fmt.Sprintf("\n  skill_statuses = {\n    %q = false\n  }\n", managedSkill)
		updateSkillBlock = fmt.Sprintf("\n  skill_statuses = {\n    %q = true\n  }\n", managedSkill)
	}

	createCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_agent_settings" "default" {
  custom_instructions = "tfacc: cite runbook sections and summarize findings."

  tool_permissions = {
    allow = ["RunAzCliReadCommands"]
    deny  = ["RunAzCliWriteCommands"]
  }

  tool_statuses = {
    %q = false
  }%s}
`, managedTool, createSkillBlock)

	approvalNoMinutesCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_agent_settings" "default" {
  custom_instructions = "tfacc: cite runbook sections and summarize findings."

  tool_permissions = {
    allow = ["RunAzCliReadCommands"]
    deny  = ["RunAzCliWriteCommands"]
  }

  approval_expiration = {
    enabled = true
  }

  tool_statuses = {
    %q = false
  }%s}
`, managedTool, createSkillBlock)

	updateCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_agent_settings" "default" {
  custom_instructions = "tfacc: updated agent instructions."

  tool_permissions = {
    allow = ["RunAzCliReadCommands", "SearchIncidents"]
    ask   = ["MitigateIncident"]
    deny  = ["RunAzCliWriteCommands"]
  }

  approval_expiration = {
    enabled               = true
    expiration_in_minutes = 30
  }

  tool_statuses = {
    %q = true
    RunAzCliReadCommands = true
  }%s}

data "sreagent_agent_settings" "current" {
  depends_on = [sreagent_agent_settings.default]
}
`, managedTool, updateSkillBlock)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		CheckDestroy: func(_ *terraform.State) error {
			// Singleton destroy is state-only; confirm the live settings are still readable
			// and still reflect the last applied state before t.Cleanup restores originalRaw.
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			env, err := apiClient.GetAgentSettings(ctx)
			if err != nil {
				return fmt.Errorf("reading globalSettings/default after state-only destroy: %w", err)
			}
			if env.Properties.CustomInstructions != "tfacc: updated agent instructions." {
				return fmt.Errorf("custom instructions changed after state-only destroy")
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: createCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_agent_settings.default", "id", "default"),
					resource.TestCheckResourceAttr("sreagent_agent_settings.default", "custom_instructions", "tfacc: cite runbook sections and summarize findings."),
					resource.TestCheckResourceAttr("sreagent_agent_settings.default", "tool_permissions.allow.#", "1"),
					resource.TestCheckTypeSetElemAttr("sreagent_agent_settings.default", "tool_permissions.allow.*", "RunAzCliReadCommands"),
					resource.TestCheckResourceAttr("sreagent_agent_settings.default", "tool_permissions.deny.#", "1"),
					resource.TestCheckTypeSetElemAttr("sreagent_agent_settings.default", "tool_permissions.deny.*", "RunAzCliWriteCommands"),
					resource.TestCheckResourceAttr("sreagent_agent_settings.default", "tool_statuses.%", "1"),
					resource.TestCheckResourceAttr("sreagent_agent_settings.default", "tool_statuses."+managedTool, "false"),
					func(_ *terraform.State) error {
						if unmanagedTool == "" {
							return nil
						}
						ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
						defer cancel()
						live, err := apiClient.GetAgentSettings(ctx)
						if err != nil {
							return err
						}
						for _, entry := range live.Properties.ToolStatuses {
							if entry.Name == unmanagedTool {
								return nil
							}
						}
						return fmt.Errorf("server-seeded tool status %q was dropped during PUT", unmanagedTool)
					},
				),
			},
			contract.ExpectActionStep(approvalNoMinutesCfg, "sreagent_agent_settings.default", plancheck.ResourceActionUpdate,
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "approval_expiration.enabled", "true"),
				resource.TestCheckNoResourceAttr("sreagent_agent_settings.default", "approval_expiration.expiration_in_minutes"),
			),
			contract.ExpectActionStep(updateCfg, "sreagent_agent_settings.default", plancheck.ResourceActionUpdate,
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "custom_instructions", "tfacc: updated agent instructions."),
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "tool_permissions.allow.#", "2"),
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "tool_permissions.ask.#", "1"),
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "tool_permissions.deny.#", "1"),
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "approval_expiration.enabled", "true"),
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "approval_expiration.expiration_in_minutes", "30"),
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "tool_statuses."+managedTool, "true"),
				resource.TestCheckResourceAttr("sreagent_agent_settings.default", "tool_statuses.RunAzCliReadCommands", "true"),
				resource.TestCheckNoResourceAttr("data.sreagent_agent_settings.current", "tool_statuses.RunAzCliReadCommands"),
				resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "id", "default"),
				resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "custom_instructions", "tfacc: updated agent instructions."),
				resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "approval_expiration.enabled", "true"),
				resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "approval_expiration.expiration_in_minutes", "30"),
				resource.TestCheckResourceAttr("data.sreagent_agent_settings.current", "tool_statuses."+managedTool, "true"),
			),
			{
				ResourceName:            "sreagent_agent_settings.default",
				ImportState:             true,
				ImportStateId:           "default",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"tool_statuses", "skill_statuses"},
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 {
						return fmt.Errorf("expected 1 imported state, got %d", len(states))
					}
					if got := states[0].Attributes["tool_statuses."+managedTool]; got != "true" {
						return fmt.Errorf("expected imported tool_statuses.%s = true, got %q", managedTool, got)
					}
					return nil
				},
			},
		},
	})
}
