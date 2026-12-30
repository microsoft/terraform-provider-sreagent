// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package repository_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/repository"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

func stringPtr(v string) *string { return &v }
func boolPtr(v bool) *bool       { return &v }

type mockRepoRecord struct {
	env           client.RepositoryEnvelope
	storedFeeds   []client.RepositoryFeedCredential
	unmodeled     map[string]json.RawMessage
	getCountSince int
}

type mockRepoServer struct {
	mu               sync.Mutex
	repos            map[string]*mockRepoRecord
	putCount         int
	deleteCount      int
	lastPutRawProps  map[string]json.RawMessage
	returnHTMLStatus int
	server           *httptest.Server
}

func newMockRepoServer(t *testing.T) *mockRepoServer {
	t.Helper()
	m := &mockRepoServer{
		repos: make(map[string]*mockRepoRecord),
	}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockRepoServer) url() string { return m.server.URL }

func deriveMockRepoType(rawURL string) string {
	u, err := url.Parse(rawURL)
	if err != nil {
		return "AzureDevOps"
	}
	host := strings.ToLower(u.Hostname())
	switch host {
	case "github.com":
		return "GitHub"
	case "gitlab.com":
		return "GitLab"
	default:
		return "AzureDevOps"
	}
}

func (m *mockRepoServer) seed(env client.RepositoryEnvelope, unmodeled map[string]any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if env.Type == "" {
		env.Type = "CodeRepo"
	}
	if env.Properties.Type == "" {
		env.Properties.Type = deriveMockRepoType(env.Properties.URL)
	}
	if env.Properties.AutoRegisterSkills == nil {
		env.Properties.AutoRegisterSkills = boolPtr(false)
	}
	if env.Properties.CloneStatus == "" {
		env.Properties.CloneStatus = "Ready"
	}
	if env.Properties.ScanStatus == "" {
		env.Properties.ScanStatus = "NotStarted"
	}
	rawUnmodeled := make(map[string]json.RawMessage, len(unmodeled))
	for k, v := range unmodeled {
		b, _ := json.Marshal(v)
		rawUnmodeled[k] = b
	}
	m.repos[strings.ToLower(env.Name)] = &mockRepoRecord{
		env:       env,
		unmodeled: rawUnmodeled,
	}
}

func (m *mockRepoServer) exists(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.repos[strings.ToLower(name)]
	return ok
}

func (m *mockRepoServer) remove(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.repos, strings.ToLower(name))
}

func (m *mockRepoServer) puts() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.putCount
}

func (m *mockRepoServer) deletes() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.deleteCount
}

func (m *mockRepoServer) setReturnHTMLStatus(status int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.returnHTMLStatus = status
}

func (m *mockRepoServer) lastPutProps() map[string]json.RawMessage {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]json.RawMessage, len(m.lastPutRawProps))
	for k, v := range m.lastPutRawProps {
		out[k] = v
	}
	return out
}

func encodeRecord(rec *mockRepoRecord) ([]byte, error) {
	propsBytes, err := json.Marshal(rec.env.Properties)
	if err != nil {
		return nil, err
	}
	propsMap := make(map[string]json.RawMessage)
	if err := json.Unmarshal(propsBytes, &propsMap); err != nil {
		return nil, err
	}
	for k, v := range rec.unmodeled {
		if _, exists := propsMap[k]; !exists {
			propsMap[k] = v
		}
	}
	return json.Marshal(map[string]any{
		"name":       rec.env.Name,
		"type":       rec.env.Type,
		"properties": propsMap,
	})
}

func (m *mockRepoServer) handle(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer mock-sre-token" {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	m.mu.Lock()
	if m.returnHTMLStatus != 0 {
		status := m.returnHTMLStatus
		m.mu.Unlock()
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(status)
		_, _ = fmt.Fprintf(w, "<!DOCTYPE html><html><body>HTML %d fallback</body></html>", status)
		return
	}
	m.mu.Unlock()

	const prefix = "/api/v2/repos"
	if r.URL.Path == prefix && r.Method == http.MethodGet {
		m.mu.Lock()
		items := make([]json.RawMessage, 0, len(m.repos))
		for _, rec := range m.repos {
			b, err := encodeRecord(rec)
			if err != nil {
				m.mu.Unlock()
				http.Error(w, err.Error(), http.StatusInternalServerError)
				return
			}
			items = append(items, b)
		}
		m.mu.Unlock()

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"value": items})
		return
	}

	if !strings.HasPrefix(r.URL.Path, prefix+"/") {
		http.NotFound(w, r)
		return
	}

	name := strings.TrimPrefix(r.URL.Path, prefix+"/")
	key := strings.ToLower(name)

	switch r.Method {
	case http.MethodGet:
		m.mu.Lock()
		rec, ok := m.repos[key]
		if !ok {
			m.mu.Unlock()
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
			return
		}
		// Simulate volatile async Git clone progression on subsequent GET calls
		// so tests prove managed resource state does not drift as clone finishes.
		rec.getCountSince++
		switch rec.getCountSince {
		case 1:
			rec.env.Properties.CloneStatus = "Cloning"
		default:
			rec.env.Properties.CloneStatus = "Ready"
			rec.env.Properties.LocalPath = stringPtr("/root/sreagent/terminalRoot/codeRefs/" + rec.env.Name)
			rec.env.Properties.LatestCommit = stringPtr("7fd1a60b01f91b314f59955a4e4d4e80d8edf11d")
			rec.env.Properties.LastSuccessfulSync = stringPtr("2026-12-14T19:01:56Z")
			rec.env.Properties.ErrorMessage = stringPtr("Cloning into '" + rec.env.Name + "'...\n")
		}
		body, err := encodeRecord(rec)
		m.mu.Unlock()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)

	case http.MethodPut:
		var rawEnv struct {
			Name       string                     `json:"name"`
			Type       string                     `json:"type"`
			Properties map[string]json.RawMessage `json:"properties"`
		}
		if err := json.NewDecoder(r.Body).Decode(&rawEnv); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		propsBytes, _ := json.Marshal(rawEnv.Properties)
		var props client.RepositoryProperties
		if err := json.Unmarshal(propsBytes, &props); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		m.mu.Lock()
		prev := m.repos[key]

		// Simulate live server PATCH-like preservation when description/branch/sparseCheckoutPaths are omitted.
		if _, hasDesc := rawEnv.Properties["description"]; !hasDesc && prev != nil {
			props.Description = prev.env.Properties.Description
		}
		if _, hasBranch := rawEnv.Properties["branch"]; !hasBranch && prev != nil {
			props.Branch = prev.env.Properties.Branch
		}
		if _, hasSparse := rawEnv.Properties["sparseCheckoutPaths"]; !hasSparse && prev != nil {
			props.SparseCheckoutPaths = prev.env.Properties.SparseCheckoutPaths
		}
		if props.Branch != nil && *props.Branch == "" {
			props.Branch = nil
		}
		if len(props.SparseCheckoutPaths) == 0 {
			props.SparseCheckoutPaths = nil
		}
		if props.AutoRegisterSkills == nil {
			props.AutoRegisterSkills = boolPtr(false)
		}

		// Simulate live server validation rejecting autoRegisterSkills=true + sparseCheckoutPaths.
		if *props.AutoRegisterSkills && len(props.SparseCheckoutPaths) > 0 {
			m.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":{"code":"ValidationFailure","message":"Skill auto-registration is not supported for repositories with sparse checkout paths."}}`))
			return
		}

		// Server unconditionally normalizes URL and derives type from host.
		normalizedURL := strings.TrimRight(props.URL, "/")
		if strings.HasSuffix(strings.ToLower(normalizedURL), ".git") {
			normalizedURL = normalizedURL[:len(normalizedURL)-4]
		}
		if u, err := url.Parse(normalizedURL); err == nil {
			u.User = nil
			u.Host = strings.ToLower(u.Hostname())
			normalizedURL = u.String()
		}
		props.URL = normalizedURL
		props.Type = deriveMockRepoType(props.URL)
		props.CloneStatus = "NotStarted"
		props.ScanStatus = "NotStarted"
		props.LocalPath = nil
		props.LatestCommit = nil
		props.LastSuccessfulSync = nil
		props.ErrorMessage = nil

		// Simulate live CodeRepoView semantics:
		// - Omitting feedCredentials preserves stored feeds.
		// - Sending feedCredentials=[] clears stored feeds.
		// - Sending feed with empty pat preserves stored pat for the same feedUrl.
		// - GET / PUT responses ALWAYS omit feedCredentials (null) for security!
		var storedFeeds []client.RepositoryFeedCredential
		if prev != nil {
			storedFeeds = append(storedFeeds, prev.storedFeeds...)
		}
		if props.FeedCredentials != nil {
			nextFeeds := make([]client.RepositoryFeedCredential, 0, len(*props.FeedCredentials))
			for _, f := range *props.FeedCredentials {
				if f.PAT == "" {
					for _, old := range storedFeeds {
						if strings.EqualFold(old.FeedURL, f.FeedURL) {
							f.PAT = old.PAT
							break
						}
					}
				}
				nextFeeds = append(nextFeeds, f)
			}
			storedFeeds = nextFeeds
		}
		props.FeedCredentials = nil

		unmodeled := make(map[string]json.RawMessage)
		if rawConn, ok := rawEnv.Properties["authConnectorName"]; ok {
			unmodeled["authConnectorName"] = rawConn
		}

		rec := &mockRepoRecord{
			env: client.RepositoryEnvelope{
				Name:       strings.ToLower(name),
				Type:       "CodeRepo",
				Properties: props,
			},
			storedFeeds:   storedFeeds,
			unmodeled:     unmodeled,
			getCountSince: 0,
		}
		m.repos[key] = rec
		m.putCount++
		m.lastPutRawProps = rawEnv.Properties
		body, err := encodeRecord(rec)
		m.mu.Unlock()
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(body)

	case http.MethodDelete:
		m.mu.Lock()
		m.deleteCount++
		_, exists := m.repos[key]
		delete(m.repos, key)
		m.mu.Unlock()
		if !exists {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
			return
		}
		w.WriteHeader(http.StatusNoContent)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func mockProviderFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return providertest.ProviderFactories(repository.NewResource, repository.NewDataSource)
}

func TestUnit_RepositoryResource_Lifecycle(t *testing.T) {
	t.Parallel()
	mock := newMockRepoServer(t)

	createCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_repository" "test" {
  name                  = "Service-App"
  url                   = "https://github.com/contoso/service-app"
  description           = "Initial service repository."
  branch                = "main"
  sparse_checkout_paths = ["src", "deploy"]
  auto_register_skills  = false
}
`, mock.url())

	// Update clears description, branch, sparse_checkout_paths, sets auto_register_skills = true,
	// and switches URL host to GitLab to verify server-derived `type` updates without error.
	updateCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_repository" "test" {
  name                 = "Service-App"
  url                  = "https://gitlab.com/contoso/service-app"
  auto_register_skills = true
}
`, mock.url())

	replaceCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_repository" "test" {
  name        = "service-app-v2"
  url         = "https://dev.azure.com/contoso/ops/_git/service-app"
  description = "Replacement Azure DevOps repository."
}
`, mock.url())

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		ProtoV6ProviderFactories: mockProviderFactories(),
		ResourceAddress:          "sreagent_repository.test",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_repository.test", "name", "Service-App"),
			resource.TestCheckResourceAttr("sreagent_repository.test", "url", "https://github.com/contoso/service-app"),
			resource.TestCheckResourceAttr("sreagent_repository.test", "description", "Initial service repository."),
			resource.TestCheckResourceAttr("sreagent_repository.test", "type", "GitHub"),
			resource.TestCheckResourceAttr("sreagent_repository.test", "branch", "main"),
			resource.TestCheckResourceAttr("sreagent_repository.test", "sparse_checkout_paths.#", "2"),
			resource.TestCheckTypeSetElemAttr("sreagent_repository.test", "sparse_checkout_paths.*", "src"),
			resource.TestCheckTypeSetElemAttr("sreagent_repository.test", "sparse_checkout_paths.*", "deploy"),
			resource.TestCheckResourceAttr("sreagent_repository.test", "auto_register_skills", "false"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_repository.test", "name", "Service-App"),
			resource.TestCheckResourceAttr("sreagent_repository.test", "url", "https://gitlab.com/contoso/service-app"),
			resource.TestCheckNoResourceAttr("sreagent_repository.test", "description"),
			resource.TestCheckResourceAttr("sreagent_repository.test", "type", "GitLab"),
			resource.TestCheckNoResourceAttr("sreagent_repository.test", "branch"),
			resource.TestCheckNoResourceAttr("sreagent_repository.test", "sparse_checkout_paths.#"),
			resource.TestCheckResourceAttr("sreagent_repository.test", "auto_register_skills", "true"),
		},
		ImportStateID:                        "Service-App",
		ImportStateVerifyIdentifierAttribute: "name",
		MutateOutOfBand: func() {
			mock.mu.Lock()
			defer mock.mu.Unlock()
			if rec, ok := mock.repos["service-app"]; ok {
				rec.env.Properties.Description = stringPtr("drifted out of band")
			}
		},
		DeleteOutOfBand: func() {
			mock.remove("Service-App")
		},
		ReplaceConfig: replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_repository.test", "name", "service-app-v2"),
			resource.TestCheckResourceAttr("sreagent_repository.test", "url", "https://dev.azure.com/contoso/ops/_git/service-app"),
			resource.TestCheckResourceAttr("sreagent_repository.test", "type", "AzureDevOps"),
			resource.TestCheckResourceAttr("sreagent_repository.test", "auto_register_skills", "false"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			for _, name := range []string{"Service-App", "service-app-v2"} {
				if mock.exists(name) {
					return fmt.Errorf("repository %q still exists in mock server after destroy", name)
				}
			}
			return nil
		},
	})
}

func TestUnit_RepositoryResource_PreFlightCreateConflict(t *testing.T) {
	t.Parallel()
	mock := newMockRepoServer(t)
	mock.seed(client.RepositoryEnvelope{
		Name: "existing-repo",
		Properties: client.RepositoryProperties{
			URL: "https://github.com/contoso/existing-repo",
		},
	}, nil)

	cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_repository" "dup" {
  name = "existing-repo"
  url  = "https://github.com/contoso/existing-repo"
}
`, mock.url())

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mockProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      cfg,
				ExpectError: regexp.MustCompile(`terraform import sreagent_repository`),
			},
		},
	})

	if mock.puts() != 0 {
		t.Fatalf("expected 0 PUT calls on pre-flight Create conflict, got %d", mock.puts())
	}
}

func TestUnit_RepositoryResource_UpdatePreservesUnmodeledFeedCredentials(t *testing.T) {
	t.Parallel()
	mock := newMockRepoServer(t)

	createCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_repository" "test" {
  name        = "with-feeds"
  url         = "https://github.com/contoso/with-feeds"
  description = "v1"
}
`, mock.url())

	updateCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_repository" "test" {
  name        = "with-feeds"
  url         = "https://github.com/contoso/with-feeds"
  description = "v2"
}
`, mock.url())

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mockProviderFactories(),
		Steps: []resource.TestStep{
			{Config: createCfg},
			{
				PreConfig: func() {
					mock.mu.Lock()
					defer mock.mu.Unlock()
					rec := mock.repos["with-feeds"]
					rec.unmodeled["authConnectorName"] = json.RawMessage(`"custom-conn"`)
				},
				Config: updateCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_repository.test", "description", "v2"),
					func(_ *terraform.State) error {
						props := mock.lastPutProps()
						if _, ok := props["authConnectorName"]; !ok {
							return fmt.Errorf("expected unmodeled authConnectorName to be preserved in Update PUT, got %v", props)
						}
						if _, sentFeeds := props["feedCredentials"]; sentFeeds {
							return fmt.Errorf("expected metadata-only Update PUT to omit feedCredentials key, got %v", props)
						}
						for _, leaked := range []string{"cloneStatus", "localPath", "latestCommit", "lastSuccessfulSync", "errorMessage"} {
							if _, found := props[leaked]; found {
								return fmt.Errorf("expected read-only runtime field %q to be omitted from Update PUT", leaked)
							}
						}
						return nil
					},
				),
			},
		},
	})
}

func TestUnit_RepositoryResource_HTML200And404Guard(t *testing.T) {
	t.Parallel()
	mock := newMockRepoServer(t)

	cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_repository" "test" {
  name = "html-guard"
  url  = "https://github.com/contoso/html-guard"
}
`, mock.url())

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mockProviderFactories(),
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig:   func() { mock.setReturnHTMLStatus(http.StatusOK) },
				Config:      cfg,
				ExpectError: regexp.MustCompile(`Unable to Read Repository`),
			},
			{
				PreConfig:   func() { mock.setReturnHTMLStatus(http.StatusNotFound) },
				Config:      cfg,
				ExpectError: regexp.MustCompile(`Unable to Read Repository`),
			},
			{
				// Restore JSON responses and confirm state was preserved (empty plan, no re-create).
				PreConfig: func() { mock.setReturnHTMLStatus(0) },
				Config:    cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
		},
	})
}

func TestUnit_RepositoryResource_ExternalOwnershipGuard(t *testing.T) {
	t.Parallel()
	mock := newMockRepoServer(t)

	baseCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_repository" "owned" {
  name        = "plugin-repo"
  url         = "https://github.com/contoso/plugin-repo"
  description = "initial"
}
`, mock.url())

	modifiedCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_repository" "owned" {
  name        = "plugin-repo"
  url         = "https://github.com/contoso/plugin-repo"
  description = "attempted-update"
}
`, mock.url())

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mockProviderFactories(),
		Steps: []resource.TestStep{
			{Config: baseCfg},
			{
				// Seed external ownership markers on the server; modifying plan must be refused.
				PreConfig: func() {
					mock.mu.Lock()
					defer mock.mu.Unlock()
					rec := mock.repos["plugin-repo"]
					rec.env.Properties.SourcePluginInstallation = "contoso/sre-plugin@1.0.0"
					rec.env.Properties.WorkspacePath = "/workspace/repos/plugin-repo"
				},
				Config:      modifiedCfg,
				ExpectError: regexp.MustCompile(`Externally Managed Repository`),
			},
			{
				// Destroy must succeed without sending a remote DELETE call.
				Config:  fmt.Sprintf("provider \"sreagent\" {\n  endpoint = %q\n}\n", mock.url()),
				Destroy: false,
			},
		},
		CheckDestroy: func(_ *terraform.State) error {
			if mock.deletes() != 0 {
				return fmt.Errorf("expected 0 remote DELETE calls for externally owned repository, got %d", mock.deletes())
			}
			if !mock.exists("plugin-repo") {
				return fmt.Errorf("expected externally owned repository to remain intact on server")
			}
			return nil
		},
	})
}

func TestUnit_RepositoryResource_Validation(t *testing.T) {
	t.Parallel()
	mock := newMockRepoServer(t)

	cases := []struct {
		name    string
		hcl     string
		wantErr *regexp.Regexp
	}{
		{
			name: "cleartext http url rejected",
			hcl: `
resource "sreagent_repository" "bad" {
  name = "bad-http"
  url  = "http://github.com/contoso/service"
}`,
			wantErr: regexp.MustCompile(`https://`),
		},
		{
			name: "embedded credentials rejected",
			hcl: `
resource "sreagent_repository" "bad" {
  name = "bad-creds"
  url  = "https://user:secret@github.com/contoso/service"
}`,
			wantErr: regexp.MustCompile(`Embedded Credentials Not Allowed`),
		},
		{
			name: "embedded token userinfo rejected",
			hcl: `
resource "sreagent_repository" "bad" {
  name = "bad-token"
  url  = "https://ghp_exampletoken@github.com/contoso/service"
}`,
			wantErr: regexp.MustCompile(`Embedded Credentials Not Allowed`),
		},
		{
			name: "azure devops mismatched org userinfo rejected",
			hcl: `
resource "sreagent_repository" "bad" {
  name = "bad-ado-org"
  url  = "https://other@dev.azure.com/myorg/proj/_git/repo"
}`,
			wantErr: regexp.MustCompile(`Embedded Credentials Not Allowed`),
		},
		{
			name: "azure devops user:pass userinfo rejected",
			hcl: `
resource "sreagent_repository" "bad" {
  name = "bad-ado-pass"
  url  = "https://user:pass@dev.azure.com/myorg/proj/_git/repo"
}`,
			wantErr: regexp.MustCompile(`Embedded Credentials Not Allowed`),
		},
		{
			name: "azure devops matching org with password rejected",
			hcl: `
resource "sreagent_repository" "bad" {
  name = "bad-ado-org-pass"
  url  = "https://myorg:secret@dev.azure.com/myorg/proj/_git/repo"
}`,
			wantErr: regexp.MustCompile(`Embedded Credentials Not Allowed`),
		},
		{
			name: "trailing slash rejected",
			hcl: `
resource "sreagent_repository" "bad" {
  name = "bad-slash"
  url  = "https://github.com/contoso/service/"
}`,
			wantErr: regexp.MustCompile(`Trailing Slash Not Allowed`),
		},
		{
			name: "trailing dot git rejected",
			hcl: `
resource "sreagent_repository" "bad" {
  name = "bad-git"
  url  = "https://github.com/contoso/service.git"
}`,
			wantErr: regexp.MustCompile(`Trailing \.git Suffix Not Allowed`),
		},
		{
			name: "query string rejected",
			hcl: `
resource "sreagent_repository" "bad" {
  name = "bad-query"
  url  = "https://github.com/contoso/service?token=abc"
}`,
			wantErr: regexp.MustCompile(`query parameters or fragments`),
		},
		{
			name: "non-default port rejected",
			hcl: `
resource "sreagent_repository" "bad" {
  name = "bad-port"
  url  = "https://github.com:8443/contoso/service"
}`,
			wantErr: regexp.MustCompile(`Unsupported Repository Port`),
		},
		{
			name: "invalid git branch rejected",
			hcl: `
resource "sreagent_repository" "bad" {
  name   = "bad-branch"
  url    = "https://github.com/contoso/service"
  branch = "feature..bad"
}`,
			wantErr: regexp.MustCompile(`Invalid Git Branch Name`),
		},
		{
			name: "glob sparse path rejected",
			hcl: `
resource "sreagent_repository" "bad" {
  name                  = "bad-value"
  url                   = "https://github.com/contoso/service"
  sparse_checkout_paths = ["src/**"]
}`,
			wantErr: regexp.MustCompile(`Invalid Repository Directory Path`),
		},
		{
			name: "auto_register_skills true with sparse_checkout_paths rejected",
			hcl: `
resource "sreagent_repository" "bad" {
  name                  = "bad-sparse-skills"
  url                   = "https://github.com/contoso/service"
  sparse_checkout_paths = ["src"]
  auto_register_skills  = true
}`,
			wantErr: regexp.MustCompile(`Conflicting auto_register_skills and sparse_checkout_paths`),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := fmt.Sprintf("provider \"sreagent\" {\n  endpoint = %q\n}\n%s", mock.url(), tc.hcl)
			providertest.ExpectConfigError(t, mockProviderFactories(), cfg, tc.wantErr)
		})
	}
}

func TestUnit_RepositoryResource_EquivalentURLKeepsConfiguredForm(t *testing.T) {
	t.Parallel()
	mock := newMockRepoServer(t)

	cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_repository" "ado" {
  name = "ado-repo"
  url  = "https://myorg@Dev.Azure.com:443/myorg/proj/_git/repo"
}

data "sreagent_repository" "read" {
  name       = sreagent_repository.ado.name
  depends_on = [sreagent_repository.ado]
}
`, mock.url())

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mockProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_repository.ado", "name", "ado-repo"),
					resource.TestCheckResourceAttr("sreagent_repository.ado", "url", "https://myorg@Dev.Azure.com:443/myorg/proj/_git/repo"),
					resource.TestCheckResourceAttr("sreagent_repository.ado", "type", "AzureDevOps"),
					resource.TestCheckResourceAttr("data.sreagent_repository.read", "url", "https://dev.azure.com/myorg/proj/_git/repo"),
				),
			},
			{
				PreConfig: func() {
					mock.mu.Lock()
					defer mock.mu.Unlock()
					mock.repos["ado-repo"].env.Properties.URL = "https://dev.azure.com/myorg/proj/_git/other"
				},
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_repository.ado", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.TestCheckResourceAttr("sreagent_repository.ado", "url", "https://myorg@Dev.Azure.com:443/myorg/proj/_git/repo"),
			},
		},
	})
}

func TestUnit_RepositoryDataSources(t *testing.T) {
	t.Parallel()
	mock := newMockRepoServer(t)

	mock.seed(client.RepositoryEnvelope{
		Name: "zeta-repo",
		Properties: client.RepositoryProperties{
			URL:                 "https://github.com/contoso/zeta",
			Description:         stringPtr("Zeta service"),
			Type:                "GitHub",
			Branch:              stringPtr("main"),
			SparseCheckoutPaths: []string{"src"},
			AutoRegisterSkills:  boolPtr(false),
			CloneStatus:         "Ready",
			LocalPath:           stringPtr("/root/sreagent/terminalRoot/codeRefs/zeta-repo"),
			LatestCommit:        stringPtr("1111111111111111111111111111111111111111"),
			LastSuccessfulSync:  stringPtr("2026-12-14T10:00:00Z"),
			ErrorMessage:        stringPtr("fetch failed"),
			ScanStatus:          "NotStarted",
			ScanPullRequestURL:  stringPtr("https://github.com/contoso/zeta/pull/7"),
		},
	}, nil)
	mock.seed(client.RepositoryEnvelope{
		Name: "alpha-repo",
		Properties: client.RepositoryProperties{
			URL:                "https://dev.azure.com/contoso/ops/_git/alpha",
			Type:               "AzureDevOps",
			AutoRegisterSkills: boolPtr(true),
			CloneStatus:        "Ready",
			ScanStatus:         "NotStarted",
		},
	}, nil)

	cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

data "sreagent_repository" "single" {
  name = "zeta-repo"
}
`, mock.url())

	missingCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

data "sreagent_repository" "missing" {
  name = "does-not-exist"
}
`, mock.url())

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mockProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.sreagent_repository.single", "name", "zeta-repo"),
					resource.TestCheckResourceAttr("data.sreagent_repository.single", "url", "https://github.com/contoso/zeta"),
					resource.TestCheckResourceAttr("data.sreagent_repository.single", "description", "Zeta service"),
					resource.TestCheckResourceAttr("data.sreagent_repository.single", "type", "GitHub"),
					resource.TestCheckResourceAttr("data.sreagent_repository.single", "branch", "main"),
					resource.TestCheckResourceAttr("data.sreagent_repository.single", "sparse_checkout_paths.#", "1"),
					resource.TestCheckResourceAttr("data.sreagent_repository.single", "auto_register_skills", "false"),
					resource.TestCheckResourceAttrSet("data.sreagent_repository.single", "clone_status"),
					resource.TestCheckResourceAttr("data.sreagent_repository.single", "scan_status", "NotStarted"),
					resource.TestCheckResourceAttr("data.sreagent_repository.single", "error_message", "fetch failed"),
					resource.TestCheckResourceAttr("data.sreagent_repository.single", "scan_pull_request_url", "https://github.com/contoso/zeta/pull/7"),
				),
			},
			contract.ExpectErrorStep(missingCfg, regexp.MustCompile(`Repository Not Found`)),
		},
	})
}

func assertNoRepoSecretInState(forbidden ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		raw, err := json.Marshal(s)
		if err != nil {
			return fmt.Errorf("marshaling state: %w", err)
		}
		text := string(raw)
		for _, secret := range forbidden {
			if strings.Contains(text, secret) {
				return fmt.Errorf("write-only feed PAT leaked into Terraform state")
			}
		}
		return nil
	}
}

func TestUnit_RepositoryResource_WriteOnlyFeedCredentials(t *testing.T) {
	t.Parallel()
	mock := newMockRepoServer(t)

	const (
		nugetPatV1 = "feed_unit_nuget_secret_v1"
		nugetPatV2 = "feed_unit_nuget_secret_v2"
		npmPatV1   = "feed_unit_npm_secret_v1"
	)

	createCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_repository" "svc" {
  name        = "svc-feeds"
  url         = "https://github.com/contoso/svc-feeds"
  description = "v1"

  feed_credentials = [
    {
      org_name       = "contoso"
      feed_url       = "https://pkgs.dev.azure.com/contoso/_packaging/main/nuget/v3/index.json"
      feed_type      = "NuGet"
      source_name    = "contoso-main"
      pat_wo         = %q
      pat_wo_version = 1
    }
  ]
}
`, mock.url(), nugetPatV1)

	metaUpdateCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_repository" "svc" {
  name        = "svc-feeds"
  url         = "https://github.com/contoso/svc-feeds"
  description = "v2 metadata only"

  feed_credentials = [
    {
      org_name       = "contoso"
      feed_url       = "https://pkgs.dev.azure.com/contoso/_packaging/main/nuget/v3/index.json"
      feed_type      = "NuGet"
      source_name    = "contoso-main"
      pat_wo         = %q
      pat_wo_version = 1
    }
  ]
}
`, mock.url(), nugetPatV1)

	addAndRotateCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_repository" "svc" {
  name        = "svc-feeds"
  url         = "https://github.com/contoso/svc-feeds"
  description = "v3 rotated and added npm"

  feed_credentials = [
    {
      org_name       = "contoso"
      feed_url       = "https://pkgs.dev.azure.com/contoso/_packaging/main/nuget/v3/index.json"
      feed_type      = "NuGet"
      source_name    = "contoso-main"
      pat_wo         = %q
      pat_wo_version = 2
    },
    {
      org_name       = "contoso"
      feed_url       = "https://pkgs.dev.azure.com/contoso/_packaging/web/npm/registry/"
      feed_type      = "Npm"
      pat_wo         = %q
      pat_wo_version = 1
    }
  ]
}
`, mock.url(), nugetPatV2, npmPatV1)

	clearFeedsCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_repository" "svc" {
  name        = "svc-feeds"
  url         = "https://github.com/contoso/svc-feeds"
  description = "v4 cleared"
}
`, mock.url())

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mockProviderFactories(),
		Steps: []resource.TestStep{
			// Create with NuGet feed: server omits feedCredentials on GET, yet Terraform state preserves
			// non-secret metadata and keeps pat_wo strictly null. The step's post-apply refresh plan must be
			// empty, which proves Read preserves that metadata.
			{
				Config: createCfg,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("sreagent_repository.svc", tfjsonpath.New("feed_credentials").AtSliceIndex(0).AtMapKey("pat_wo"), knownvalue.Null()),
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_repository.svc", "feed_credentials.#", "1"),
					resource.TestCheckResourceAttr("sreagent_repository.svc", "feed_credentials.0.org_name", "contoso"),
					resource.TestCheckResourceAttr("sreagent_repository.svc", "feed_credentials.0.feed_type", "NuGet"),
					resource.TestCheckResourceAttr("sreagent_repository.svc", "feed_credentials.0.source_name", "contoso-main"),
					resource.TestCheckResourceAttr("sreagent_repository.svc", "feed_credentials.0.pat_wo_version", "1"),
					resource.TestCheckNoResourceAttr("sreagent_repository.svc", "feed_credentials.0.pat_wo"),
					assertNoRepoSecretInState(nugetPatV1, nugetPatV2, npmPatV1),
					func(_ *terraform.State) error {
						mock.mu.Lock()
						defer mock.mu.Unlock()
						feeds := mock.repos["svc-feeds"].storedFeeds
						if len(feeds) != 1 || feeds[0].PAT != nugetPatV1 {
							return fmt.Errorf("expected server to store NuGet PAT v1, got %+v", feeds)
						}
						return nil
					},
				),
			},
			// Metadata-only Update omits feedCredentials on PUT and preserves stored feed PAT on server.
			{
				Config: metaUpdateCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_repository.svc", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_repository.svc", "description", "v2 metadata only"),
					resource.TestCheckResourceAttr("sreagent_repository.svc", "feed_credentials.#", "1"),
					assertNoRepoSecretInState(nugetPatV1, nugetPatV2, npmPatV1),
					func(_ *terraform.State) error {
						props := mock.lastPutProps()
						if _, sent := props["feedCredentials"]; sent {
							return fmt.Errorf("metadata-only update should omit feedCredentials on PUT, got %v", props)
						}
						mock.mu.Lock()
						defer mock.mu.Unlock()
						feeds := mock.repos["svc-feeds"].storedFeeds
						if len(feeds) != 1 || feeds[0].PAT != nugetPatV1 {
							return fmt.Errorf("expected stored NuGet PAT v1 to remain preserved on server")
						}
						return nil
					},
				),
			},
			// Rotate NuGet PAT and add Npm feed.
			{
				Config: addAndRotateCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_repository.svc", plancheck.ResourceActionUpdate),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("sreagent_repository.svc", tfjsonpath.New("feed_credentials").AtSliceIndex(0).AtMapKey("pat_wo"), knownvalue.Null()),
					statecheck.ExpectKnownValue("sreagent_repository.svc", tfjsonpath.New("feed_credentials").AtSliceIndex(1).AtMapKey("pat_wo"), knownvalue.Null()),
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_repository.svc", "feed_credentials.#", "2"),
					resource.TestCheckResourceAttr("sreagent_repository.svc", "feed_credentials.0.pat_wo_version", "2"),
					resource.TestCheckResourceAttr("sreagent_repository.svc", "feed_credentials.1.feed_type", "Npm"),
					assertNoRepoSecretInState(nugetPatV1, nugetPatV2, npmPatV1),
					func(_ *terraform.State) error {
						mock.mu.Lock()
						defer mock.mu.Unlock()
						feeds := mock.repos["svc-feeds"].storedFeeds
						if len(feeds) != 2 || feeds[0].PAT != nugetPatV2 || feeds[1].PAT != npmPatV1 {
							return fmt.Errorf("expected rotated NuGet v2 and Npm v1 PATs on server, got %+v", feeds)
						}
						return nil
					},
				),
			},
			// Clear feed_credentials: sends explicit feedCredentials=[].
			{
				Config: clearFeedsCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_repository.svc", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("sreagent_repository.svc", "feed_credentials.#"),
					assertNoRepoSecretInState(nugetPatV1, nugetPatV2, npmPatV1),
					func(_ *terraform.State) error {
						props := mock.lastPutProps()
						raw, ok := props["feedCredentials"]
						if !ok || strings.TrimSpace(string(raw)) != "[]" {
							return fmt.Errorf("expected explicit feedCredentials=[] on clear PUT, got %q", string(raw))
						}
						mock.mu.Lock()
						defer mock.mu.Unlock()
						if len(mock.repos["svc-feeds"].storedFeeds) != 0 {
							return fmt.Errorf("expected server storedFeeds to be cleared")
						}
						return nil
					},
				),
			},
		},
	})
}
