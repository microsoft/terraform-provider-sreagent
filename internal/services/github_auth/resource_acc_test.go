// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package github_auth_test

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
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/microsoft/terraform-provider-sreagent/internal/auth"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	providerconfig "github.com/microsoft/terraform-provider-sreagent/internal/provider/config"
)

func statecheckNullString() knownvalue.Check {
	return knownvalue.Null()
}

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

func TestAcc_GitHubAuthDataSources_ReadOnly(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: `
provider "sreagent" {}

data "sreagent_github_auths" "all" {}
`,
				Check: resource.TestCheckResourceAttrSet("data.sreagent_github_auths.all", "github_auths.#"),
			},
		},
	})
}

// TestAcc_GitHubAuthResource_PatLifecycle runs live PAT create, rotate, and delete when
// SREAGENT_ACC_GITHUB_PAT is provided (the SRE Agent data plane validates GitHub PATs live
// via GET https://api.github.com/user). Uses an isolated synthetic org scope so pre-existing
// host-level github_com auth is never modified.
func TestAcc_GitHubAuthResource_PatLifecycle(t *testing.T) {
	pat := strings.TrimSpace(os.Getenv("SREAGENT_ACC_GITHUB_PAT"))
	if pat == "" {
		t.Skip("set SREAGENT_ACC_GITHUB_PAT to run live GitHub PAT lifecycle acceptance test")
	}

	suffix := fmt.Sprintf("%d", time.Now().UTC().UnixNano()%1_000_000_000)
	org := "tfacc-org-" + suffix
	name := "github_com|" + org

	cfgV1 := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_github_auth" "test" {
  name           = %q
  auth_type      = "Pat"
  pat_wo         = %q
  pat_wo_version = 1

  scope = {
    github_domain        = "github.com"
    organization_or_user = %q
  }
}

data "sreagent_github_auth" "read" {
  name       = sreagent_github_auth.test.name
  depends_on = [sreagent_github_auth.test]
}
`, name, pat, org)

	cfgV2 := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_github_auth" "test" {
  name           = %q
  auth_type      = "Pat"
  pat_wo         = %q
  pat_wo_version = 2

  scope = {
    github_domain        = "github.com"
    organization_or_user = %q
  }
}
`, name, pat, org)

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
			_, err = apiClient.GetGitHubAuth(ctx, name)
			if err == nil {
				return fmt.Errorf("GitHub auth %q still exists after destroy", name)
			}
			if !client.IsNotFound(err) {
				return err
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: cfgV1,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("sreagent_github_auth.test", tfjsonpath.New("pat_wo"), knownvalue.Null()),
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_github_auth.test", "name", name),
					resource.TestCheckResourceAttr("sreagent_github_auth.test", "auth_type", "Pat"),
					resource.TestCheckResourceAttr("sreagent_github_auth.test", "pat_wo_version", "1"),
					resource.TestCheckResourceAttr("data.sreagent_github_auth.read", "auth_type", "Pat"),
					assertNoSecretInState(pat),
				),
			},
			{
				Config: cfgV2,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("sreagent_github_auth.test", tfjsonpath.New("pat_wo"), knownvalue.Null()),
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_github_auth.test", "pat_wo_version", "2"),
					assertNoSecretInState(pat),
				),
			},
		},
	})
}
