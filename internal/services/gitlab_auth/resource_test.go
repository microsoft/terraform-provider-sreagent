// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package gitlab_auth_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/gitlab_auth"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

const (
	addr     = "sreagent_gitlab_auth.test"
	dataAddr = "data.sreagent_gitlab_auth.read"
)

// mockGitLabServer rejects any token that contains "rejected", and gives each accepted token its own expiration.
type mockGitLabServer struct {
	mu     sync.Mutex
	tokens []string
	stored string
	extra  map[string]any
	server *httptest.Server
}

func newMockGitLabServer(t *testing.T) *mockGitLabServer {
	t.Helper()
	m := &mockGitLabServer{extra: map[string]any{}}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockGitLabServer) handle(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.URL.Path != "/api/v2/gitlab/auth" {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"message":"not found"}`))
		return
	}
	switch r.Method {
	case http.MethodGet:
		view := map[string]any{"configured": m.stored != "", "authType": nil, "isHealthy": nil, "lastError": nil, "lastCheckedAt": nil, "expiresOn": nil}
		if m.stored != "" {
			view["authType"] = "Pat"
			view["isHealthy"] = true
			view["lastCheckedAt"] = "2026-12-23T10:00:00Z"
			view["expiresOn"] = fmt.Sprintf("2027-01-%02dT00:00:00Z", len(m.tokens))
		}
		for k, v := range m.extra {
			view[k] = v
		}
		_ = json.NewEncoder(w).Encode(view)
	case http.MethodPut:
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if strings.Contains(body["pat"], "rejected") {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"message":"GitLab rejected the token.","success":false}`))
			return
		}
		m.stored = body["pat"]
		m.tokens = append(m.tokens, body["pat"])
		_, _ = w.Write([]byte(`{"message":"stored","success":true}`))
	case http.MethodDelete:
		deleted := m.stored != ""
		m.stored = ""
		_ = json.NewEncoder(w).Encode(map[string]any{"deleted": deleted, "success": true})
	}
}

func config(url, token string, version int) string {
	return providertest.ProviderBlock(url) + fmt.Sprintf(`
resource "sreagent_gitlab_auth" "test" {
  pat_wo         = %q
  pat_wo_version = %d
}

data "sreagent_gitlab_auth" "read" {
  depends_on = [sreagent_gitlab_auth.test]
}
`, token, version)
}

func assertNoTokenInState(s *terraform.State) error {
	raw, err := json.Marshal(s)
	if err != nil {
		return err
	}
	if strings.Contains(string(raw), "test-token-") || strings.Contains(string(raw), "glpat-") {
		return fmt.Errorf("the GitLab token was written to Terraform state")
	}
	return nil
}

func TestUnit_GitLabAuthResource_Lifecycle(t *testing.T) {
	t.Parallel()

	srv := newMockGitLabServer(t)
	url := srv.server.URL

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(gitlab_auth.NewResource, gitlab_auth.NewDataSource),
		CheckDestroy: func(*terraform.State) error {
			srv.mu.Lock()
			defer srv.mu.Unlock()
			if srv.stored != "" {
				return fmt.Errorf("the GitLab credential still exists after destroy")
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				Config: providertest.ProviderBlock(url) + "\ndata \"sreagent_gitlab_auth\" \"read\" {}\n",
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(dataAddr, "configured", "false"),
					resource.TestCheckResourceAttr(dataAddr, "id", "default"),
					resource.TestCheckNoResourceAttr(dataAddr, "auth_type"),
				),
			},
			{
				Config: config(url, "test-token-one", 1),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "id", "default"),
					resource.TestCheckResourceAttr(addr, "auth_type", "Pat"),
					resource.TestCheckResourceAttr(addr, "expires_on", "2027-01-01T00:00:00Z"),
					resource.TestCheckResourceAttr(dataAddr, "configured", "true"),
					resource.TestCheckResourceAttr(dataAddr, "is_healthy", "true"),
					assertNoTokenInState,
				),
			},
			// A new token without a new version is not sent.
			contract.ExpectActionStep(config(url, "test-token-ignored", 1), addr, plancheck.ResourceActionNoop),
			contract.ExpectActionStep(config(url, "test-token-two", 2), addr, plancheck.ResourceActionUpdate,
				resource.TestCheckResourceAttr(addr, "expires_on", "2027-01-02T00:00:00Z"),
				assertNoTokenInState,
			),
			{
				ResourceName:            addr,
				ImportState:             true,
				ImportStateId:           "default",
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"pat_wo_version"},
			},
			{
				PreConfig: func() {
					srv.mu.Lock()
					srv.stored = ""
					srv.mu.Unlock()
				},
				Config: config(url, "test-token-three", 2),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionCreate)},
				},
			},
		},
	})

	if got := strings.Join(srv.tokens, ","); got != "test-token-one,test-token-two,test-token-three" {
		t.Error("unexpected token rotation sequence")
	}
}

func TestUnit_GitLabAuthResource_Errors(t *testing.T) {
	t.Parallel()

	fresh := newMockGitLabServer(t)
	existing := newMockGitLabServer(t)
	existing.stored = "test-token-existing"

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(gitlab_auth.NewResource, gitlab_auth.NewDataSource),
		Steps: []resource.TestStep{
			contract.ExpectErrorStep(config(fresh.server.URL, " ", 1), regexp.MustCompile(`pat_wo`)),
			contract.ExpectErrorStep(config(fresh.server.URL, "test-token-one", 0), regexp.MustCompile(`pat_wo_version`)),
			contract.ExpectErrorStep(config(fresh.server.URL, "test-token-rejected", 1), regexp.MustCompile(`failed with status 400`)),
			contract.ExpectErrorStep(config(existing.server.URL, "test-token-one", 1), regexp.MustCompile(`GitLab Auth Already Exists`)),
		},
	})

	if existing.stored != "test-token-existing" {
		t.Error("create overwrote an existing GitLab credential")
	}
}

func TestUnit_GitLabAuthResource_ExternalOwnershipGuard(t *testing.T) {
	t.Parallel()

	srv := newMockGitLabServer(t)
	url := srv.server.URL

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(gitlab_auth.NewResource, gitlab_auth.NewDataSource),
		Steps: []resource.TestStep{
			{Config: config(url, "test-token-one", 1)},
			{
				PreConfig: func() {
					srv.mu.Lock()
					srv.extra["sourcePluginInstallation"] = "contoso/sre-plugin@1.0.0"
					srv.mu.Unlock()
				},
				Config:      config(url, "test-token-two", 2),
				ExpectError: regexp.MustCompile(`Externally Managed GitLab Auth[\s\S]*sourcePluginInstallation`),
			},
			{Config: config(url, "test-token-one", 1), Destroy: true},
		},
	})

	if srv.stored != "test-token-one" {
		t.Error("an externally owned credential was changed or deleted")
	}
}
