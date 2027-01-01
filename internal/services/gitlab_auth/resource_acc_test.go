// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package gitlab_auth_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/terraform-provider-sreagent/internal/auth"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	providerconfig "github.com/microsoft/terraform-provider-sreagent/internal/provider/config"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/gitlab_auth"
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
	return providertest.AccProviderFactories(gitlab_auth.NewResource, gitlab_auth.NewDataSource)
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

// The agent stores one GitLab credential, so this test skips an agent that already has one.
func TestAcc_GitLabAuthResource_RejectedToken(t *testing.T) {
	t.Setenv("TF_VAR_gitlab_token", "tfacc-invalid-token")
	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			skipIfConfigured(t)
		},
		ProtoV6ProviderFactories: testAccProviderFactories(),
		CheckDestroy:             checkNotConfigured,
		Steps: []resource.TestStep{
			{
				Config:      accConfig(1),
				ExpectError: regexp.MustCompile(`Unable to Create GitLab Auth[\s\S]*failed with status 400`),
			},
		},
	})
}

// Set SREAGENT_ACC_GITLAB_PAT to a gitlab.com token with read_api and read_repository to run this test.
func TestAcc_GitLabAuthResource_Lifecycle(t *testing.T) {
	token := strings.TrimSpace(os.Getenv("SREAGENT_ACC_GITLAB_PAT"))
	if token == "" {
		t.Skip("SREAGENT_ACC_GITLAB_PAT is not set")
	}
	t.Setenv("TF_VAR_gitlab_token", token)
	resource.Test(t, resource.TestCase{
		PreCheck: func() {
			testAccPreCheck(t)
			skipIfConfigured(t)
		},
		ProtoV6ProviderFactories: testAccProviderFactories(),
		CheckDestroy:             checkNotConfigured,
		Steps: []resource.TestStep{
			{
				Config: accConfig(1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(dataAddr, "configured", "true"),
					resource.TestCheckResourceAttrPair(dataAddr, "expires_on", addr, "expires_on"),
					assertNoTokenInState,
				),
			},
			{Config: accConfig(2), Check: assertNoTokenInState},
			{
				ResourceName:            addr,
				ImportState:             true,
				ImportStateId:           "default",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"pat_wo_version"},
			},
		},
	})
}

func accConfig(version int) string {
	return fmt.Sprintf(`
provider "sreagent" {}

variable "gitlab_token" {
  type        = string
  description = "Short-lived GitLab token for the acceptance test."
  sensitive   = true
  ephemeral   = true
}

resource "sreagent_gitlab_auth" "test" {
  pat_wo         = var.gitlab_token
  pat_wo_version = %d
}

data "sreagent_gitlab_auth" "read" {
  depends_on = [sreagent_gitlab_auth.test]
}
`, version)
}

func readAccAuth() (*client.GitLabAuth, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	apiClient, err := newAccClient(ctx)
	if err != nil {
		return nil, err
	}
	return apiClient.GetGitLabAuth(ctx)
}

func skipIfConfigured(t *testing.T) {
	t.Helper()
	auth, err := readAccAuth()
	if err != nil {
		t.Fatalf("reading GitLab auth before the test: %v", err)
	}
	if auth.Configured {
		t.Skip("the test agent already has a GitLab credential")
	}
}

func checkNotConfigured(*terraform.State) error {
	auth, err := readAccAuth()
	if err != nil {
		return fmt.Errorf("reading GitLab auth after destroy: %w", err)
	}
	if auth.Configured {
		return fmt.Errorf("the GitLab credential still exists after destroy")
	}
	return nil
}
