// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package http_trigger_test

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

func TestAcc_HTTPTriggerResource_Lifecycle(t *testing.T) {
	suffix := fmt.Sprintf("%d", time.Now().UTC().UnixNano()%1_000_000_000)
	nameV1 := "tfacc-trigger-" + suffix
	nameV2 := "tfacc-trigger-v2-" + suffix
	threadGUID := "11111111-2222-3333-4444-555555555555"

	createCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_http_trigger" "test" {
  name         = %q
  agent_prompt = "Terraform acceptance test HTTP trigger prompt."
  description  = "Terraform acceptance test HTTP trigger."
  agent        = "incident-investigator"
  model_tier   = "GeneralPurpose"
  thread_id    = %q
}
`, nameV1, threadGUID)

	updateCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_http_trigger" "test" {
  name         = %q
  agent_prompt = "Updated Terraform acceptance test HTTP trigger prompt."
  agent_mode   = "autonomous"
  model_tier   = "ReasoningFast"
}

data "sreagent_http_trigger" "read" {
  name       = sreagent_http_trigger.test.name
  depends_on = [sreagent_http_trigger.test]
}

data "sreagent_http_triggers" "list" {
  depends_on = [sreagent_http_trigger.test]
}
`, nameV1)

	replaceCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_http_trigger" "test" {
  name         = %q
  agent_prompt = "Replaced Terraform acceptance test HTTP trigger prompt."
  description  = "Replaced Terraform acceptance test HTTP trigger."
  agent_mode   = "readonly"
}
`, nameV2)

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		IsAcceptance:             true,
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		ResourceAddress:          "sreagent_http_trigger.test",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_http_trigger.test", "name", nameV1),
			resource.TestCheckResourceAttr("sreagent_http_trigger.test", "agent_prompt", "Terraform acceptance test HTTP trigger prompt."),
			resource.TestCheckResourceAttr("sreagent_http_trigger.test", "description", "Terraform acceptance test HTTP trigger."),
			resource.TestCheckResourceAttr("sreagent_http_trigger.test", "agent", "incident-investigator"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.test", "agent_mode", "review"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.test", "model_tier", "GeneralPurpose"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.test", "thread_id", threadGUID),
			resource.TestCheckResourceAttrSet("sreagent_http_trigger.test", "trigger_url"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.test", "trigger_enabled", "true"),
			resource.TestCheckResourceAttrSet("sreagent_http_trigger.test", "created_by"),
			resource.TestCheckResourceAttrSet("sreagent_http_trigger.test", "created_at"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_http_trigger.test", "name", nameV1),
			resource.TestCheckResourceAttr("sreagent_http_trigger.test", "agent_prompt", "Updated Terraform acceptance test HTTP trigger prompt."),
			resource.TestCheckResourceAttr("sreagent_http_trigger.test", "agent_mode", "autonomous"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.test", "model_tier", "ReasoningFast"),
			resource.TestCheckNoResourceAttr("sreagent_http_trigger.test", "description"),
			resource.TestCheckNoResourceAttr("sreagent_http_trigger.test", "agent"),
			resource.TestCheckNoResourceAttr("sreagent_http_trigger.test", "thread_id"),
			resource.TestCheckResourceAttrSet("sreagent_http_trigger.test", "trigger_url"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.test", "trigger_enabled", "true"),
			resource.TestCheckResourceAttr("data.sreagent_http_trigger.read", "name", nameV1),
			resource.TestCheckResourceAttr("data.sreagent_http_trigger.read", "agent_mode", "autonomous"),
			resource.TestCheckResourceAttr("data.sreagent_http_trigger.read", "model_tier", "ReasoningFast"),
			resource.TestCheckResourceAttrSet("data.sreagent_http_trigger.read", "trigger_url"),
		},
		ImportStateID:                        nameV1,
		ImportStateVerifyIdentifierAttribute: "name",
		ReplaceConfig:                        replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_http_trigger.test", "name", nameV2),
			resource.TestCheckResourceAttr("sreagent_http_trigger.test", "agent_mode", "readonly"),
			resource.TestCheckNoResourceAttr("sreagent_http_trigger.test", "model_tier"),
			resource.TestCheckResourceAttrSet("sreagent_http_trigger.test", "trigger_url"),
			resource.TestCheckResourceAttr("sreagent_http_trigger.test", "trigger_enabled", "true"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			apiClient, err := newAccClient(ctx)
			if err != nil {
				return err
			}

			for _, name := range []string{nameV1, nameV2} {
				_, err := apiClient.GetHTTPTrigger(ctx, name)
				if err == nil {
					return fmt.Errorf("HTTP trigger %q still exists on the SRE Agent after destroy", name)
				}
				if !client.IsNotFound(err) {
					return fmt.Errorf("checking HTTP trigger %q after destroy: %w", name, err)
				}
			}
			return nil
		},
	})
}
