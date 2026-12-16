// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package azure_devops_auth_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

type mockAzureDevOpsAuthServer struct {
	mu            sync.Mutex
	orgs          map[string]map[string]any
	storedPats    map[string]string
	expiresOnFunc func(authType, pat string) any
	putCalls      atomic.Int32
	deleteCalls   atomic.Int32
	returnHTML    atomic.Bool
	server        *httptest.Server
}

func newMockAzureDevOpsAuthServer(t *testing.T) *mockAzureDevOpsAuthServer {
	t.Helper()
	m := &mockAzureDevOpsAuthServer{
		orgs:       make(map[string]map[string]any),
		storedPats: make(map[string]string),
	}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockAzureDevOpsAuthServer) handle(w http.ResponseWriter, r *http.Request) {
	if m.returnHTML.Load() {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("<!DOCTYPE html><html><body>Not Found</body></html>"))
		return
	}

	const prefix = "/api/v2/azuredevops/orgs"
	if r.URL.Path == prefix {
		switch r.Method {
		case http.MethodGet:
			m.mu.Lock()
			items := make([]map[string]any, 0, len(m.orgs))
			for _, v := range m.orgs {
				items = append(items, v)
			}
			m.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"values": items})
			return
		case http.MethodDelete:
			org := r.URL.Query().Get("org")
			m.deleteCalls.Add(1)
			m.mu.Lock()
			delete(m.orgs, org)
			delete(m.storedPats, org)
			m.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"deleted":true,"success":true}`))
			return
		}
	}

	if !strings.HasPrefix(r.URL.Path, prefix+"/") {
		http.NotFound(w, r)
		return
	}
	org := strings.TrimPrefix(r.URL.Path, prefix+"/")

	switch r.Method {
	case http.MethodGet:
		m.mu.Lock()
		view, ok := m.orgs[org]
		m.mu.Unlock()
		if !ok {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"message":"No Azure DevOps auth configured","success":false}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(view)

	case http.MethodPut:
		m.putCalls.Add(1)
		var req map[string]any
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		patVal, _ := req["pat"].(string)
		var expiresOn any
		if m.expiresOnFunc != nil {
			authType, _ := req["authType"].(string)
			expiresOn = m.expiresOnFunc(authType, patVal)
		}
		view := map[string]any{
			"name":              strings.ToLower(org),
			"authType":          req["authType"],
			"identity":          req["identity"],
			"federatedClientId": req["federatedClientId"],
			"federatedTenantId": req["federatedTenantId"],
			"expiresOn":         expiresOn,
			"isHealthy":         true,
			"lastError":         nil,
			"lastCheckedAt":     "2026-12-15T20:00:00Z",
			"scope":             map[string]any{"organizationName": strings.ToLower(org)},
		}
		m.mu.Lock()
		m.orgs[org] = view
		if patVal != "" {
			m.storedPats[org] = patVal
		} else {
			delete(m.storedPats, org)
		}
		m.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"message":"Configured","success":true}`))

	case http.MethodDelete:
		m.deleteCalls.Add(1)
		m.mu.Lock()
		delete(m.orgs, org)
		delete(m.storedPats, org)
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"deleted":true,"success":true}`))

	default:
		http.NotFound(w, r)
	}
}

func assertNoSecretInState(forbidden ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		raw, err := json.Marshal(s)
		if err != nil {
			return fmt.Errorf("marshaling state: %w", err)
		}
		text := string(raw)
		for _, secret := range forbidden {
			if strings.Contains(text, secret) {
				return fmt.Errorf("write-only secret leaked into Terraform state")
			}
		}
		return nil
	}
}

func TestUnit_AzureDevOpsAuthResource_WriteOnlyPatAndManagedIdentityLifecycle(t *testing.T) {
	t.Parallel()
	mock := newMockAzureDevOpsAuthServer(t)

	const (
		patV1  = "ado_unit_test_secret_alpha_001"
		patV2  = "ado_unit_test_secret_beta_002"
		uami   = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/contoso-rg/providers/Microsoft.ManagedIdentity/userAssignedIdentities/ado-reader"
		fedCID = "11111111-2222-3333-4444-555555555555"
		fedTID = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
	)

	patV1Cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_azure_devops_auth" "test" {
  name           = "contoso"
  auth_type      = "Pat"
  pat_wo         = %q
  pat_wo_version = 1
}
`, mock.server.URL, patV1)

	patV2Cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_azure_devops_auth" "test" {
  name           = "contoso"
  auth_type      = "Pat"
  pat_wo         = %q
  pat_wo_version = 2
}
`, mock.server.URL, patV2)

	miCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_azure_devops_auth" "test" {
  name                = "contoso"
  auth_type           = "ManagedIdentity"
  identity            = %q
  federated_client_id = %q
  federated_tenant_id = %q
}

data "sreagent_azure_devops_auth" "read" {
  name       = sreagent_azure_devops_auth.test.name
  depends_on = [sreagent_azure_devops_auth.test]
}

data "sreagent_azure_devops_auths" "list" {
  depends_on = [sreagent_azure_devops_auth.test]
}
`, mock.server.URL, uami, fedCID, fedTID)

	replaceCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_azure_devops_auth" "test" {
  name      = "fabrikam"
  auth_type = "ManagedIdentity"
  identity  = "system"
}
`, mock.server.URL)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(),
		CheckDestroy: func(_ *terraform.State) error {
			mock.mu.Lock()
			defer mock.mu.Unlock()
			if len(mock.orgs) != 0 {
				return fmt.Errorf("expected 0 remaining ADO orgs after destroy, got %d", len(mock.orgs))
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: patV1Cfg,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("sreagent_azure_devops_auth.test", tfjsonpath.New("pat_wo"), knownvalue.Null()),
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "name", "contoso"),
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "auth_type", "Pat"),
					resource.TestCheckNoResourceAttr("sreagent_azure_devops_auth.test", "pat_wo"),
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "pat_wo_version", "1"),
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "organization_name", "contoso"),
					assertNoSecretInState(patV1, patV2),
					func(_ *terraform.State) error {
						mock.mu.Lock()
						defer mock.mu.Unlock()
						if mock.storedPats["contoso"] != patV1 {
							return fmt.Errorf("expected server to receive PAT v1")
						}
						return nil
					},
				),
			},
			contract.EmptyPlanStep(patV1Cfg),
			{
				Config: patV2Cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_azure_devops_auth.test", plancheck.ResourceActionUpdate),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("sreagent_azure_devops_auth.test", tfjsonpath.New("pat_wo"), knownvalue.Null()),
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("sreagent_azure_devops_auth.test", "pat_wo"),
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "pat_wo_version", "2"),
					assertNoSecretInState(patV1, patV2),
					func(_ *terraform.State) error {
						mock.mu.Lock()
						defer mock.mu.Unlock()
						if mock.storedPats["contoso"] != patV2 {
							return fmt.Errorf("expected server to receive rotated PAT v2")
						}
						return nil
					},
				),
			},
			contract.EmptyPlanStep(patV2Cfg),
			{
				Config: miCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_azure_devops_auth.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "auth_type", "ManagedIdentity"),
					resource.TestCheckNoResourceAttr("sreagent_azure_devops_auth.test", "pat_wo"),
					resource.TestCheckNoResourceAttr("sreagent_azure_devops_auth.test", "pat_wo_version"),
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "identity", uami),
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "federated_client_id", fedCID),
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "federated_tenant_id", fedTID),
					resource.TestCheckResourceAttr("data.sreagent_azure_devops_auth.read", "auth_type", "ManagedIdentity"),
					resource.TestCheckResourceAttr("data.sreagent_azure_devops_auth.read", "is_healthy", "true"),
					resource.TestCheckResourceAttr("data.sreagent_azure_devops_auths.list", "azure_devops_auths.#", "1"),
					assertNoSecretInState(patV1, patV2),
				),
			},
			contract.EmptyPlanStep(miCfg),
			{
				ResourceName:                         "sreagent_azure_devops_auth.test",
				ImportState:                          true,
				ImportStateId:                        "contoso",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "name",
			},
			{
				PreConfig: func() {
					mock.mu.Lock()
					defer mock.mu.Unlock()
					mock.orgs["contoso"]["identity"] = "system"
				},
				Config: miCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_azure_devops_auth.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "identity", uami),
			},
			{
				PreConfig: func() {
					mock.mu.Lock()
					defer mock.mu.Unlock()
					delete(mock.orgs, "contoso")
				},
				Config: miCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_azure_devops_auth.test", plancheck.ResourceActionCreate),
					},
				},
				Check: resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "name", "contoso"),
			},
			{
				Config: replaceCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_azure_devops_auth.test", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "name", "fabrikam"),
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "organization_name", "fabrikam"),
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.test", "identity", "system"),
				),
			},
			contract.EmptyPlanStep(replaceCfg),
		},
	})
}

func TestUnit_AzureDevOpsAuthResource_PreFlightHTMLAndExternalOwnership(t *testing.T) {
	t.Parallel()
	mock := newMockAzureDevOpsAuthServer(t)

	mock.mu.Lock()
	mock.orgs["existing-org"] = map[string]any{
		"name":     "existing-org",
		"authType": "OAuth",
		"scope":    map[string]any{"organizationName": "existing-org"},
	}
	mock.mu.Unlock()

	dupCfg := fmt.Sprintf(`
provider "sreagent" { endpoint = %q }
resource "sreagent_azure_devops_auth" "dup" {
  name      = "existing-org"
  auth_type = "ManagedIdentity"
  identity  = "system"
}
`, mock.server.URL)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(),
		Steps: []resource.TestStep{
			contract.ExpectErrorStep(dupCfg, regexp.MustCompile(`Azure DevOps Auth Already Exists`)),
		},
	})
	if mock.putCalls.Load() != 0 {
		t.Fatalf("expected 0 PUT calls on duplicate Create, got %d", mock.putCalls.Load())
	}

	extCfg := fmt.Sprintf(`
provider "sreagent" { endpoint = %q }
resource "sreagent_azure_devops_auth" "ext" {
  name      = "contoso"
  auth_type = "ManagedIdentity"
  identity  = "system"
}
`, mock.server.URL)

	extUpdatedCfg := fmt.Sprintf(`
provider "sreagent" { endpoint = %q }
resource "sreagent_azure_devops_auth" "ext" {
  name                = "contoso"
  auth_type           = "ManagedIdentity"
  identity            = "system"
  federated_client_id = "11111111-2222-3333-4444-555555555555"
  federated_tenant_id = "aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee"
}
`, mock.server.URL)

	var deleteCallsBeforeDestroy int32
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: extCfg,
				Check:  resource.TestCheckResourceAttr("sreagent_azure_devops_auth.ext", "name", "contoso"),
			},
			{
				PreConfig:   func() { mock.returnHTML.Store(true) },
				Config:      extCfg,
				ExpectError: regexp.MustCompile(`route unavailable|returned HTML`),
			},
			{
				PreConfig: func() {
					mock.returnHTML.Store(false)
					mock.mu.Lock()
					mock.orgs["contoso"]["sourcePluginInstallation"] = "contoso/plugin@1.0.0"
					mock.mu.Unlock()
					deleteCallsBeforeDestroy = mock.deleteCalls.Load()
				},
				Config:      extUpdatedCfg,
				ExpectError: regexp.MustCompile(`Externally Managed`),
			},
			{
				Config:  fmt.Sprintf("provider \"sreagent\" {\n  endpoint = %q\n}\n", mock.server.URL),
				Destroy: false,
			},
		},
	})
	if mock.deleteCalls.Load() != deleteCallsBeforeDestroy {
		t.Fatalf("expected destroy of externally owned resource to skip remote DELETE")
	}
}

func TestUnit_AzureDevOpsAuthResource_ValidationErrors(t *testing.T) {
	t.Parallel()
	mock := newMockAzureDevOpsAuthServer(t)

	cases := []struct {
		name    string
		config  string
		wantErr string
	}{
		{
			name: "mismatched organization_name",
			config: fmt.Sprintf(`
provider "sreagent" { endpoint = %q }
resource "sreagent_azure_devops_auth" "bad" {
  name              = "contoso"
  auth_type         = "ManagedIdentity"
  identity          = "system"
  organization_name = "other"
}`, mock.server.URL),
			wantErr: `Azure DevOps Organization Name Mismatch`,
		},
		{
			name: "unpaired federated_client_id",
			config: fmt.Sprintf(`
provider "sreagent" { endpoint = %q }
resource "sreagent_azure_devops_auth" "bad" {
  name                = "contoso"
  auth_type           = "ManagedIdentity"
  identity            = "system"
  federated_client_id = "11111111-2222-3333-4444-555555555555"
}`, mock.server.URL),
			wantErr: `federated_tenant_id`,
		},
		{
			name: "managed identity with pat_wo rejected",
			config: fmt.Sprintf(`
provider "sreagent" { endpoint = %q }
resource "sreagent_azure_devops_auth" "bad" {
  name           = "contoso"
  auth_type      = "ManagedIdentity"
  identity       = "system"
  pat_wo         = "ado_pat"
  pat_wo_version = 1
}`, mock.server.URL),
			wantErr: `Invalid Attribute for ManagedIdentity Authentication`,
		},
		{
			name: "pat without pat_wo_version rejected",
			config: fmt.Sprintf(`
provider "sreagent" { endpoint = %q }
resource "sreagent_azure_devops_auth" "bad" {
  name      = "contoso"
  auth_type = "Pat"
  pat_wo    = "ado_pat"
}`, mock.server.URL),
			wantErr: `pat_wo_version`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: providertest.ProviderFactories(),
				Steps: []resource.TestStep{
					contract.ExpectErrorStep(tc.config, regexp.MustCompile(tc.wantErr)),
				},
			})
		})
	}
}

func TestUnit_AzureDevOpsAuthResource_ExpiresOnChangesOnRotationAndAuthSwitch(t *testing.T) {
	t.Parallel()
	mock := newMockAzureDevOpsAuthServer(t)

	const (
		patV1 = "ado_exp_secret_001"
		patV2 = "ado_exp_secret_002"
		patV3 = "ado_exp_secret_003"
		expV1 = "2027-02-01T00:00:00Z"
		expV2 = "2027-08-01T00:00:00Z"
		expV3 = "2028-02-01T00:00:00Z"
	)

	mock.expiresOnFunc = func(authType, pat string) any {
		if authType != "Pat" {
			return nil
		}
		switch pat {
		case patV1:
			return expV1
		case patV2:
			return expV2
		case patV3:
			return expV3
		default:
			return nil
		}
	}

	patV1Cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_azure_devops_auth" "rot" {
  name           = "contoso"
  auth_type      = "Pat"
  pat_wo         = %q
  pat_wo_version = 1
}
`, mock.server.URL, patV1)

	patV2Cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_azure_devops_auth" "rot" {
  name           = "contoso"
  auth_type      = "Pat"
  pat_wo         = %q
  pat_wo_version = 2
}
`, mock.server.URL, patV2)

	miCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_azure_devops_auth" "rot" {
  name      = "contoso"
  auth_type = "ManagedIdentity"
  identity  = "system"
}
`, mock.server.URL)

	patV3Cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_azure_devops_auth" "rot" {
  name           = "contoso"
  auth_type      = "Pat"
  pat_wo         = %q
  pat_wo_version = 3
}
`, mock.server.URL, patV3)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: patV1Cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.rot", "expires_on", expV1),
					assertNoSecretInState(patV1, patV2, patV3),
				),
			},
			contract.EmptyPlanStep(patV1Cfg),
			// Rotate PAT (pat_wo_version 1 -> 2) with a new server-returned expires_on.
			{
				Config: patV2Cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_azure_devops_auth.rot", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.rot", "pat_wo_version", "2"),
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.rot", "expires_on", expV2),
					assertNoSecretInState(patV1, patV2, patV3),
				),
			},
			contract.EmptyPlanStep(patV2Cfg),
			// Switch auth_type Pat -> ManagedIdentity where expires_on transitions from timestamp to null.
			{
				Config: miCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_azure_devops_auth.rot", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.rot", "auth_type", "ManagedIdentity"),
					resource.TestCheckNoResourceAttr("sreagent_azure_devops_auth.rot", "expires_on"),
				),
			},
			contract.EmptyPlanStep(miCfg),
			// Switch auth_type ManagedIdentity -> Pat where expires_on transitions from null to a new timestamp.
			{
				Config: patV3Cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_azure_devops_auth.rot", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.rot", "auth_type", "Pat"),
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.rot", "pat_wo_version", "3"),
					resource.TestCheckResourceAttr("sreagent_azure_devops_auth.rot", "expires_on", expV3),
					assertNoSecretInState(patV1, patV2, patV3),
				),
			},
			contract.EmptyPlanStep(patV3Cfg),
		},
	})
}
