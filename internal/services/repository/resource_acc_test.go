// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package repository_test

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

func TestAcc_RepositoryResource_Lifecycle(t *testing.T) {
	suffix := fmt.Sprintf("%d", time.Now().UTC().UnixNano()%1_000_000_000)
	nameV1 := "tfacc-repo-" + suffix
	nameV2 := "tfacc-repo-v2-" + suffix

	createCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_repository" "test" {
  name                  = %q
  url                   = "https://github.com/octocat/Hello-World"
  description           = "Terraform acceptance test repository."
  branch                = "master"
  sparse_checkout_paths = ["README"]
  auto_register_skills  = false
}
`, nameV1)

	updateCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_repository" "test" {
  name                 = %q
  url                  = "https://github.com/octocat/Hello-World"
  auto_register_skills = true
}

data "sreagent_repository" "read" {
  name       = sreagent_repository.test.name
  depends_on = [sreagent_repository.test]
}

data "sreagent_repositories" "list" {
  depends_on = [sreagent_repository.test]
}
`, nameV1)

	replaceCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_repository" "test" {
  name        = %q
  url         = "https://github.com/octocat/Hello-World"
  description = "Replaced Terraform acceptance test repository."
}
`, nameV2)

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		IsAcceptance:             true,
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		ResourceAddress:          "sreagent_repository.test",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_repository.test", "name", nameV1),
			resource.TestCheckResourceAttr("sreagent_repository.test", "url", "https://github.com/octocat/Hello-World"),
			resource.TestCheckResourceAttr("sreagent_repository.test", "description", "Terraform acceptance test repository."),
			resource.TestCheckResourceAttr("sreagent_repository.test", "type", "GitHub"),
			resource.TestCheckResourceAttr("sreagent_repository.test", "branch", "master"),
			resource.TestCheckResourceAttr("sreagent_repository.test", "sparse_checkout_paths.#", "1"),
			resource.TestCheckTypeSetElemAttr("sreagent_repository.test", "sparse_checkout_paths.*", "README"),
			resource.TestCheckResourceAttr("sreagent_repository.test", "auto_register_skills", "false"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_repository.test", "name", nameV1),
			resource.TestCheckResourceAttr("sreagent_repository.test", "url", "https://github.com/octocat/Hello-World"),
			resource.TestCheckNoResourceAttr("sreagent_repository.test", "description"),
			resource.TestCheckResourceAttr("sreagent_repository.test", "type", "GitHub"),
			resource.TestCheckNoResourceAttr("sreagent_repository.test", "branch"),
			resource.TestCheckNoResourceAttr("sreagent_repository.test", "sparse_checkout_paths.#"),
			resource.TestCheckResourceAttr("sreagent_repository.test", "auto_register_skills", "true"),
			resource.TestCheckResourceAttr("data.sreagent_repository.read", "name", nameV1),
			resource.TestCheckResourceAttr("data.sreagent_repository.read", "type", "GitHub"),
			resource.TestCheckResourceAttr("data.sreagent_repository.read", "auto_register_skills", "true"),
			resource.TestCheckResourceAttrSet("data.sreagent_repository.read", "clone_status"),
			resource.TestCheckResourceAttrSet("data.sreagent_repository.read", "scan_status"),
		},
		ImportStateID:                        nameV1,
		ImportStateVerifyIdentifierAttribute: "name",
		ReplaceConfig:                        replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_repository.test", "name", nameV2),
			resource.TestCheckResourceAttr("sreagent_repository.test", "url", "https://github.com/octocat/Hello-World"),
			resource.TestCheckResourceAttr("sreagent_repository.test", "description", "Replaced Terraform acceptance test repository."),
			resource.TestCheckResourceAttr("sreagent_repository.test", "type", "GitHub"),
			resource.TestCheckResourceAttr("sreagent_repository.test", "auto_register_skills", "false"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			apiClient, err := newAccClient(ctx)
			if err != nil {
				return err
			}

			for _, name := range []string{nameV1, nameV2} {
				_, err := apiClient.GetRepository(ctx, name)
				if err == nil {
					return fmt.Errorf("repository %q still exists on the SRE Agent after destroy", name)
				}
				if !client.IsNotFound(err) {
					return fmt.Errorf("checking repository %q after destroy: %w", name, err)
				}
			}
			return nil
		},
	})
}

func TestAcc_RepositoryResource_WriteOnlyFeedCredentials(t *testing.T) {
	suffix := fmt.Sprintf("%d", time.Now().UTC().UnixNano()%1_000_000_000)
	name := "tfacc-repo-feed-" + suffix

	const (
		feedPatV1 = "tfacc-synthetic-feed-token-v1"
		feedPatV2 = "tfacc-synthetic-feed-token-v2"
	)

	cfgV1 := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_repository" "test" {
  name        = %q
  url         = "https://github.com/octocat/Hello-World"
  description = "Acceptance test with write-only feed_credentials."

  feed_credentials = [
    {
      org_name       = "contoso"
      feed_url       = "https://pkgs.dev.azure.com/contoso/_packaging/main/nuget/v3/index.json"
      feed_type      = "NuGet"
      source_name    = "contoso-main"
      pat_wo         = %q
      pat_wo_version = 1
    }
  ]
}
`, name, feedPatV1)

	cfgMetaUpdate := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_repository" "test" {
  name        = %q
  url         = "https://github.com/octocat/Hello-World"
  description = "Acceptance test metadata-only update."

  feed_credentials = [
    {
      org_name       = "contoso"
      feed_url       = "https://pkgs.dev.azure.com/contoso/_packaging/main/nuget/v3/index.json"
      feed_type      = "NuGet"
      source_name    = "contoso-main"
      pat_wo         = %q
      pat_wo_version = 1
    }
  ]
}
`, name, feedPatV1)

	cfgRotate := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_repository" "test" {
  name        = %q
  url         = "https://github.com/octocat/Hello-World"
  description = "Acceptance test rotated feed PAT."

  feed_credentials = [
    {
      org_name       = "contoso"
      feed_url       = "https://pkgs.dev.azure.com/contoso/_packaging/main/nuget/v3/index.json"
      feed_type      = "NuGet"
      source_name    = "contoso-main"
      pat_wo         = %q
      pat_wo_version = 2
    }
  ]
}
`, name, feedPatV2)

	cfgClear := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_repository" "test" {
  name        = %q
  url         = "https://github.com/octocat/Hello-World"
  description = "Acceptance test cleared feed_credentials."
}
`, name)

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
			_, err = apiClient.GetRepository(ctx, name)
			if err == nil {
				return fmt.Errorf("repository %q still exists after destroy", name)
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
					statecheck.ExpectKnownValue("sreagent_repository.test", tfjsonpath.New("feed_credentials").AtSliceIndex(0).AtMapKey("pat_wo"), knownvalue.Null()),
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_repository.test", "feed_credentials.#", "1"),
					resource.TestCheckResourceAttr("sreagent_repository.test", "feed_credentials.0.org_name", "contoso"),
					resource.TestCheckResourceAttr("sreagent_repository.test", "feed_credentials.0.feed_type", "NuGet"),
					resource.TestCheckResourceAttr("sreagent_repository.test", "feed_credentials.0.pat_wo_version", "1"),
					resource.TestCheckNoResourceAttr("sreagent_repository.test", "feed_credentials.0.pat_wo"),
					assertNoRepoSecretInState(feedPatV1, feedPatV2),
				),
			},
			contract.EmptyPlanStep(cfgV1),
			{
				Config: cfgMetaUpdate,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_repository.test", "description", "Acceptance test metadata-only update."),
					resource.TestCheckResourceAttr("sreagent_repository.test", "feed_credentials.#", "1"),
					assertNoRepoSecretInState(feedPatV1, feedPatV2),
				),
			},
			{
				Config: cfgRotate,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("sreagent_repository.test", tfjsonpath.New("feed_credentials").AtSliceIndex(0).AtMapKey("pat_wo"), knownvalue.Null()),
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_repository.test", "feed_credentials.0.pat_wo_version", "2"),
					assertNoRepoSecretInState(feedPatV1, feedPatV2),
				),
			},
			{
				Config: cfgClear,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("sreagent_repository.test", "feed_credentials.#"),
					assertNoRepoSecretInState(feedPatV1, feedPatV2),
				),
			},
			contract.EmptyPlanStep(cfgClear),
		},
	})
}
