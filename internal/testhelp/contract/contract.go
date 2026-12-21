// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package contract provides reusable Terraform lifecycle test helpers.
package contract

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
)

// LifecycleConfig defines a reusable Terraform lifecycle contract suite that runs
// either as a mock-HTTP UnitTest or as a live Acceptance Test (TF_ACC=1).
type LifecycleConfig struct {
	IsAcceptance                         bool
	PreCheck                             func()
	ProtoV6ProviderFactories             map[string]func() (tfprotov6.ProviderServer, error)
	CheckDestroy                         resource.TestCheckFunc
	ResourceAddress                      string
	CreateConfig                         string
	CreateChecks                         []resource.TestCheckFunc
	UpdateConfig                         string
	UpdateChecks                         []resource.TestCheckFunc
	ImportStateID                        string
	ImportStateVerifyIdentifierAttribute string
	ImportStateVerifyIgnore              []string
	SkipImport                           bool
	MutateOutOfBand                      func()
	DeleteOutOfBand                      func()
	ReplaceConfig                        string
	ReplaceChecks                        []resource.TestCheckFunc
}

// RunLifecycleContract runs Create, Update, Import, out-of-band drift,
// out-of-band 404 delete recovery, and Replace steps. Every Config step
// already fails on a non-empty post-apply plan (both with and without refresh),
// so the contract does not add separate empty re-plan steps.
func RunLifecycleContract(t *testing.T, cfg LifecycleConfig) {
	t.Helper()

	steps := []resource.TestStep{
		{
			Config: cfg.CreateConfig,
			Check:  resource.ComposeAggregateTestCheckFunc(cfg.CreateChecks...),
		},
	}

	activeConfig := cfg.CreateConfig
	activeChecks := cfg.CreateChecks
	if cfg.UpdateConfig != "" {
		steps = append(steps,
			ExpectActionStep(cfg.UpdateConfig, cfg.ResourceAddress, plancheck.ResourceActionUpdate, cfg.UpdateChecks...),
		)
		activeConfig = cfg.UpdateConfig
		activeChecks = cfg.UpdateChecks
	}

	if !cfg.SkipImport {
		steps = append(steps, resource.TestStep{
			ResourceName:                         cfg.ResourceAddress,
			ImportState:                          true,
			ImportStateId:                        cfg.ImportStateID,
			ImportStateVerify:                    true,
			ImportStateVerifyIdentifierAttribute: cfg.ImportStateVerifyIdentifierAttribute,
			ImportStateVerifyIgnore:              cfg.ImportStateVerifyIgnore,
		})
	}

	if cfg.MutateOutOfBand != nil {
		steps = append(steps,
			resource.TestStep{
				PreConfig: cfg.MutateOutOfBand,
				Config:    activeConfig,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(cfg.ResourceAddress, plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(activeChecks...),
			},
		)
	}

	if cfg.DeleteOutOfBand != nil {
		steps = append(steps,
			resource.TestStep{
				PreConfig: cfg.DeleteOutOfBand,
				Config:    activeConfig,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(cfg.ResourceAddress, plancheck.ResourceActionCreate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(activeChecks...),
			},
		)
	}

	if cfg.ReplaceConfig != "" {
		steps = append(steps,
			ExpectActionStep(cfg.ReplaceConfig, cfg.ResourceAddress, plancheck.ResourceActionReplace, cfg.ReplaceChecks...),
		)
	}

	tc := resource.TestCase{
		PreCheck:                 cfg.PreCheck,
		ProtoV6ProviderFactories: cfg.ProtoV6ProviderFactories,
		CheckDestroy:             cfg.CheckDestroy,
		Steps:                    steps,
	}

	// Acceptance objects carry random names, so live lifecycle tests run in
	// parallel. Tests of agent-wide state must not use this contract.
	if cfg.IsAcceptance {
		resource.ParallelTest(t, tc)
		return
	}
	resource.UnitTest(t, tc)
}

// EmptyPlanStep returns a step verifying zero drift against config.
//
// terraform-plugin-testing already runs a non-refresh plan and a refresh plan
// after every Config step and fails if either is non-empty, so repeating the
// previous step's config adds no coverage. Use EmptyPlanStep only when it adds
// a check: a different but equivalent config, or after a step that skips the
// post-apply plan check (ImportState with ImportStatePersist, PlanOnly,
// ExpectNonEmptyPlan, or ExpectError).
func EmptyPlanStep(config string) resource.TestStep {
	return resource.TestStep{
		Config: config,
		ConfigPlanChecks: resource.ConfigPlanChecks{
			PreApply: []plancheck.PlanCheck{
				plancheck.ExpectEmptyPlan(),
			},
		},
	}
}

// ExpectActionStep returns a step asserting a Terraform plan action before apply.
func ExpectActionStep(config, resourceAddress string, action plancheck.ResourceActionType, checks ...resource.TestCheckFunc) resource.TestStep {
	return resource.TestStep{
		Config: config,
		ConfigPlanChecks: resource.ConfigPlanChecks{
			PreApply: []plancheck.PlanCheck{
				plancheck.ExpectResourceAction(resourceAddress, action),
			},
		},
		Check: resource.ComposeAggregateTestCheckFunc(checks...),
	}
}

// ExpectErrorStep returns a step asserting an error matching pattern.
func ExpectErrorStep(config string, pattern *regexp.Regexp) resource.TestStep {
	return resource.TestStep{
		Config:      config,
		ExpectError: pattern,
	}
}
