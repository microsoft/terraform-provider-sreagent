// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package builtin_agent_test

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
	"github.com/microsoft/terraform-provider-sreagent/internal/services/builtin_agent"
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
	env, err := apiClient.GetBuiltinAgent(ctx, triage)
	if err != nil {
		t.Fatal(err)
	}
	if p := env.Properties; len(p.Detail()) != 0 || p.CustomInstructions != nil || !p.AllowAsTopLevelAgent || p.AllowAsSubagent {
		t.Fatal("refusing to change a customized or externally managed built-in agent")
	}
}

func testAccProviderFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return providertest.AccProviderFactories(builtin_agent.NewResource, builtin_agent.NewDataSource)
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

// The built-in agents always exist, so this test must not run in parallel with another test that changes
// azsre_incident_triage.
func TestAcc_BuiltinAgentResource_Lifecycle(t *testing.T) {
	const accAddr = "sreagent_builtin_agent.test"

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		IsAcceptance:             true,
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		ResourceAddress:          accAddr,
		CreateConfig: `
provider "sreagent" {}

resource "sreagent_builtin_agent" "test" {
  name                = "azsre_incident_triage"
  custom_instructions = "tfacc: include the affected resource ID."
}
`,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(accAddr, "custom_instructions", "tfacc: include the affected resource ID."),
			resource.TestCheckNoResourceAttr(accAddr, "allow_as_subagent"),
		},
		UpdateConfig: `
provider "sreagent" {}

resource "sreagent_builtin_agent" "test" {
  name                     = "azsre_incident_triage"
  allow_as_top_level_agent = false
  allow_as_subagent        = true
}

data "sreagent_builtin_agent" "read" {
  name       = sreagent_builtin_agent.test.name
  depends_on = [sreagent_builtin_agent.test]
}
`,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckNoResourceAttr(accAddr, "custom_instructions"),
			resource.TestCheckResourceAttr(accAddr, "allow_as_subagent", "true"),
			resource.TestCheckResourceAttr("data.sreagent_builtin_agent.read", "allow_as_top_level_agent", "false"),
			resource.TestCheckResourceAttrSet("data.sreagent_builtin_agent.read", "display_name"),
			resource.TestCheckResourceAttrSet("data.sreagent_builtin_agent.read", "instructions"),
		},
		ImportStateID:                        "azsre_incident_triage",
		ImportStateVerifyIdentifierAttribute: "name",
		CheckDestroy: func(_ *terraform.State) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			apiClient, err := newAccClient(ctx)
			if err != nil {
				return err
			}
			env, err := apiClient.GetBuiltinAgent(ctx, "azsre_incident_triage")
			if err != nil {
				return fmt.Errorf("reading built-in agent after destroy: %w", err)
			}
			if p := env.Properties; p.CustomInstructions != nil || !p.AllowAsTopLevelAgent || p.AllowAsSubagent {
				return fmt.Errorf("built-in agent was not reset on destroy")
			}
			return nil
		},
	})
}
