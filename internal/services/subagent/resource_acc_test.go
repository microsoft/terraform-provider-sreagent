// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package subagent_test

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

func TestAcc_SubagentResource_Lifecycle(t *testing.T) {
	suffix := fmt.Sprintf("%d", time.Now().UTC().UnixNano()%1_000_000_000)
	promptName := "tfacc-prompt-" + suffix
	nameV1 := "tfacc-subagent-" + suffix
	nameV2 := "tfacc-subagent-v2-" + suffix

	createCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_common_prompt" "test" {
  name   = %q
  prompt = "Always include the affected Azure resource ID and timestamp in findings."
}

resource "sreagent_subagent" "test" {
  name                = %q
  instructions        = "You are a Terraform acceptance test subagent. Inspect Azure resource health with read-only tools and summarize evidence clearly."
  handoff_description = "Use for Terraform acceptance test read-only resource health checks."
  tools               = ["RunAzCliReadCommands"]
  common_prompts      = [sreagent_common_prompt.test.name]
  connectors          = ["tfacc-connector-a"]

  hooks = {
    pre_tool_use = [
      {
        type      = "command"
        matcher   = "RunAzCli.*"
        fail_mode = "block"
        script    = "#!/usr/bin/env python3\nprint('ok')"
      },
    ]
    stop = [
      {
        type           = "prompt"
        prompt         = "Verify that every finding cites a tool output."
        fail_mode      = "Allow"
        max_rejections = 2
      },
    ]
  }
}
`, promptName, nameV1)

	updateCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_common_prompt" "test" {
  name   = %q
  prompt = "Always include the affected Azure resource ID and timestamp in findings."
}

resource "sreagent_subagent" "test" {
  name                      = %q
  instructions              = "You are an updated Terraform acceptance test subagent. Inspect Azure resource health and files with read-only tools and summarize evidence clearly."
  handoff_description       = "Use for updated Terraform acceptance test read-only checks."
  tools                     = ["RunAzCliReadCommands", "ReadFile"]
  common_prompts            = [sreagent_common_prompt.test.name]
  connectors                = ["tfacc-connector-a", "tfacc-connector-b"]
  allow_parallel_tool_calls = false
  enable_skills             = false

  hooks = {
    start = [
      {
        type      = "prompt"
        prompt    = "Review active context before inspecting resources."
        fail_mode = "Allow"
        sources   = ["Incident", "Portal"]
      },
    ]
    pre_tool_use = [
      {
        type      = "command"
        matcher   = "RunAzCli.*"
        fail_mode = "block"
        command   = "echo pre-first"
        timeout   = 15
      },
      {
        type      = "command"
        matcher   = "ReadFile"
        fail_mode = "Allow"
        script    = "#!/bin/bash\nexit 0"
      },
    ]
    post_tool_use = [
      {
        type      = "command"
        matcher   = "*"
        fail_mode = "Allow"
        command   = "echo post-check"
        timeout   = 20
      },
    ]
    stop = [
      {
        type           = "prompt"
        prompt         = "Verify that every finding cites an Azure resource ID."
        fail_mode      = "Block"
        timeout        = 45
        max_rejections = 3
      },
    ]
  }
}

data "sreagent_subagent" "read" {
  name       = sreagent_subagent.test.name
  depends_on = [sreagent_subagent.test]
}

data "sreagent_subagents" "list" {
  depends_on = [sreagent_subagent.test]
}
`, promptName, nameV1)

	clearOptionalCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_common_prompt" "test" {
  name   = %q
  prompt = "Always include the affected Azure resource ID and timestamp in findings."
}

resource "sreagent_subagent" "test" {
  name                      = %q
  instructions              = "You are an updated Terraform acceptance test subagent. Inspect Azure resource health and files with read-only tools and summarize evidence clearly."
  handoff_description       = "Use for updated Terraform acceptance test read-only checks."
  tools                     = ["RunAzCliReadCommands", "ReadFile"]
  allow_parallel_tool_calls = false
  enable_skills             = false
}

data "sreagent_subagent" "read" {
  name       = sreagent_subagent.test.name
  depends_on = [sreagent_subagent.test]
}
`, promptName, nameV1)

	replaceCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_common_prompt" "test" {
  name   = %q
  prompt = "Always include the affected Azure resource ID and timestamp in findings."
}

resource "sreagent_subagent" "test" {
  name                = %q
  instructions        = "You are a replaced Terraform acceptance test subagent created after renaming the identifier. Inspect Azure resource health with read-only tools."
  handoff_description = "Use for replaced Terraform acceptance test checks."
  tools               = ["RunAzCliReadCommands"]
  common_prompts      = [sreagent_common_prompt.test.name]
}
`, promptName, nameV2)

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

			for _, name := range []string{nameV1, nameV2} {
				_, err := apiClient.GetSubagent(ctx, name)
				if err == nil {
					return fmt.Errorf("subagent %q still exists on the SRE Agent after destroy", name)
				}
				if !client.IsNotFound(err) {
					return fmt.Errorf("checking subagent %q after destroy: %w", name, err)
				}
			}

			_, err = apiClient.GetCommonPrompt(ctx, promptName)
			if err == nil {
				return fmt.Errorf("common prompt %q still exists on the SRE Agent after destroy", promptName)
			}
			if !client.IsNotFound(err) {
				return fmt.Errorf("checking common prompt %q after destroy: %w", promptName, err)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: createCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_subagent.test", "name", nameV1),
					resource.TestCheckResourceAttr("sreagent_subagent.test", "handoff_description", "Use for Terraform acceptance test read-only resource health checks."),
					resource.TestCheckResourceAttr("sreagent_subagent.test", "tools.#", "1"),
					resource.TestCheckTypeSetElemAttr("sreagent_subagent.test", "tools.*", "RunAzCliReadCommands"),
					resource.TestCheckResourceAttr("sreagent_subagent.test", "common_prompts.#", "1"),
					resource.TestCheckTypeSetElemAttr("sreagent_subagent.test", "common_prompts.*", promptName),
					resource.TestCheckResourceAttr("sreagent_subagent.test", "connectors.#", "1"),
					resource.TestCheckTypeSetElemAttr("sreagent_subagent.test", "connectors.*", "tfacc-connector-a"),
					resource.TestCheckResourceAttr("sreagent_subagent.test", "hooks.pre_tool_use.#", "1"),
					resource.TestCheckResourceAttr("sreagent_subagent.test", "hooks.pre_tool_use.0.fail_mode", "block"),
					resource.TestCheckResourceAttr("sreagent_subagent.test", "hooks.pre_tool_use.0.timeout", "30"),
					resource.TestCheckResourceAttr("sreagent_subagent.test", "hooks.stop.#", "1"),
					resource.TestCheckResourceAttr("sreagent_subagent.test", "hooks.stop.0.max_rejections", "2"),
				),
			},
			contract.EmptyPlanStep(createCfg),
			contract.ExpectActionStep(updateCfg, "sreagent_subagent.test", plancheck.ResourceActionUpdate,
				resource.TestCheckResourceAttr("sreagent_subagent.test", "name", nameV1),
				resource.TestCheckResourceAttr("sreagent_subagent.test", "handoff_description", "Use for updated Terraform acceptance test read-only checks."),
				resource.TestCheckResourceAttr("sreagent_subagent.test", "tools.#", "2"),
				resource.TestCheckResourceAttr("sreagent_subagent.test", "common_prompts.#", "1"),
				resource.TestCheckTypeSetElemAttr("sreagent_subagent.test", "common_prompts.*", promptName),
				resource.TestCheckResourceAttr("sreagent_subagent.test", "connectors.#", "2"),
				resource.TestCheckTypeSetElemAttr("sreagent_subagent.test", "connectors.*", "tfacc-connector-b"),
				resource.TestCheckResourceAttr("sreagent_subagent.test", "allow_parallel_tool_calls", "false"),
				resource.TestCheckResourceAttr("sreagent_subagent.test", "enable_skills", "false"),
				resource.TestCheckResourceAttr("sreagent_subagent.test", "hooks.start.#", "1"),
				resource.TestCheckResourceAttr("sreagent_subagent.test", "hooks.start.0.sources.#", "2"),
				resource.TestCheckResourceAttr("sreagent_subagent.test", "hooks.pre_tool_use.#", "2"),
				resource.TestCheckResourceAttr("sreagent_subagent.test", "hooks.pre_tool_use.0.command", "echo pre-first"),
				resource.TestCheckResourceAttr("sreagent_subagent.test", "hooks.pre_tool_use.1.matcher", "ReadFile"),
				resource.TestCheckResourceAttr("sreagent_subagent.test", "hooks.post_tool_use.#", "1"),
				resource.TestCheckResourceAttr("sreagent_subagent.test", "hooks.post_tool_use.0.matcher", "*"),
				resource.TestCheckResourceAttr("sreagent_subagent.test", "hooks.stop.0.timeout", "45"),
				resource.TestCheckResourceAttr("sreagent_subagent.test", "hooks.stop.0.max_rejections", "3"),
				resource.TestCheckResourceAttr("data.sreagent_subagent.read", "name", nameV1),
				resource.TestCheckResourceAttr("data.sreagent_subagent.read", "handoff_description", "Use for updated Terraform acceptance test read-only checks."),
				resource.TestCheckResourceAttr("data.sreagent_subagent.read", "common_prompts.#", "1"),
				resource.TestCheckResourceAttr("data.sreagent_subagent.read", "connectors.#", "2"),
				resource.TestCheckResourceAttr("data.sreagent_subagent.read", "hooks.pre_tool_use.#", "2"),
				resource.TestCheckResourceAttr("data.sreagent_subagent.read", "hooks.post_tool_use.#", "1"),
				resource.TestCheckResourceAttr("data.sreagent_subagent.read", "hooks.stop.0.max_rejections", "3"),
			),
			contract.EmptyPlanStep(updateCfg),
			{
				ResourceName:                         "sreagent_subagent.test",
				ImportState:                          true,
				ImportStateId:                        nameV1,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "name",
			},
			contract.ExpectActionStep(clearOptionalCfg, "sreagent_subagent.test", plancheck.ResourceActionUpdate,
				resource.TestCheckNoResourceAttr("sreagent_subagent.test", "common_prompts"),
				resource.TestCheckNoResourceAttr("sreagent_subagent.test", "connectors"),
				resource.TestCheckNoResourceAttr("sreagent_subagent.test", "hooks"),
				resource.TestCheckResourceAttr("data.sreagent_subagent.read", "common_prompts.#", "0"),
				resource.TestCheckResourceAttr("data.sreagent_subagent.read", "connectors.#", "0"),
				resource.TestCheckNoResourceAttr("data.sreagent_subagent.read", "hooks"),
			),
			contract.EmptyPlanStep(clearOptionalCfg),
			contract.ExpectActionStep(replaceCfg, "sreagent_subagent.test", plancheck.ResourceActionReplace,
				resource.TestCheckResourceAttr("sreagent_subagent.test", "name", nameV2),
				resource.TestCheckResourceAttr("sreagent_subagent.test", "handoff_description", "Use for replaced Terraform acceptance test checks."),
				resource.TestCheckResourceAttr("sreagent_subagent.test", "common_prompts.#", "1"),
			),
			contract.EmptyPlanStep(replaceCfg),
		},
	})
}
