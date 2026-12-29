// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package trusted_ca_certificate_test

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
	"github.com/microsoft/terraform-provider-sreagent/internal/services/trusted_ca_certificate"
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
	return providertest.AccProviderFactories(trusted_ca_certificate.NewResource, trusted_ca_certificate.NewDataSource)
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

func TestAcc_TrustedCACertificateResource_Lifecycle(t *testing.T) {
	suffix := fmt.Sprintf("%d", time.Now().UTC().UnixNano()%1_000_000_000)
	patternV1 := "*.tfacc-" + suffix + ".example.com"
	patternV2 := "tfacc-" + suffix + ".example.com"
	caA, caB := newCAPEM(t, "tfacc-a"), newCAPEM(t, "tfacc-b")
	const provider = `provider "sreagent" {}
`

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		IsAcceptance:             true,
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		ResourceAddress:          testAddress,
		CreateConfig:             provider + trustedCAConfig(patternV1, caA),
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(testAddress, "certificate_details.0.subject", "CN=tfacc-a"),
		},
		UpdateConfig: provider + trustedCAConfig(patternV1, caA, caB) + `
data "sreagent_trusted_ca_certificate" "read" {
  host_pattern = sreagent_trusted_ca_certificate.test.host_pattern
  depends_on   = [sreagent_trusted_ca_certificate.test]
}
`,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(testAddress, "certificates.#", "2"),
			resource.TestCheckResourceAttr(testAddress, "certificate_details.#", "2"),
			resource.TestCheckTypeSetElemAttr("data.sreagent_trusted_ca_certificate.read", "certificates.*", caB),
		},
		ImportStateID:                        patternV1,
		ImportStateVerifyIdentifierAttribute: "host_pattern",
		ReplaceConfig:                        provider + trustedCAConfig(patternV2, caB),
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(testAddress, "host_pattern", patternV2),
		},
		CheckDestroy: func(_ *terraform.State) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			apiClient, err := newAccClient(ctx)
			if err != nil {
				return err
			}
			for _, pattern := range []string{patternV1, patternV2} {
				if _, err := apiClient.GetTrustedCAEntry(ctx, pattern); err == nil {
					return fmt.Errorf("trusted CA certificates for %q still exist after destroy", pattern)
				} else if !client.IsNotFound(err) {
					return fmt.Errorf("checking trusted CA certificates for %q after destroy: %w", pattern, err)
				}
			}
			return nil
		},
	})
}
