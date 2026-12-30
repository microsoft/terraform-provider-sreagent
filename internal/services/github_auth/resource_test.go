// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package github_auth_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	tfresource "github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/github_auth"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

type mockGitHubAuthServer struct {
	mu            sync.Mutex
	auths         map[string]map[string]any
	storedPats    map[string]string
	lastPutProps  map[string]any
	expiresOnFunc func(authType, pat string) any
	putCalls      atomic.Int32
	deleteCalls   atomic.Int32
	returnHTML    atomic.Bool
	server        *httptest.Server
}

func newMockGitHubAuthServer(t *testing.T) *mockGitHubAuthServer {
	t.Helper()
	m := &mockGitHubAuthServer{
		auths:      make(map[string]map[string]any),
		storedPats: make(map[string]string),
	}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockGitHubAuthServer) handle(w http.ResponseWriter, r *http.Request) {
	if m.returnHTML.Load() {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte("<!DOCTYPE html><html><body>Not Found</body></html>"))
		return
	}

	const prefix = "/api/v2/extendedAgent/githubAuths"
	if r.URL.Path == prefix && r.Method == http.MethodGet {
		m.mu.Lock()
		items := make([]map[string]any, 0, len(m.auths))
		for _, v := range m.auths {
			items = append(items, v)
		}
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"value": items, "nextLink": nil})
		return
	}

	if !strings.HasPrefix(r.URL.Path, prefix+"/") {
		http.NotFound(w, r)
		return
	}

	rawName := strings.TrimPrefix(r.URL.Path, prefix+"/")
	name, err := url.PathUnescape(rawName)
	if err != nil {
		name = rawName
	}

	switch r.Method {
	case http.MethodGet:
		m.mu.Lock()
		env, ok := m.auths[name]
		m.mu.Unlock()
		if !ok {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(env)

	case http.MethodPut:
		m.putCalls.Add(1)
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		inProps, _ := body["properties"].(map[string]any)
		putCopy := make(map[string]any, len(inProps))
		respProps := make(map[string]any, len(inProps)+4)
		var patVal string
		for k, v := range inProps {
			putCopy[k] = v
			if k == "pat" {
				patVal, _ = v.(string)
				continue
			}
			respProps[k] = v
		}
		respProps["name"] = strings.ReplaceAll(strings.Split(name, "|")[0], "_", ".")
		respProps["isHealthy"] = true
		respProps["lastCheckedAt"] = "2026-12-15T20:00:00Z"
		if m.expiresOnFunc != nil {
			authType, _ := inProps["authType"].(string)
			respProps["expiresOn"] = m.expiresOnFunc(authType, patVal)
		}

		env := map[string]any{
			"name":       name,
			"type":       "GitHubAuth",
			"properties": respProps,
		}
		m.mu.Lock()
		m.lastPutProps = putCopy
		m.auths[name] = env
		if patVal != "" {
			m.storedPats[name] = patVal
		} else {
			delete(m.storedPats, name)
		}
		m.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(env)

	case http.MethodDelete:
		m.deleteCalls.Add(1)
		m.mu.Lock()
		delete(m.auths, name)
		delete(m.storedPats, name)
		m.mu.Unlock()
		w.WriteHeader(http.StatusNoContent)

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

func TestUnit_GitHubAuthResource_WriteOnlyPatAndAppLifecycle(t *testing.T) {
	t.Parallel()
	mock := newMockGitHubAuthServer(t)

	const (
		patV1 = "ghp_unit_test_secret_alpha_001"
		patV2 = "ghp_unit_test_secret_beta_002"
		keyV1 = "https://contoso-kv.vault.azure.net/keys/gh-app-key-1"
		keyV2 = "https://contoso-kv.vault.azure.net/keys/gh-app-key-2"
		uami  = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/contoso-rg/providers/Microsoft.ManagedIdentity/userAssignedIdentities/kv-reader"
	)

	patV1Cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_github_auth" "test" {
  name           = "github_com|contoso"
  auth_type      = "Pat"
  pat_wo         = %q
  pat_wo_version = 1

  scope = {
    github_domain        = "github.com"
    organization_or_user = "contoso"
  }
}
`, mock.server.URL, patV1)

	patV2Cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_github_auth" "test" {
  name           = "github_com|contoso"
  auth_type      = "Pat"
  pat_wo         = %q
  pat_wo_version = 2

  scope = {
    github_domain        = "github.com"
    organization_or_user = "contoso"
  }
}
`, mock.server.URL, patV2)

	appCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_github_auth" "test" {
  name                          = "github_com|contoso"
  auth_type                     = "GitHubApp"
  client_id                     = "Iv1.0123456789abcdef"
  private_key_secret_uri        = %q
  key_vault_managed_identity_id = %q
}

data "sreagent_github_auth" "read" {
  name       = sreagent_github_auth.test.name
  depends_on = [sreagent_github_auth.test]
}
`, mock.server.URL, keyV1, uami)

	replaceCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_github_auth" "test" {
  name                   = "contoso_ghe_com|ops-team|service.app"
  auth_type              = "GitHubApp"
  client_id              = "Iv1.fedcba9876543210"
  private_key_secret_uri = %q
}
`, mock.server.URL, keyV2)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(github_auth.NewResource, github_auth.NewDataSource),
		CheckDestroy: func(_ *terraform.State) error {
			mock.mu.Lock()
			defer mock.mu.Unlock()
			if len(mock.auths) != 0 {
				return fmt.Errorf("expected 0 remaining github auths after destroy, got %d", len(mock.auths))
			}
			return nil
		},
		Steps: []resource.TestStep{
			// Step 1: Create with write-only PAT v1 and prove pat_wo is null in state.
			{
				Config: patV1Cfg,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("sreagent_github_auth.test", tfjsonpath.New("pat_wo"), statecheckNullString()),
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_github_auth.test", "name", "github_com|contoso"),
					resource.TestCheckResourceAttr("sreagent_github_auth.test", "auth_type", "Pat"),
					resource.TestCheckNoResourceAttr("sreagent_github_auth.test", "pat_wo"),
					resource.TestCheckResourceAttr("sreagent_github_auth.test", "pat_wo_version", "1"),
					resource.TestCheckResourceAttr("sreagent_github_auth.test", "scope.github_domain", "github.com"),
					resource.TestCheckResourceAttr("sreagent_github_auth.test", "scope.organization_or_user", "contoso"),
					assertNoSecretInState(patV1, patV2),
					func(_ *terraform.State) error {
						mock.mu.Lock()
						defer mock.mu.Unlock()
						if mock.storedPats["github_com|contoso"] != patV1 {
							return fmt.Errorf("expected server to receive PAT v1")
						}
						return nil
					},
				),
			},
			// Step 2: Rotate PAT by bumping pat_wo_version 1 -> 2.
			{
				Config: patV2Cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_github_auth.test", plancheck.ResourceActionUpdate),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("sreagent_github_auth.test", tfjsonpath.New("pat_wo"), statecheckNullString()),
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("sreagent_github_auth.test", "pat_wo"),
					resource.TestCheckResourceAttr("sreagent_github_auth.test", "pat_wo_version", "2"),
					assertNoSecretInState(patV1, patV2),
					func(_ *terraform.State) error {
						mock.mu.Lock()
						defer mock.mu.Unlock()
						if mock.storedPats["github_com|contoso"] != patV2 {
							return fmt.Errorf("expected server to receive rotated PAT v2")
						}
						return nil
					},
				),
			},
			// Step 3: Switch in-place to GitHubApp and verify data source.
			{
				Config: appCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_github_auth.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_github_auth.test", "auth_type", "GitHubApp"),
					resource.TestCheckNoResourceAttr("sreagent_github_auth.test", "pat_wo"),
					resource.TestCheckNoResourceAttr("sreagent_github_auth.test", "pat_wo_version"),
					resource.TestCheckResourceAttr("sreagent_github_auth.test", "client_id", "Iv1.0123456789abcdef"),
					resource.TestCheckResourceAttr("sreagent_github_auth.test", "private_key_secret_uri", keyV1),
					resource.TestCheckResourceAttr("sreagent_github_auth.test", "key_vault_managed_identity_id", uami),
					resource.TestCheckResourceAttr("sreagent_github_auth.test", "scope.github_domain", "github.com"),
					resource.TestCheckResourceAttr("sreagent_github_auth.test", "scope.organization_or_user", "contoso"),
					resource.TestCheckResourceAttr("data.sreagent_github_auth.read", "name", "github_com|contoso"),
					resource.TestCheckResourceAttr("data.sreagent_github_auth.read", "auth_type", "GitHubApp"),
					resource.TestCheckResourceAttr("data.sreagent_github_auth.read", "is_healthy", "true"),
					assertNoSecretInState(patV1, patV2),
				),
			},
			// Step 4: ImportStateVerify on GitHubApp config (zero ignored fields).
			{
				ResourceName:                         "sreagent_github_auth.test",
				ImportState:                          true,
				ImportStateId:                        "github_com|contoso",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "name",
			},
			// Step 5: Out-of-band drift reconciliation.
			{
				PreConfig: func() {
					mock.mu.Lock()
					defer mock.mu.Unlock()
					props := mock.auths["github_com|contoso"]["properties"].(map[string]any)
					props["clientId"] = "Iv1.drifted"
				},
				Config: appCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_github_auth.test", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.TestCheckResourceAttr("sreagent_github_auth.test", "client_id", "Iv1.0123456789abcdef"),
			},
			// Step 6: Out-of-band 404 delete recovery.
			{
				PreConfig: func() {
					mock.mu.Lock()
					defer mock.mu.Unlock()
					delete(mock.auths, "github_com|contoso")
				},
				Config: appCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_github_auth.test", plancheck.ResourceActionCreate),
					},
				},
				Check: resource.TestCheckResourceAttr("sreagent_github_auth.test", "name", "github_com|contoso"),
			},
			// Step 7: Replace when immutable name changes.
			{
				Config: replaceCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_github_auth.test", plancheck.ResourceActionReplace),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_github_auth.test", "name", "contoso_ghe_com|ops-team|service.app"),
					resource.TestCheckResourceAttr("sreagent_github_auth.test", "scope.github_domain", "contoso.ghe.com"),
					resource.TestCheckResourceAttr("sreagent_github_auth.test", "scope.organization_or_user", "ops-team"),
					resource.TestCheckResourceAttr("sreagent_github_auth.test", "scope.repository_name", "service.app"),
				),
			},
		},
	})
}

func TestUnit_GitHubAuthResource_PreFlightHTMLAndExternalOwnership(t *testing.T) {
	t.Parallel()
	mock := newMockGitHubAuthServer(t)

	// Seed an existing entry to verify pre-flight GET blocks Create with zero PUTs.
	mock.mu.Lock()
	mock.auths["github_com"] = map[string]any{
		"name": "github_com",
		"type": "GitHubAuth",
		"properties": map[string]any{
			"name":     "github.com",
			"authType": "OAuth",
			"scope":    map[string]any{"githubDomain": "github.com"},
		},
	}
	mock.mu.Unlock()

	dupCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_github_auth" "dup" {
  name           = "github_com"
  auth_type      = "Pat"
  pat_wo         = "ghp_dup_token"
  pat_wo_version = 1
}
`, mock.server.URL)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(github_auth.NewResource, github_auth.NewDataSource),
		Steps: []resource.TestStep{
			contract.ExpectErrorStep(dupCfg, regexp.MustCompile(`GitHub Auth Already Exists`)),
		},
	})
	if mock.putCalls.Load() != 0 {
		t.Fatalf("expected 0 PUT calls on duplicate Create, got %d", mock.putCalls.Load())
	}

	// Verify HTML 404 guard and external-ownership protection.
	appCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_github_auth" "ext" {
  name                   = "contoso_ghe_com"
  auth_type              = "GitHubApp"
  client_id              = "Iv1.app1"
  private_key_secret_uri = "https://contoso-kv.vault.azure.net/keys/k1"
}
`, mock.server.URL)

	appUpdatedCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_github_auth" "ext" {
  name                   = "contoso_ghe_com"
  auth_type              = "GitHubApp"
  client_id              = "Iv1.app2"
  private_key_secret_uri = "https://contoso-kv.vault.azure.net/keys/k1"
}
`, mock.server.URL)

	var deleteCallsBeforeDestroy int32
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(github_auth.NewResource, github_auth.NewDataSource),
		Steps: []resource.TestStep{
			{
				Config: appCfg,
				Check:  resource.TestCheckResourceAttr("sreagent_github_auth.ext", "name", "contoso_ghe_com"),
			},
			// HTML 404 must return ErrRouteUnavailable without dropping state.
			{
				PreConfig:   func() { mock.returnHTML.Store(true) },
				Config:      appCfg,
				ExpectError: regexp.MustCompile(`route unavailable|returned HTML`),
			},
			// Mark externally owned: modifying plan must fail, and final destroy must skip remote DELETE.
			{
				PreConfig: func() {
					mock.returnHTML.Store(false)
					mock.mu.Lock()
					props := mock.auths["contoso_ghe_com"]["properties"].(map[string]any)
					props["sourcePluginInstallation"] = "contoso/plugin@1.0.0"
					mock.mu.Unlock()
					deleteCallsBeforeDestroy = mock.deleteCalls.Load()
				},
				Config:      appUpdatedCfg,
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

func TestUnit_GitHubAuthResource_ValidationErrors(t *testing.T) {
	t.Parallel()
	mock := newMockGitHubAuthServer(t)

	scopedApp := func(owner, repo string) string {
		return providertest.ProviderBlock(mock.server.URL) + fmt.Sprintf(`
resource "sreagent_github_auth" "bad" {
  name                   = "github_com|%[1]s|%[2]s"
  auth_type              = "GitHubApp"
  client_id              = "Iv1.test"
  private_key_secret_uri = "https://contoso-kv.vault.azure.net/keys/k1"
  scope = {
    github_domain        = "github.com"
    organization_or_user = %[1]q
    repository_name      = %[2]q
  }
}`, owner, repo)
	}

	cases := []struct {
		name    string
		config  string
		wantErr string
	}{
		{
			name: "mixed-case owner in derived scope",
			config: providertest.ProviderBlock(mock.server.URL) + `
resource "sreagent_github_auth" "bad" {
  name                   = "github_com|Contoso"
  auth_type              = "GitHubApp"
  client_id              = "Iv1.test"
  private_key_secret_uri = "https://contoso-kv.vault.azure.net/keys/k1"
}`,
			wantErr: `(?s)Invalid GitHub Auth Name.*lowercase`,
		},
		{
			name: "mixed-case repository in data source",
			config: providertest.ProviderBlock(mock.server.URL) + `
data "sreagent_github_auth" "bad" {
  name = "github_com|contoso|Service.App"
}`,
			wantErr: `(?s)Invalid GitHub Auth Name.*lowercase`,
		},
		{
			name: "unencoded host",
			config: providertest.ProviderBlock(mock.server.URL) + `
data "sreagent_github_auth" "bad" {
  name = "github.com|contoso"
}`,
			wantErr: `(?s)Invalid GitHub Auth Name.*github_com`,
		},
		{
			name:    "mixed-case explicit owner",
			config:  scopedApp("Contoso", "service.app"),
			wantErr: `(?s)scope\.organization_or_user.*lowercase`,
		},
		{
			name:    "mixed-case explicit repository",
			config:  scopedApp("contoso", "Service.App"),
			wantErr: `(?s)scope\.repository_name.*lowercase`,
		},
		{
			name: "pat on ghe host rejected",
			config: fmt.Sprintf(`
provider "sreagent" { endpoint = %q }
resource "sreagent_github_auth" "bad" {
  name           = "contoso_ghe_com"
  auth_type      = "Pat"
  pat_wo         = "ghp_test"
  pat_wo_version = 1
}`, mock.server.URL),
			wantErr: `PAT Not Supported for GitHub Enterprise Cloud`,
		},
		{
			name: "pat_wo without pat_wo_version rejected",
			config: fmt.Sprintf(`
provider "sreagent" { endpoint = %q }
resource "sreagent_github_auth" "bad" {
  name      = "github_com"
  auth_type = "Pat"
  pat_wo    = "ghp_test"
}`, mock.server.URL),
			wantErr: `pat_wo_version`,
		},
		{
			name: "scope mismatch rejected",
			config: fmt.Sprintf(`
provider "sreagent" { endpoint = %q }
resource "sreagent_github_auth" "bad" {
  name                   = "github_com|other"
  auth_type              = "GitHubApp"
  client_id              = "Iv1.test"
  private_key_secret_uri = "https://contoso-kv.vault.azure.net/keys/k1"
  scope = {
    github_domain        = "github.com"
    organization_or_user = "contoso"
  }
}`, mock.server.URL),
			wantErr: `GitHub Auth Name Does Not Match Scope`,
		},
		{
			name: "github app with pat_wo rejected",
			config: fmt.Sprintf(`
provider "sreagent" { endpoint = %q }
resource "sreagent_github_auth" "bad" {
  name                   = "github_com"
  auth_type              = "GitHubApp"
  client_id              = "Iv1.test"
  private_key_secret_uri = "https://contoso-kv.vault.azure.net/keys/k1"
  pat_wo                 = "ghp_test"
  pat_wo_version         = 1
}`, mock.server.URL),
			wantErr: `Invalid Attribute for GitHubApp Authentication`,
		},
		{
			name: "invalid private_key_secret_uri rejected",
			config: fmt.Sprintf(`
provider "sreagent" { endpoint = %q }
resource "sreagent_github_auth" "bad" {
  name                   = "github_com"
  auth_type              = "GitHubApp"
  client_id              = "Iv1.test"
  private_key_secret_uri = "http://contoso-kv.vault.azure.net/keys/k1"
}`, mock.server.URL),
			wantErr: `Invalid Key Vault Key URI`,
		},
		{
			name: "invalid key_vault_managed_identity_id rejected",
			config: fmt.Sprintf(`
provider "sreagent" { endpoint = %q }
resource "sreagent_github_auth" "bad" {
  name                          = "github_com"
  auth_type                     = "GitHubApp"
  client_id                     = "Iv1.test"
  private_key_secret_uri        = "https://contoso-kv.vault.azure.net/keys/k1"
  key_vault_managed_identity_id = "not-a-resource-id"
}`, mock.server.URL),
			wantErr: `Invalid User-Assigned Identity ID`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			providertest.ExpectConfigError(t, providertest.ProviderFactories(github_auth.NewResource, github_auth.NewDataSource), tc.config, regexp.MustCompile(tc.wantErr))
		})
	}
}

func TestUnit_GitHubAuthResource_RejectsNoncanonicalImportIDs(t *testing.T) {
	t.Parallel()

	r := github_auth.NewResource().(tfresource.ResourceWithImportState)
	for _, id := range []string{"GitHub_com", "github.com|contoso", "github_com|Contoso", "github_com|contoso|Service.App"} {
		var resp tfresource.ImportStateResponse
		r.ImportState(t.Context(), tfresource.ImportStateRequest{ID: id}, &resp)
		if !resp.Diagnostics.HasError() || resp.Diagnostics[0].Summary() != "Invalid Import ID" {
			t.Errorf("ImportState(%q) should reject the ID before reading the credential, got %v", id, resp.Diagnostics)
		}
	}
}

func TestUnit_GitHubAuthResource_ExpiresOnChangesOnRotationAndAuthSwitch(t *testing.T) {
	t.Parallel()
	mock := newMockGitHubAuthServer(t)

	const (
		patV1   = "ghp_exp_secret_001"
		patV2   = "ghp_exp_secret_002"
		patV3   = "ghp_exp_secret_003"
		expV1   = "2027-01-15T00:00:00Z"
		expV2   = "2027-07-15T00:00:00Z"
		expV3   = "2028-01-15T00:00:00Z"
		keyURI  = "https://contoso-kv.vault.azure.net/keys/gh-app-key-1"
		keyURI2 = "https://contoso-kv.vault.azure.net/keys/gh-app-key-2"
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

resource "sreagent_github_auth" "rot" {
  name           = "github_com|contoso"
  auth_type      = "Pat"
  pat_wo         = %q
  pat_wo_version = 1
}
`, mock.server.URL, patV1)

	patV2Cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_github_auth" "rot" {
  name           = "github_com|contoso"
  auth_type      = "Pat"
  pat_wo         = %q
  pat_wo_version = 2
}
`, mock.server.URL, patV2)

	appCfg1 := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_github_auth" "rot" {
  name                   = "github_com|contoso"
  auth_type              = "GitHubApp"
  client_id              = "Iv1.0123456789abcdef"
  private_key_secret_uri = %q
}
`, mock.server.URL, keyURI)

	appCfg2 := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_github_auth" "rot" {
  name                   = "github_com|contoso"
  auth_type              = "GitHubApp"
  client_id              = "Iv1.0123456789abcdef"
  private_key_secret_uri = %q
}
`, mock.server.URL, keyURI2)

	patV3Cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_github_auth" "rot" {
  name           = "github_com|contoso"
  auth_type      = "Pat"
  pat_wo         = %q
  pat_wo_version = 3
}
`, mock.server.URL, patV3)

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(github_auth.NewResource, github_auth.NewDataSource),
		Steps: []resource.TestStep{
			{
				Config: patV1Cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_github_auth.rot", "expires_on", expV1),
					assertNoSecretInState(patV1, patV2, patV3),
				),
			},
			// Rotate PAT (pat_wo_version 1 -> 2) with a new server-returned expires_on.
			{
				Config: patV2Cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_github_auth.rot", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_github_auth.rot", "pat_wo_version", "2"),
					resource.TestCheckResourceAttr("sreagent_github_auth.rot", "expires_on", expV2),
					assertNoSecretInState(patV1, patV2, patV3),
				),
			},
			// Switch auth_type Pat -> GitHubApp where expires_on transitions from timestamp to null.
			{
				Config: appCfg1,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_github_auth.rot", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_github_auth.rot", "auth_type", "GitHubApp"),
					resource.TestCheckNoResourceAttr("sreagent_github_auth.rot", "expires_on"),
				),
			},
			// Non-credential-type update preserves null expires_on without spurious diff.
			{
				Config: appCfg2,
				Check:  resource.TestCheckNoResourceAttr("sreagent_github_auth.rot", "expires_on"),
			},
			// Switch auth_type GitHubApp -> Pat where expires_on transitions from null to a new timestamp.
			{
				Config: patV3Cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_github_auth.rot", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_github_auth.rot", "auth_type", "Pat"),
					resource.TestCheckResourceAttr("sreagent_github_auth.rot", "pat_wo_version", "3"),
					resource.TestCheckResourceAttr("sreagent_github_auth.rot", "expires_on", expV3),
					assertNoSecretInState(patV1, patV2, patV3),
				),
			},
		},
	})
}
