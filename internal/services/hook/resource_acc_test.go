// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package hook_test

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

func TestAcc_HookResource_Lifecycle(t *testing.T) {
	suffix := fmt.Sprintf("%d", time.Now().UTC().UnixNano()%1_000_000_000)
	nameV1 := "tfacc-hook-" + suffix
	nameV2 := "tfacc-hook-v2-" + suffix

	createCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_hook" "test" {
  name        = %q
  event_type  = "PostToolUse"
  description = "Terraform acceptance test PostToolUse prompt hook."
  type        = "prompt"
  prompt      = "Warn if the previous Bash command looks destructive."
  matcher     = "Bash.*"
  fail_mode   = "Allow"
}
`, nameV1)

	updateCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_hook" "test" {
  name            = %q
  event_type      = "Start"
  activation_mode = "onDemand"
  description     = "Updated Terraform acceptance test Start hook."
  type            = "prompt"
  prompt          = "Review incident context before beginning diagnostics."
  fail_mode       = "Block"
  timeout         = 45
  sources         = ["Incident", "Portal"]
}

data "sreagent_hook" "read" {
  name       = sreagent_hook.test.name
  depends_on = [sreagent_hook.test]
}

data "sreagent_hooks" "list" {
  depends_on = [sreagent_hook.test]
}
`, nameV1)

	replaceCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_hook" "test" {
  name        = %q
  event_type  = "PreToolUse"
  description = "Replaced Terraform acceptance test command hook."
  type        = "command"
  script      = "#!/usr/bin/env python3\nimport json\nprint(json.dumps({'decision': 'allow'}))"
  matcher     = "Bash.*"
  fail_mode   = "Allow"
  timeout     = 20
}
`, nameV2)

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		IsAcceptance:             true,
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		ResourceAddress:          "sreagent_hook.test",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_hook.test", "name", nameV1),
			resource.TestCheckResourceAttr("sreagent_hook.test", "event_type", "PostToolUse"),
			resource.TestCheckResourceAttr("sreagent_hook.test", "activation_mode", "always"),
			resource.TestCheckResourceAttr("sreagent_hook.test", "type", "prompt"),
			resource.TestCheckResourceAttr("sreagent_hook.test", "matcher", "Bash.*"),
			resource.TestCheckResourceAttr("sreagent_hook.test", "fail_mode", "Allow"),
			resource.TestCheckResourceAttr("sreagent_hook.test", "timeout", "30"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_hook.test", "name", nameV1),
			resource.TestCheckResourceAttr("sreagent_hook.test", "event_type", "Start"),
			resource.TestCheckResourceAttr("sreagent_hook.test", "activation_mode", "onDemand"),
			resource.TestCheckResourceAttr("sreagent_hook.test", "fail_mode", "Block"),
			resource.TestCheckResourceAttr("sreagent_hook.test", "timeout", "45"),
			resource.TestCheckResourceAttr("sreagent_hook.test", "sources.#", "2"),
			resource.TestCheckTypeSetElemAttr("sreagent_hook.test", "sources.*", "Incident"),
			resource.TestCheckTypeSetElemAttr("sreagent_hook.test", "sources.*", "Portal"),
			resource.TestCheckResourceAttr("data.sreagent_hook.read", "name", nameV1),
			resource.TestCheckResourceAttr("data.sreagent_hook.read", "event_type", "Start"),
			resource.TestCheckResourceAttr("data.sreagent_hook.read", "timeout", "45"),
		},
		ImportStateID:                        nameV1,
		ImportStateVerifyIdentifierAttribute: "name",
		ReplaceConfig:                        replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_hook.test", "name", nameV2),
			resource.TestCheckResourceAttr("sreagent_hook.test", "event_type", "PreToolUse"),
			resource.TestCheckResourceAttr("sreagent_hook.test", "type", "command"),
			resource.TestCheckResourceAttr("sreagent_hook.test", "matcher", "Bash.*"),
			resource.TestCheckResourceAttr("sreagent_hook.test", "timeout", "20"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			apiClient, err := newAccClient(ctx)
			if err != nil {
				return err
			}

			for _, name := range []string{nameV1, nameV2} {
				_, err := apiClient.GetHook(ctx, name)
				if err == nil {
					return fmt.Errorf("hook %q still exists on the SRE Agent after destroy", name)
				}
				if !client.IsNotFound(err) {
					return fmt.Errorf("checking hook %q after destroy: %w", name, err)
				}
			}
			return nil
		},
	})
}
