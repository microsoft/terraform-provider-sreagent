// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package response_plan_test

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
	"github.com/microsoft/terraform-provider-sreagent/internal/services/response_plan"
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
	return providertest.AccProviderFactories(response_plan.NewResource, response_plan.NewDataSource)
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

type accPlatformContext struct {
	platform     string
	incidentType string
	owningTeamID string
	prioritiesV1 []string
	prioritiesV2 []string
}

// discoverAccPlatform inspects existing response plans on the target agent (read-only) so the
// acceptance test targets the agent's configured incident platform without hardcoding tenant data.
func discoverAccPlatform(t *testing.T) accPlatformContext {
	t.Helper()

	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	result := accPlatformContext{
		platform:     strings.TrimSpace(os.Getenv("SREAGENT_ACC_INCIDENT_PLATFORM")),
		incidentType: strings.TrimSpace(os.Getenv("SREAGENT_ACC_INCIDENT_TYPE")),
		owningTeamID: strings.TrimSpace(os.Getenv("SREAGENT_ACC_OWNING_TEAM_ID")),
	}

	if result.platform == "" {
		apiClient, err := newAccClient(ctx)
		if err == nil {
			if existing, listErr := apiClient.ListResponsePlans(ctx); listErr == nil {
				for _, plan := range existing {
					if plan.Properties.IncidentPlatform == "" {
						continue
					}
					result.platform = plan.Properties.IncidentPlatform
					if result.incidentType == "" {
						if len(plan.Properties.IncidentTypes) > 0 {
							result.incidentType = plan.Properties.IncidentTypes[0]
						} else if plan.Properties.IncidentType != nil {
							result.incidentType = *plan.Properties.IncidentType
						}
					}
					if result.owningTeamID == "" {
						if len(plan.Properties.OwningTeamIDs) > 0 {
							result.owningTeamID = plan.Properties.OwningTeamIDs[0]
						} else if plan.Properties.OwningTeamID != nil {
							result.owningTeamID = *plan.Properties.OwningTeamID
						}
					}
					break
				}
			}
		}
	}

	if result.platform == "" {
		result.platform = "AzMonitor"
	}

	switch result.platform {
	case "PagerDuty":
		result.prioritiesV1 = []string{"P1"}
		result.prioritiesV2 = []string{"P1", "P2"}
	default:
		result.prioritiesV1 = []string{"Sev1"}
		result.prioritiesV2 = []string{"Sev1", "Sev2"}
	}
	if v1 := strings.TrimSpace(os.Getenv("SREAGENT_ACC_PRIORITIES_V1")); v1 != "" {
		result.prioritiesV1 = splitCSV(v1)
	}
	if v2 := strings.TrimSpace(os.Getenv("SREAGENT_ACC_PRIORITIES_V2")); v2 != "" {
		result.prioritiesV2 = splitCSV(v2)
	}

	return result
}

func splitCSV(raw string) []string {
	parts := strings.Split(raw, ",")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if trimmed := strings.TrimSpace(p); trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func formatHCLStringSet(vals []string) string {
	quoted := make([]string, len(vals))
	for i, v := range vals {
		quoted[i] = fmt.Sprintf("%q", v)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

func formatPlatformRequiredAttrs(p accPlatformContext) string {
	var b strings.Builder
	if p.incidentType != "" {
		fmt.Fprintf(&b, "  incident_types    = [%q]\n", p.incidentType)
	}
	if p.owningTeamID != "" {
		fmt.Fprintf(&b, "  owning_team_ids   = [%q]\n", p.owningTeamID)
	}
	return b.String()
}

func TestAcc_ResponsePlanResource_Lifecycle(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("acceptance test skipped unless TF_ACC is set")
	}

	testAccPreCheck(t)
	plat := discoverAccPlatform(t)

	suffix := fmt.Sprintf("%d", time.Now().UTC().UnixNano()%1_000_000_000)
	nameV1 := "tfacc-plan-" + suffix
	nameV2 := "tfacc-plan-v2-" + suffix
	platformAttrs := formatPlatformRequiredAttrs(plat)

	// Keep test plans disabled with a unique title filter so they never match live incidents.
	createCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_response_plan" "test" {
  name              = %q
  display_name      = "Terraform Acceptance Plan"
  incident_platform = %q
  handling_agent    = "meta_agent"
  agent_mode        = "review"
  enabled           = false
  priorities        = %s
  title_contains    = "tfacc-nomatch-%s"
  title_not_contains = ["tfacc-ignore"]
  impacted_service  = "tfacc-service"
  alert_id          = "tfacc-alert-1"
%s}
`, nameV1, plat.platform, formatHCLStringSet(plat.prioritiesV1), suffix, platformAttrs)

	updateCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_response_plan" "test" {
  name                              = %q
  incident_platform                 = %q
  handling_agent                    = "meta_agent"
  agent_mode                        = "autonomous"
  enabled                           = false
  priorities                        = %s
  title_contains_all                = ["tfacc-nomatch-%s", "phase2"]
  title_contains_any                = ["canary", "staging"]
  merge_enabled                     = false
  merge_window_hours                = 6
  max_investigation_attempts        = 2
%s}

data "sreagent_response_plan" "read" {
  name       = sreagent_response_plan.test.name
  depends_on = [sreagent_response_plan.test]
}
`, nameV1, plat.platform, formatHCLStringSet(plat.prioritiesV2), suffix, platformAttrs)

	replaceCfg := fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_response_plan" "test" {
  name              = %q
  incident_platform = %q
  handling_agent    = "meta_agent"
  agent_mode        = "review"
  enabled           = false
  title_contains    = "tfacc-nomatch-v2-%s"
%s}
`, nameV2, plat.platform, suffix, platformAttrs)

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		IsAcceptance:             true,
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProviderFactories(),
		ResourceAddress:          "sreagent_response_plan.test",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "name", nameV1),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "display_name", "Terraform Acceptance Plan"),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "incident_platform", plat.platform),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "handling_agent", "meta_agent"),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "agent_mode", "review"),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "enabled", "false"),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "title_contains", "tfacc-nomatch-"+suffix),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "title_not_contains.#", "1"),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "impacted_service", "tfacc-service"),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "alert_id", "tfacc-alert-1"),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "merge_enabled", "true"),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "merge_window_hours", "3"),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "max_investigation_attempts", "3"),
			resource.TestCheckResourceAttrSet("sreagent_response_plan.test", "created_at"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "name", nameV1),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "display_name", nameV1),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "agent_mode", "autonomous"),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "enabled", "false"),
			resource.TestCheckNoResourceAttr("sreagent_response_plan.test", "title_contains"),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "title_contains_all.#", "2"),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "title_contains_any.#", "2"),
			resource.TestCheckNoResourceAttr("sreagent_response_plan.test", "title_not_contains.#"),
			resource.TestCheckNoResourceAttr("sreagent_response_plan.test", "impacted_service"),
			resource.TestCheckNoResourceAttr("sreagent_response_plan.test", "alert_id"),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "merge_enabled", "false"),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "merge_window_hours", "6"),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "max_investigation_attempts", "2"),
			resource.TestCheckResourceAttr("data.sreagent_response_plan.read", "name", nameV1),
			resource.TestCheckResourceAttr("data.sreagent_response_plan.read", "agent_mode", "autonomous"),
			resource.TestCheckResourceAttr("data.sreagent_response_plan.read", "merge_window_hours", "6"),
			resource.TestCheckResourceAttrSet("data.sreagent_response_plan.read", "created_at"),
		},
		ImportStateID:                        nameV1,
		ImportStateVerifyIdentifierAttribute: "name",
		ReplaceConfig:                        replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "name", nameV2),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "agent_mode", "review"),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "enabled", "false"),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "merge_enabled", "true"),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "merge_window_hours", "3"),
			resource.TestCheckResourceAttr("sreagent_response_plan.test", "max_investigation_attempts", "3"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()

			apiClient, err := newAccClient(ctx)
			if err != nil {
				return err
			}

			for _, name := range []string{nameV1, nameV2} {
				_, err := apiClient.GetResponsePlan(ctx, name)
				if err == nil {
					return fmt.Errorf("response plan %q still exists on the SRE Agent after destroy", name)
				}
				if !client.IsNotFound(err) {
					return fmt.Errorf("checking response plan %q after destroy: %w", name, err)
				}
			}
			return nil
		},
	})
}

func TestAcc_ResponsePlanResource_ServiceNowFilters(t *testing.T) {
	if os.Getenv(resource.EnvTfAcc) == "" {
		t.Skip("acceptance test skipped unless TF_ACC is set")
	}

	testAccPreCheck(t)
	if discoverAccPlatform(t).platform != "ServiceNow" {
		t.Skip("set SREAGENT_ACC_INCIDENT_PLATFORM=ServiceNow and target an agent that uses ServiceNow")
	}

	const address = "sreagent_response_plan.servicenow"
	name := fmt.Sprintf("tfacc-servicenow-%d", time.Now().UTC().UnixNano()%1_000_000_000)
	config := func(serviceNow string) string {
		return fmt.Sprintf(`
provider "sreagent" {}

resource "sreagent_response_plan" "servicenow" {
  name              = %q
  incident_platform = "ServiceNow"
  handling_agent    = "meta_agent"
  enabled           = false
  title_contains    = "tfacc-nomatch"
  %s
}
`, name, serviceNow)
	}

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
			if _, err := apiClient.GetResponsePlan(ctx, name); !client.IsNotFound(err) {
				return fmt.Errorf("expected response plan %q to be deleted, got: %v", name, err)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: config(`service_now = {
    assignment_groups = ["tfacc-group-b", "tfacc-group-a"]
    state             = "1"
    category          = "network"
    caller_id         = "tfacc-caller"
    custom_fields     = { u_tfacc_region = "west", u_tfacc_app = "checkout" }
  }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(address, "service_now.assignment_groups.#", "2"),
					resource.TestCheckResourceAttr(address, "service_now.custom_fields.u_tfacc_region", "west"),
					resource.TestCheckNoResourceAttr(address, "impacted_service"),
				),
			},
			{
				ResourceName:                         address,
				ImportState:                          true,
				ImportStateId:                        name,
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "name",
			},
			{
				Config: config(`service_now = { urgency = "1" }`),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr(address, "service_now.assignment_groups.#"),
					resource.TestCheckResourceAttr(address, "service_now.urgency", "1"),
					resource.TestCheckNoResourceAttr(address, "impacted_service"),
				),
			},
			{
				Config: config(""),
				Check:  resource.TestCheckNoResourceAttr(address, "service_now.%"),
			},
		},
	})
}
