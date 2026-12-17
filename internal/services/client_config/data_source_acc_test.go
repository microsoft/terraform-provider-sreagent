// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package client_config_test

import (
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider"
	providerconfig "github.com/microsoft/terraform-provider-sreagent/internal/provider/config"
)

func TestAcc_ClientConfigDataSource(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("Acceptance tests skipped unless env 'TF_ACC' set")
	}

	hasEndpoint := strings.TrimSpace(os.Getenv(providerconfig.EnvEndpoint)) != ""
	hasAgentID := strings.TrimSpace(os.Getenv(providerconfig.EnvAgentResourceID)) != ""
	hasARM := (strings.TrimSpace(os.Getenv(providerconfig.EnvSubscriptionID)) != "" || strings.TrimSpace(os.Getenv(providerconfig.EnvArmSubscriptionID)) != "") &&
		strings.TrimSpace(os.Getenv(providerconfig.EnvResourceGroupName)) != "" &&
		strings.TrimSpace(os.Getenv(providerconfig.EnvAgentName)) != ""
	if !hasEndpoint && !hasAgentID && !hasARM {
		t.Fatalf("set %s, %s, or ARM discovery variables (%s/%s, %s, %s) to run acceptance tests",
			providerconfig.EnvEndpoint,
			providerconfig.EnvAgentResourceID,
			providerconfig.EnvSubscriptionID,
			providerconfig.EnvArmSubscriptionID,
			providerconfig.EnvResourceGroupName,
			providerconfig.EnvAgentName,
		)
	}

	factories := map[string]func() (tfprotov6.ProviderServer, error){
		"sreagent": providerserver.NewProtocol6WithError(provider.New("acc")()),
	}

	resource.Test(t, resource.TestCase{
		ProtoV6ProviderFactories: factories,
		Steps: []resource.TestStep{
			{
				Config: `
provider "sreagent" {}

data "sreagent_client_config" "current" {}
`,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrSet("data.sreagent_client_config.current", "endpoint"),
					resource.TestCheckResourceAttrSet("data.sreagent_client_config.current", "token_scope"),
					resource.TestCheckResourceAttrSet("data.sreagent_client_config.current", "preview"),
				),
			},
		},
	})
}
