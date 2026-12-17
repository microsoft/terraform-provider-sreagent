// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package skill_test

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider"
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

func TestAcc_SkillResource_Lifecycle(t *testing.T) {
	suffix := fmt.Sprintf("%d", time.Now().UTC().UnixNano()%1_000_000_000)
	nameV1 := "tfacc-skill-" + suffix
	nameV2 := "tfacc-skill-v2-" + suffix

	createCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_skill" "test" {
  name          = %q
  description   = "Acceptance test skill created by Terraform."
  skill_content = "# Acceptance Skill\n\nInitial version."

  additional_files = {
    "references/notes.md" = "Initial acceptance notes."
  }
}
`, nameV1)

	updateCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_skill" "test" {
  name          = %q
  description   = "Acceptance test skill updated in place."
  skill_content = "# Acceptance Skill\n\nUpdated version."

  additional_files = {
    "references/notes.md" = "Updated acceptance notes."
  }
}

data "sreagent_skill" "read" {
  name       = sreagent_skill.test.name
  depends_on = [sreagent_skill.test]
}
`, nameV1)

	replaceCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_skill" "test" {
  name          = %q
  description   = "Acceptance test skill replaced via name change."
  skill_content = "# Acceptance Skill\n\nReplaced version."
}
`, nameV2)

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		IsAcceptance:             true,
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		ResourceAddress:          "sreagent_skill.test",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_skill.test", "name", nameV1),
			resource.TestCheckResourceAttr("sreagent_skill.test", "description", "Acceptance test skill created by Terraform."),
			resource.TestCheckResourceAttr("sreagent_skill.test", "additional_files.%", "1"),
			resource.TestCheckResourceAttr("sreagent_skill.test", "additional_files.references/notes.md", "Initial acceptance notes."),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_skill.test", "name", nameV1),
			resource.TestCheckResourceAttr("sreagent_skill.test", "description", "Acceptance test skill updated in place."),
			resource.TestCheckResourceAttr("sreagent_skill.test", "additional_files.%", "1"),
			resource.TestCheckResourceAttr("sreagent_skill.test", "additional_files.references/notes.md", "Updated acceptance notes."),
			resource.TestCheckResourceAttr("data.sreagent_skill.read", "name", nameV1),
			resource.TestCheckResourceAttr("data.sreagent_skill.read", "description", "Acceptance test skill updated in place."),
			resource.TestCheckResourceAttr("data.sreagent_skill.read", "additional_files.%", "1"),
			resource.TestCheckResourceAttr("data.sreagent_skill.read", "additional_files.references/notes.md", "Updated acceptance notes."),
		},
		ImportStateID:                        nameV1,
		ImportStateVerifyIdentifierAttribute: "name",
		ReplaceConfig:                        replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_skill.test", "name", nameV2),
			resource.TestCheckResourceAttr("sreagent_skill.test", "description", "Acceptance test skill replaced via name change."),
		},
	})
}
