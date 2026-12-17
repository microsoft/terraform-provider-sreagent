// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package python_tool_test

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

func TestAcc_PythonToolResource_Lifecycle(t *testing.T) {
	suffix := fmt.Sprintf("%d", time.Now().UTC().UnixNano()%1_000_000_000)
	nameV1 := "tfacc-python-tool-" + suffix
	nameV2 := "tfacc-python-tool-v2-" + suffix

	createCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_python_tool" "test" {
  name          = %q
  function_code = "def main():\n    return {'status': 'ok'}"
}
`, nameV1)

	updateCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_python_tool" "test" {
  name            = %q
  description     = "Updated Terraform acceptance test Python tool."
  function_code   = "def main(total: int, errors: int):\n    return {'rate': errors / total if total else 0.0}"
  timeout_seconds = 60
  dependencies    = ["requests>=2.31.0"]
  auth_enabled    = true
  auth_scopes     = ["https://management.azure.com/.default"]
  tool_mode       = "Manual"

  parameters = {
    total = {
      type        = "integer"
      description = "Total request count."
      required    = true
    }
    errors = {
      type        = "integer"
      description = "Failed request count."
      required    = true
    }
  }
}

data "sreagent_python_tool" "read" {
  name       = sreagent_python_tool.test.name
  depends_on = [sreagent_python_tool.test]
}
`, nameV1)

	replaceCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_python_tool" "test" {
  name          = %q
  description   = "Replaced Terraform acceptance test Python tool."
  function_code = "def main():\n    return 'replaced'"
}
`, nameV2)

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		IsAcceptance:             true,
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		ResourceAddress:          "sreagent_python_tool.test",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_python_tool.test", "name", nameV1),
			resource.TestCheckResourceAttr("sreagent_python_tool.test", "timeout_seconds", "120"),
			resource.TestCheckResourceAttr("sreagent_python_tool.test", "auth_enabled", "false"),
			resource.TestCheckResourceAttr("sreagent_python_tool.test", "tool_mode", "Auto"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_python_tool.test", "name", nameV1),
			resource.TestCheckResourceAttr("sreagent_python_tool.test", "description", "Updated Terraform acceptance test Python tool."),
			resource.TestCheckResourceAttr("sreagent_python_tool.test", "timeout_seconds", "60"),
			resource.TestCheckResourceAttr("sreagent_python_tool.test", "auth_enabled", "true"),
			resource.TestCheckResourceAttr("sreagent_python_tool.test", "tool_mode", "Manual"),
			resource.TestCheckResourceAttr("sreagent_python_tool.test", "dependencies.#", "1"),
			resource.TestCheckTypeSetElemAttr("sreagent_python_tool.test", "dependencies.*", "requests>=2.31.0"),
			resource.TestCheckResourceAttr("sreagent_python_tool.test", "auth_scopes.#", "1"),
			resource.TestCheckTypeSetElemAttr("sreagent_python_tool.test", "auth_scopes.*", "https://management.azure.com/.default"),
			resource.TestCheckResourceAttr("sreagent_python_tool.test", "parameters.%", "2"),
			resource.TestCheckResourceAttr("sreagent_python_tool.test", "parameters.total.type", "integer"),
			resource.TestCheckResourceAttr("sreagent_python_tool.test", "parameters.total.required", "true"),
			resource.TestCheckResourceAttr("sreagent_python_tool.test", "parameters.errors.type", "integer"),
			resource.TestCheckResourceAttr("sreagent_python_tool.test", "parameters.errors.required", "true"),
			resource.TestCheckResourceAttr("data.sreagent_python_tool.read", "name", nameV1),
			resource.TestCheckResourceAttr("data.sreagent_python_tool.read", "timeout_seconds", "60"),
			resource.TestCheckResourceAttr("data.sreagent_python_tool.read", "auth_enabled", "true"),
			resource.TestCheckResourceAttr("data.sreagent_python_tool.read", "tool_mode", "Manual"),
			resource.TestCheckResourceAttr("data.sreagent_python_tool.read", "parameters.%", "2"),
		},
		ImportStateID:                        nameV1,
		ImportStateVerifyIdentifierAttribute: "name",
		ReplaceConfig:                        replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_python_tool.test", "name", nameV2),
			resource.TestCheckResourceAttr("sreagent_python_tool.test", "timeout_seconds", "120"),
			resource.TestCheckResourceAttr("sreagent_python_tool.test", "auth_enabled", "false"),
			resource.TestCheckResourceAttr("sreagent_python_tool.test", "tool_mode", "Auto"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			apiClient, err := newAccClient(ctx)
			if err != nil {
				return err
			}

			for _, name := range []string{nameV1, nameV2} {
				_, err := apiClient.GetTool(ctx, name)
				if err == nil {
					return fmt.Errorf("python tool %q still exists on the SRE Agent after destroy", name)
				}
				if !client.IsNotFound(err) {
					return fmt.Errorf("checking python tool %q after destroy: %w", name, err)
				}
			}
			return nil
		},
	})
}
