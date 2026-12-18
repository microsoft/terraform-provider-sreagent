// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package knowledge_file_test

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

	hasEndpoint := strings.TrimSpace(os.Getenv(providerconfig.EnvEndpoint)) != "" ||
		strings.TrimSpace(os.Getenv(providerconfig.EnvAgentResourceID)) != ""
	hasSub := strings.TrimSpace(os.Getenv(providerconfig.EnvSubscriptionID)) != "" ||
		strings.TrimSpace(os.Getenv(providerconfig.EnvArmSubscriptionID)) != ""
	hasRG := strings.TrimSpace(os.Getenv(providerconfig.EnvResourceGroupName)) != ""
	hasAgent := strings.TrimSpace(os.Getenv(providerconfig.EnvAgentName)) != ""

	if !hasEndpoint && (!hasSub || !hasRG || !hasAgent) {
		t.Fatalf("acceptance tests require %s, %s, or ARM coordinates (%s/%s, %s, %s)",
			providerconfig.EnvEndpoint,
			providerconfig.EnvAgentResourceID,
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

func TestAcc_KnowledgeFileResource_Lifecycle(t *testing.T) {
	suffix := fmt.Sprintf("%d", time.Now().UTC().UnixNano()%1_000_000_000)
	nameV1 := "tfacc-kf-" + suffix + ".md"
	nameV2 := "tfacc-kf-v2-" + suffix

	createCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_knowledge_file" "test" {
  name    = %q
  content = "# Terraform acceptance test\n\nCreated by TestAcc_KnowledgeFileResource_Lifecycle.\n"
}
`, nameV1)

	updateCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_knowledge_file" "test" {
  name      = %q
  file_name = "tfacc-kf-%s.txt"
  content   = "Updated Terraform acceptance test content.\n"
}

data "sreagent_knowledge_file" "read" {
  name       = sreagent_knowledge_file.test.name
  depends_on = [sreagent_knowledge_file.test]
}
`, nameV1, suffix)

	replaceCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_knowledge_file" "test" {
  name           = %q
  file_name      = "tfacc-kf-v2-%s.json"
  content_base64 = "eyJzb3VyY2UiOiAidGZhY2MifQo="
}
`, nameV2, suffix)

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		IsAcceptance:             true,
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		ResourceAddress:          "sreagent_knowledge_file.test",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "name", nameV1),
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "file_name", nameV1),
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "content_type", "text/markdown"),
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "file_size", "81"),
			resource.TestCheckResourceAttrSet("sreagent_knowledge_file.test", "content_sha256"),
			resource.TestCheckResourceAttrSet("sreagent_knowledge_file.test", "created_at"),
			resource.TestCheckResourceAttrSet("sreagent_knowledge_file.test", "last_modified_at"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "name", nameV1),
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "file_name", "tfacc-kf-"+suffix+".txt"),
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "content_type", "text/plain"),
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "file_size", "43"),
			resource.TestCheckResourceAttr("data.sreagent_knowledge_file.read", "file_name", "tfacc-kf-"+suffix+".txt"),
			resource.TestCheckResourceAttr("data.sreagent_knowledge_file.read", "file_size", "43"),
		},
		ImportStateID:                        nameV1,
		ImportStateVerifyIdentifierAttribute: "name",
		ImportStateVerifyIgnore:              []string{"content", "content_sha256"},
		MutateOutOfBand: func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			apiClient, err := newAccClient(ctx)
			if err != nil {
				t.Fatalf("creating acceptance client: %v", err)
			}
			if _, err := apiClient.UpdateKnowledgeFile(ctx, nameV1, client.KnowledgeFileProperties{
				ExtendedProperties: client.KnowledgeFileExtendedProperties{
					FileName:    "tfacc-kf-" + suffix + ".txt",
					DisplayName: "tfacc-kf-" + suffix + ".txt",
					ContentType: "text/plain",
					FileContent: "ZWRpdGVkIG91dCBvZiBiYW5kCg==",
				},
			}); err != nil {
				t.Fatalf("re-uploading knowledge file out of band: %v", err)
			}
		},
		ReplaceConfig: replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "name", nameV2),
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "content_type", "application/json"),
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "file_size", "20"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			apiClient, err := newAccClient(ctx)
			if err != nil {
				return err
			}

			for _, name := range []string{nameV1, nameV2} {
				_, err := apiClient.GetKnowledgeFile(ctx, name)
				if err == nil {
					return fmt.Errorf("knowledge file %q still exists on the SRE Agent after destroy", name)
				}
				if !client.IsNotFound(err) {
					return fmt.Errorf("checking knowledge file %q after destroy: %w", name, err)
				}
			}
			return nil
		},
	})
}
