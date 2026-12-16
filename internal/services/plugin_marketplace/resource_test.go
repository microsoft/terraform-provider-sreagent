// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package plugin_marketplace_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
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
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

func stringPtr(v string) *string { return &v }
func boolPtr(v bool) *bool       { return &v }

type mockMarketplaceRecord struct {
	env           client.PluginMarketplaceEnvelope
	storedPAT     string
	unmodeled     map[string]json.RawMessage
	getCountSince int
}

type mockMarketplaceServer struct {
	mu               sync.Mutex
	items            map[string]*mockMarketplaceRecord
	putCount         int
	deleteCount      int
	lastPutRawProps  map[string]json.RawMessage
	returnHTMLStatus int
	server           *httptest.Server
}

func newMockMarketplaceServer(t *testing.T) *mockMarketplaceServer {
	t.Helper()
	m := &mockMarketplaceServer{
		items: make(map[string]*mockMarketplaceRecord),
	}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockMarketplaceServer) url() string { return m.server.URL }

func (m *mockMarketplaceServer) seed(env client.PluginMarketplaceEnvelope, unmodeled map[string]any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if env.Type == "" {
		env.Type = "Marketplace"
	}
	if env.Properties.Owner == nil {
		env.Properties.Owner = &client.PluginMarketplaceOwner{Name: "", Email: nil}
	}
	if env.Properties.CloneStatus == "" {
		env.Properties.CloneStatus = "Ready"
	}
	if env.Properties.CloneOperationID == "" {
		env.Properties.CloneOperationID = "11111111-2222-3333-4444-555555555555"
	}
	if env.Properties.Authentication == nil {
		env.Properties.Authentication = &client.PluginMarketplaceAuthentication{
			Mode: "shared",
			Connection: &client.PluginMarketplaceAuthenticationConnection{
				Provider:  "gitHub",
				IsHealthy: boolPtr(true),
			},
		}
	}
	rawUnmodeled := make(map[string]json.RawMessage, len(unmodeled))
	for k, v := range unmodeled {
		b, _ := json.Marshal(v)
		rawUnmodeled[k] = b
	}
	m.items[strings.ToLower(env.Name)] = &mockMarketplaceRecord{
		env:       env,
		unmodeled: rawUnmodeled,
	}
}

func (m *mockMarketplaceServer) exists(name string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	_, ok := m.items[strings.ToLower(name)]
	return ok
}

func (m *mockMarketplaceServer) remove(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.items, strings.ToLower(name))
}

func (m *mockMarketplaceServer) puts() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.putCount
}

func (m *mockMarketplaceServer) deletes() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.deleteCount
}

func (m *mockMarketplaceServer) setReturnHTMLStatus(status int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.returnHTMLStatus = status
}

func (m *mockMarketplaceServer) lastPutProps() map[string]json.RawMessage {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]json.RawMessage, len(m.lastPutRawProps))
	for k, v := range m.lastPutRawProps {
		out[k] = v
	}
	return out
}

func encodeMarketplaceRecord(rec *mockMarketplaceRecord) ([]byte, error) {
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

func (m *mockMarketplaceServer) handle(w http.ResponseWriter, r *http.Request) {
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

	const prefix = "/api/v2/extendedAgent/pluginMarketplaces"
	if r.URL.Path == prefix && r.Method == http.MethodGet {
		m.mu.Lock()
		items := make([]json.RawMessage, 0, len(m.items))
		for _, rec := range m.items {
			b, err := encodeMarketplaceRecord(rec)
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
		rec, ok := m.items[key]
		if !ok {
			m.mu.Unlock()
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
			return
		}
		// Simulate volatile async Git clone progression and health check timestamps on subsequent GETs
		// so tests prove managed resource state does not drift as cloning completes.
		rec.getCountSince++
		switch rec.getCountSince {
		case 1:
			rec.env.Properties.CloneStatus = "Cloning"
		default:
			rec.env.Properties.CloneStatus = "Ready"
			if rec.env.Properties.Authentication != nil && rec.env.Properties.Authentication.Connection != nil {
				rec.env.Properties.Authentication.Connection.LastCheckedAt = stringPtr(fmt.Sprintf("2026-12-14T20:00:0%dZ", rec.getCountSince%10))
			}
		}
		body, err := encodeMarketplaceRecord(rec)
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
		var props client.PluginMarketplaceProperties
		if err := json.Unmarshal(propsBytes, &props); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}

		m.mu.Lock()
		prev := m.items[key]

		// Simulate live server preservation when description or owner are omitted or owner is null.
		if _, hasDesc := rawEnv.Properties["description"]; !hasDesc && prev != nil {
			props.Description = prev.env.Properties.Description
		}
		if props.Owner == nil {
			if prev != nil && prev.env.Properties.Owner != nil {
				props.Owner = prev.env.Properties.Owner
			} else {
				props.Owner = &client.PluginMarketplaceOwner{Name: "", Email: nil}
			}
		}

		m.putCount++
		props.CloneStatus = "Cloning"
		props.CloneOperationID = fmt.Sprintf("00000000-0000-0000-0000-%012d", m.putCount)
		providerName := "gitHub"
		if strings.Contains(props.SourceURL, "dev.azure.com") {
			providerName = "azureDevOps"
		}
		props.Authentication = &client.PluginMarketplaceAuthentication{
			Mode: "shared",
			Connection: &client.PluginMarketplaceAuthenticationConnection{
				Provider:      providerName,
				IsHealthy:     boolPtr(true),
				LastCheckedAt: stringPtr("2026-12-14T20:00:00Z"),
			},
		}

		// Simulate live server PAT preservation & redaction semantics:
		// - Omitting credentials on same sourceUrl preserves stored credentials & PAT.
		// - Sending {authMethod: "host-default"} clears stored PAT.
		// - Sending {authMethod: "pat", pat: "..."} stores PAT, while GET/PUT response redacts pat.
		var storedPAT string
		switch {
		case props.Credentials == nil:
			if prev != nil && prev.env.Properties.SourceURL == props.SourceURL {
				props.Credentials = prev.env.Properties.Credentials
				storedPAT = prev.storedPAT
			}
		case props.Credentials.AuthMethod == "pat":
			if props.Credentials.PAT != "" {
				storedPAT = props.Credentials.PAT
			} else if prev != nil && prev.env.Properties.SourceURL == props.SourceURL {
				storedPAT = prev.storedPAT
			}
			// Response always redacts PAT.
			props.Credentials = &client.PluginMarketplaceCredentials{AuthMethod: "pat"}
		default:
			storedPAT = ""
			props.Credentials = &client.PluginMarketplaceCredentials{AuthMethod: props.Credentials.AuthMethod}
		}

		unmodeled := make(map[string]json.RawMessage)
		if rawFormat, ok := rawEnv.Properties["sourceFormat"]; ok {
			unmodeled["sourceFormat"] = rawFormat
		}

		rec := &mockMarketplaceRecord{
			env: client.PluginMarketplaceEnvelope{
				Name:       strings.ToLower(name),
				Type:       "Marketplace",
				Properties: props,
			},
			storedPAT:     storedPAT,
			unmodeled:     unmodeled,
			getCountSince: 0,
		}
		m.items[key] = rec
		m.lastPutRawProps = rawEnv.Properties
		body, err := encodeMarketplaceRecord(rec)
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
		_, exists := m.items[key]
		delete(m.items, key)
		m.mu.Unlock()
		if !exists {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		w.WriteHeader(http.StatusAccepted)

	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func mockProviderFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	return providertest.ProviderFactories()
}

func TestUnit_PluginMarketplaceResource_Lifecycle(t *testing.T) {
	t.Parallel()
	mock := newMockMarketplaceServer(t)

	createCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_marketplace" "test" {
  name        = "Contoso-Plugins"
  source_type = "github"
  source_url  = "contoso/sre-plugins"
  description = "Initial Contoso plugin catalog."

  owner = {
    name  = "Contoso Platform Team"
    email = "platform@contoso.example"
  }
}
`, mock.url())

	// Update clears description and owner in-place and switches source_type + source_url.
	updateCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_marketplace" "test" {
  name        = "Contoso-Plugins"
  source_type = "git-url"
  source_url  = "https://dev.azure.com/contoso/operations/_git/sre-plugins"
}
`, mock.url())

	replaceCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_marketplace" "test" {
  name        = "contoso-plugins-v2"
  source_type = "github"
  source_url  = "https://github.com/contoso/sre-plugins-v2.git"
  description = "Replacement catalog."

  owner = {
    name = "Contoso SRE"
  }
}
`, mock.url())

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		ProtoV6ProviderFactories: mockProviderFactories(),
		ResourceAddress:          "sreagent_plugin_marketplace.test",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "name", "Contoso-Plugins"),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "source_type", "github"),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "source_url", "contoso/sre-plugins"),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "description", "Initial Contoso plugin catalog."),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "owner.name", "Contoso Platform Team"),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "owner.email", "platform@contoso.example"),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "name", "Contoso-Plugins"),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "source_type", "git-url"),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "source_url", "https://dev.azure.com/contoso/operations/_git/sre-plugins"),
			resource.TestCheckNoResourceAttr("sreagent_plugin_marketplace.test", "description"),
			resource.TestCheckNoResourceAttr("sreagent_plugin_marketplace.test", "owner.name"),
			resource.TestCheckNoResourceAttr("sreagent_plugin_marketplace.test", "owner.email"),
		},
		ImportStateID:                        "Contoso-Plugins",
		ImportStateVerifyIdentifierAttribute: "name",
		MutateOutOfBand: func() {
			mock.mu.Lock()
			defer mock.mu.Unlock()
			if rec, ok := mock.items["contoso-plugins"]; ok {
				rec.env.Properties.Description = stringPtr("drifted out of band")
			}
		},
		DeleteOutOfBand: func() {
			mock.remove("Contoso-Plugins")
		},
		ReplaceConfig: replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "name", "contoso-plugins-v2"),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "source_type", "github"),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "source_url", "https://github.com/contoso/sre-plugins-v2.git"),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "description", "Replacement catalog."),
			resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "owner.name", "Contoso SRE"),
			resource.TestCheckNoResourceAttr("sreagent_plugin_marketplace.test", "owner.email"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			for _, name := range []string{"Contoso-Plugins", "contoso-plugins-v2"} {
				if mock.exists(name) {
					return fmt.Errorf("plugin marketplace %q still exists in mock server after destroy", name)
				}
			}
			return nil
		},
	})
}

func TestUnit_PluginMarketplaceResource_PreFlightCreateConflict(t *testing.T) {
	t.Parallel()
	mock := newMockMarketplaceServer(t)
	mock.seed(client.PluginMarketplaceEnvelope{
		Name: "existing-mp",
		Properties: client.PluginMarketplaceProperties{
			SourceType: "github",
			SourceURL:  "contoso/existing-mp",
		},
	}, nil)

	cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_marketplace" "dup" {
  name        = "existing-mp"
  source_type = "github"
  source_url  = "contoso/existing-mp"
}
`, mock.url())

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mockProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      cfg,
				ExpectError: regexp.MustCompile(`terraform import sreagent_plugin_marketplace`),
			},
		},
	})

	if mock.puts() != 0 {
		t.Fatalf("expected 0 PUT calls on pre-flight Create conflict, got %d", mock.puts())
	}
}

func TestUnit_PluginMarketplaceResource_UpdatePreservesUnmodeledCredentials(t *testing.T) {
	t.Parallel()
	mock := newMockMarketplaceServer(t)

	createCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_marketplace" "test" {
  name        = "with-creds"
  source_type = "github"
  source_url  = "contoso/with-creds"
  description = "v1"
}
`, mock.url())

	updateCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_marketplace" "test" {
  name        = "with-creds"
  source_type = "github"
  source_url  = "contoso/with-creds"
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
					rec := mock.items["with-creds"]
					rec.unmodeled["sourceFormat"] = json.RawMessage(`"auto"`)
				},
				Config: updateCfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_plugin_marketplace.test", "description", "v2"),
					func(_ *terraform.State) error {
						props := mock.lastPutProps()
						if _, ok := props["sourceFormat"]; !ok {
							return fmt.Errorf("expected unmodeled sourceFormat to be preserved in Update PUT, got %v", props)
						}
						if _, sentCreds := props["credentials"]; sentCreds {
							return fmt.Errorf("expected metadata-only Update PUT to omit credentials key, got %v", props)
						}
						for _, leaked := range []string{"cloneStatus", "cloneOperationId", "authentication"} {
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

func TestUnit_PluginMarketplaceResource_HTML200And404Guard(t *testing.T) {
	t.Parallel()
	mock := newMockMarketplaceServer(t)

	cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_marketplace" "test" {
  name        = "html-guard"
  source_type = "github"
  source_url  = "contoso/html-guard"
}
`, mock.url())

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mockProviderFactories(),
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig:   func() { mock.setReturnHTMLStatus(http.StatusOK) },
				Config:      cfg,
				ExpectError: regexp.MustCompile(`Unable to Read Plugin Marketplace`),
			},
			{
				PreConfig:   func() { mock.setReturnHTMLStatus(http.StatusNotFound) },
				Config:      cfg,
				ExpectError: regexp.MustCompile(`Unable to Read Plugin Marketplace`),
			},
			{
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

func TestUnit_PluginMarketplaceResource_ExternalOwnershipGuard(t *testing.T) {
	t.Parallel()
	mock := newMockMarketplaceServer(t)

	baseCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_marketplace" "owned" {
  name        = "ext-mp"
  source_type = "github"
  source_url  = "contoso/ext-mp"
  description = "initial"
}
`, mock.url())

	modifiedCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_marketplace" "owned" {
  name        = "ext-mp"
  source_type = "github"
  source_url  = "contoso/ext-mp"
  description = "attempted-update"
}
`, mock.url())

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mockProviderFactories(),
		Steps: []resource.TestStep{
			{Config: baseCfg},
			{
				PreConfig: func() {
					mock.mu.Lock()
					defer mock.mu.Unlock()
					rec := mock.items["ext-mp"]
					rec.env.Properties.SourcePluginInstallation = "contoso/sre-plugin@1.0.0"
					rec.env.Properties.WorkspacePath = "/workspace/marketplaces/ext-mp"
				},
				Config:      modifiedCfg,
				ExpectError: regexp.MustCompile(`Externally Managed Plugin marketplace`),
			},
			{
				Config:  fmt.Sprintf("provider \"sreagent\" {\n  endpoint = %q\n}\n", mock.url()),
				Destroy: false,
			},
		},
		CheckDestroy: func(_ *terraform.State) error {
			if mock.deletes() != 0 {
				return fmt.Errorf("expected 0 remote DELETE calls for externally owned plugin marketplace, got %d", mock.deletes())
			}
			if !mock.exists("ext-mp") {
				return fmt.Errorf("expected externally owned plugin marketplace to remain intact on server")
			}
			return nil
		},
	})
}

func TestUnit_PluginMarketplaceResource_Validation(t *testing.T) {
	t.Parallel()
	mock := newMockMarketplaceServer(t)

	cases := []struct {
		name    string
		hcl     string
		wantErr *regexp.Regexp
	}{
		{
			name: "invalid source_type rejected",
			hcl: `
resource "sreagent_plugin_marketplace" "bad" {
  name        = "bad-type"
  source_type = "svn"
  source_url  = "contoso/sre-plugins"
}`,
			wantErr: regexp.MustCompile(`value must be one of`),
		},
		{
			name: "cleartext http source_url rejected",
			hcl: `
resource "sreagent_plugin_marketplace" "bad" {
  name        = "bad-http"
  source_type = "git-url"
  source_url  = "http://github.com/contoso/sre-plugins"
}`,
			wantErr: regexp.MustCompile(`https://`),
		},
		{
			name: "embedded user:pass in url rejected",
			hcl: `
resource "sreagent_plugin_marketplace" "bad" {
  name        = "bad-creds"
  source_type = "git-url"
  source_url  = "https://user:secret@github.com/contoso/sre-plugins"
}`,
			wantErr: regexp.MustCompile(`Embedded Credentials Not Allowed`),
		},
		{
			name: "embedded token in url rejected",
			hcl: `
resource "sreagent_plugin_marketplace" "bad" {
  name        = "bad-token"
  source_type = "github"
  source_url  = "https://ghp_exampletoken@github.com/contoso/sre-plugins"
}`,
			wantErr: regexp.MustCompile(`Embedded Credentials Not Allowed`),
		},
		{
			name: "embedded userinfo in shorthand rejected",
			hcl: `
resource "sreagent_plugin_marketplace" "bad" {
  name        = "bad-shorthand-creds"
  source_type = "github"
  source_url  = "user:pass@contoso/sre-plugins"
}`,
			wantErr: regexp.MustCompile(`Embedded Credentials Not Allowed`),
		},
		{
			name: "trailing slash in shorthand rejected",
			hcl: `
resource "sreagent_plugin_marketplace" "bad" {
  name        = "bad-shorthand-slash"
  source_type = "github"
  source_url  = "contoso/sre-plugins/"
}`,
			wantErr: regexp.MustCompile(`Invalid Plugin Marketplace Source URL`),
		},
		{
			name: "leading hyphen segment in shorthand rejected",
			hcl: `
resource "sreagent_plugin_marketplace" "bad" {
  name        = "bad-shorthand-hyphen"
  source_type = "github"
  source_url  = "contoso/-sre-plugins"
}`,
			wantErr: regexp.MustCompile(`Invalid Plugin Marketplace Source URL`),
		},
		{
			name: "query string in url rejected",
			hcl: `
resource "sreagent_plugin_marketplace" "bad" {
  name        = "bad-query"
  source_type = "git-url"
  source_url  = "https://github.com/contoso/sre-plugins?token=abc"
}`,
			wantErr: regexp.MustCompile(`query\s+parameters or fragments`),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := fmt.Sprintf("provider \"sreagent\" {\n  endpoint = %q\n}\n%s", mock.url(), tc.hcl)
			resource.UnitTest(t, resource.TestCase{
				ProtoV6ProviderFactories: mockProviderFactories(),
				Steps: []resource.TestStep{
					contract.ExpectErrorStep(cfg, tc.wantErr),
				},
			})
		})
	}
}

func TestUnit_PluginMarketplaceDataSources(t *testing.T) {
	t.Parallel()
	mock := newMockMarketplaceServer(t)

	mock.seed(client.PluginMarketplaceEnvelope{
		Name: "zeta-mp",
		Properties: client.PluginMarketplaceProperties{
			SourceType:  "github",
			SourceURL:   "contoso/zeta-plugins",
			Description: stringPtr("Zeta plugin catalog."),
			Owner: &client.PluginMarketplaceOwner{
				Name:  "Zeta Team",
				Email: stringPtr("zeta@contoso.example"),
			},
			CloneStatus:      "Ready",
			CloneOperationID: "22222222-3333-4444-5555-666666666666",
			Authentication: &client.PluginMarketplaceAuthentication{
				Mode: "shared",
				Connection: &client.PluginMarketplaceAuthenticationConnection{
					Provider:  "gitHub",
					IsHealthy: boolPtr(true),
				},
			},
		},
	}, nil)

	mock.seed(client.PluginMarketplaceEnvelope{
		Name: "alpha-mp",
		Properties: client.PluginMarketplaceProperties{
			SourceType:       "git-url",
			SourceURL:        "https://dev.azure.com/contoso/ops/_git/alpha-plugins",
			CloneStatus:      "Ready",
			CloneOperationID: "33333333-4444-5555-6666-777777777777",
			Authentication: &client.PluginMarketplaceAuthentication{
				Mode: "shared",
				Connection: &client.PluginMarketplaceAuthenticationConnection{
					Provider:  "azureDevOps",
					IsHealthy: boolPtr(true),
				},
			},
		},
	}, nil)

	cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

data "sreagent_plugin_marketplace" "zeta" {
  name = "zeta-mp"
}

data "sreagent_plugin_marketplaces" "all" {}
`, mock.url())

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mockProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("data.sreagent_plugin_marketplace.zeta", "name", "zeta-mp"),
					resource.TestCheckResourceAttr("data.sreagent_plugin_marketplace.zeta", "source_type", "github"),
					resource.TestCheckResourceAttr("data.sreagent_plugin_marketplace.zeta", "source_url", "contoso/zeta-plugins"),
					resource.TestCheckResourceAttr("data.sreagent_plugin_marketplace.zeta", "description", "Zeta plugin catalog."),
					resource.TestCheckResourceAttr("data.sreagent_plugin_marketplace.zeta", "owner.name", "Zeta Team"),
					resource.TestCheckResourceAttr("data.sreagent_plugin_marketplace.zeta", "owner.email", "zeta@contoso.example"),
					resource.TestCheckResourceAttr("data.sreagent_plugin_marketplace.zeta", "clone_status", "Cloning"),
					resource.TestCheckResourceAttr("data.sreagent_plugin_marketplace.zeta", "clone_operation_id", "22222222-3333-4444-5555-666666666666"),
					resource.TestCheckResourceAttr("data.sreagent_plugin_marketplace.zeta", "authentication_mode", "shared"),
					resource.TestCheckResourceAttr("data.sreagent_plugin_marketplace.zeta", "authentication_provider", "gitHub"),
					resource.TestCheckResourceAttr("data.sreagent_plugin_marketplace.zeta", "authentication_healthy", "true"),
					// Plural list must be sorted deterministically by name (alpha-mp before zeta-mp).
					resource.TestCheckResourceAttr("data.sreagent_plugin_marketplaces.all", "plugin_marketplaces.#", "2"),
					resource.TestCheckResourceAttr("data.sreagent_plugin_marketplaces.all", "plugin_marketplaces.0.name", "alpha-mp"),
					resource.TestCheckResourceAttr("data.sreagent_plugin_marketplaces.all", "plugin_marketplaces.0.source_type", "git-url"),
					resource.TestCheckResourceAttr("data.sreagent_plugin_marketplaces.all", "plugin_marketplaces.0.authentication_provider", "azureDevOps"),
					resource.TestCheckResourceAttr("data.sreagent_plugin_marketplaces.all", "plugin_marketplaces.1.name", "zeta-mp"),
				),
			},
		},
	})
}

func TestUnit_PluginMarketplaceResource_OwnerNameTrailingSpaces(t *testing.T) {
	t.Parallel()
	mock := newMockMarketplaceServer(t)

	cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_marketplace" "spaced" {
  name        = "spaced-owner"
  source_type = "github"
  source_url  = "contoso/spaced-plugins"
  owner = {
    name = "Platform Team "
  }
}
`, mock.url())

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mockProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check:  resource.TestCheckResourceAttr("sreagent_plugin_marketplace.spaced", "owner.name", "Platform Team "),
			},
			contract.EmptyPlanStep(cfg),
		},
	})
}

func assertNoMarketplaceSecretInState(forbidden ...string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		raw, err := json.Marshal(s)
		if err != nil {
			return fmt.Errorf("marshaling state: %w", err)
		}
		text := string(raw)
		for _, secret := range forbidden {
			if strings.Contains(text, secret) {
				return fmt.Errorf("write-only PAT leaked into Terraform state")
			}
		}
		return nil
	}
}

func TestUnit_PluginMarketplaceResource_WriteOnlyCredentials(t *testing.T) {
	t.Parallel()
	mock := newMockMarketplaceServer(t)

	const (
		patV1 = "ghp_mkt_unit_secret_alpha_001"
		patV2 = "ghp_mkt_unit_secret_beta_002"
	)

	createPatCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_marketplace" "priv" {
  name        = "priv-mp"
  source_type = "github"
  source_url  = "contoso/private-plugins"
  description = "v1"

  credentials = {
    auth_method    = "pat"
    pat_wo         = %q
    pat_wo_version = 1
  }
}

data "sreagent_plugin_marketplace" "read" {
  name       = sreagent_plugin_marketplace.priv.name
  depends_on = [sreagent_plugin_marketplace.priv]
}
`, mock.url(), patV1)

	metaUpdateCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_marketplace" "priv" {
  name        = "priv-mp"
  source_type = "github"
  source_url  = "contoso/private-plugins"
  description = "v2 metadata only"

  credentials = {
    auth_method    = "pat"
    pat_wo         = %q
    pat_wo_version = 1
  }
}
`, mock.url(), patV1)

	rotatePatCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_marketplace" "priv" {
  name        = "priv-mp"
  source_type = "github"
  source_url  = "contoso/private-plugins"
  description = "v2 metadata only"

  credentials = {
    auth_method    = "pat"
    pat_wo         = %q
    pat_wo_version = 2
  }
}
`, mock.url(), patV2)

	clearByOmitCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_marketplace" "priv" {
  name        = "priv-mp"
  source_type = "github"
  source_url  = "contoso/private-plugins"
  description = "v3 cleared"
}
`, mock.url())

	explicitHostDefaultCfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_marketplace" "priv" {
  name        = "priv-mp"
  source_type = "github"
  source_url  = "contoso/private-plugins"
  description = "v4 explicit host-default"

  credentials = {
    auth_method = "host-default"
  }
}
`, mock.url())

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mockProviderFactories(),
		Steps: []resource.TestStep{
			// Create with PAT v1: pat_wo must be null in state and server stores patV1.
			{
				Config: createPatCfg,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("sreagent_plugin_marketplace.priv", tfjsonpath.New("credentials").AtMapKey("pat_wo"), knownvalue.Null()),
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_plugin_marketplace.priv", "credentials.auth_method", "pat"),
					resource.TestCheckNoResourceAttr("sreagent_plugin_marketplace.priv", "credentials.pat_wo"),
					resource.TestCheckResourceAttr("sreagent_plugin_marketplace.priv", "credentials.pat_wo_version", "1"),
					resource.TestCheckResourceAttr("data.sreagent_plugin_marketplace.read", "credentials.auth_method", "pat"),
					assertNoMarketplaceSecretInState(patV1, patV2),
					func(_ *terraform.State) error {
						mock.mu.Lock()
						defer mock.mu.Unlock()
						if mock.items["priv-mp"].storedPAT != patV1 {
							return fmt.Errorf("expected stored PAT v1 on server")
						}
						return nil
					},
				),
			},
			contract.EmptyPlanStep(createPatCfg),
			// Metadata-only Update: PUT must omit credentials, preserving stored PAT v1 without resending.
			{
				Config: metaUpdateCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_plugin_marketplace.priv", plancheck.ResourceActionUpdate),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("sreagent_plugin_marketplace.priv", tfjsonpath.New("credentials").AtMapKey("pat_wo"), knownvalue.Null()),
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_plugin_marketplace.priv", "description", "v2 metadata only"),
					resource.TestCheckResourceAttr("sreagent_plugin_marketplace.priv", "credentials.pat_wo_version", "1"),
					assertNoMarketplaceSecretInState(patV1, patV2),
					func(_ *terraform.State) error {
						props := mock.lastPutProps()
						if _, sent := props["credentials"]; sent {
							return fmt.Errorf("metadata-only update should omit credentials key on PUT, got %v", props)
						}
						mock.mu.Lock()
						defer mock.mu.Unlock()
						if mock.items["priv-mp"].storedPAT != patV1 {
							return fmt.Errorf("expected stored PAT v1 to remain preserved on server")
						}
						return nil
					},
				),
			},
			contract.EmptyPlanStep(metaUpdateCfg),
			// Rotate PAT via pat_wo_version 1 -> 2.
			{
				Config: rotatePatCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_plugin_marketplace.priv", plancheck.ResourceActionUpdate),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("sreagent_plugin_marketplace.priv", tfjsonpath.New("credentials").AtMapKey("pat_wo"), knownvalue.Null()),
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_plugin_marketplace.priv", "credentials.pat_wo_version", "2"),
					assertNoMarketplaceSecretInState(patV1, patV2),
					func(_ *terraform.State) error {
						mock.mu.Lock()
						defer mock.mu.Unlock()
						if mock.items["priv-mp"].storedPAT != patV2 {
							return fmt.Errorf("expected rotated PAT v2 on server")
						}
						return nil
					},
				),
			},
			// Clear credentials by removing the credentials block: sends {authMethod: "host-default"} and normalizes to null.
			{
				Config: clearByOmitCfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_plugin_marketplace.priv", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckNoResourceAttr("sreagent_plugin_marketplace.priv", "credentials.auth_method"),
					assertNoMarketplaceSecretInState(patV1, patV2),
					func(_ *terraform.State) error {
						props := mock.lastPutProps()
						var sentCreds client.PluginMarketplaceCredentials
						if err := json.Unmarshal(props["credentials"], &sentCreds); err != nil {
							return fmt.Errorf("expected explicit host-default credentials on clear PUT: %w", err)
						}
						if sentCreds.AuthMethod != "host-default" || sentCreds.PAT != "" {
							return fmt.Errorf("unexpected clear credentials payload: %+v", sentCreds)
						}
						mock.mu.Lock()
						defer mock.mu.Unlock()
						if mock.items["priv-mp"].storedPAT != "" {
							return fmt.Errorf("expected stored PAT to be cleared on server")
						}
						return nil
					},
				),
			},
			contract.EmptyPlanStep(clearByOmitCfg),
			// Explicit host-default credentials block stays free of drift.
			{
				Config: explicitHostDefaultCfg,
				Check:  resource.TestCheckResourceAttr("sreagent_plugin_marketplace.priv", "credentials.auth_method", "host-default"),
			},
			contract.EmptyPlanStep(explicitHostDefaultCfg),
		},
	})
}

func TestUnit_PluginMarketplaceResource_OutOfBandPatPreservedWhenCredentialsOmitted(t *testing.T) {
	t.Parallel()
	mock := newMockMarketplaceServer(t)

	const oobPAT = "ghp_oob_portal_secret_999"

	v1Cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_marketplace" "oob" {
  name        = "oob-pat-mp"
  source_type = "github"
  source_url  = "contoso/oob-plugins"
  description = "v1"
}
`, mock.url())

	v2Cfg := fmt.Sprintf(`
provider "sreagent" {
  endpoint = %q
}

resource "sreagent_plugin_marketplace" "oob" {
  name        = "oob-pat-mp"
  source_type = "github"
  source_url  = "contoso/oob-plugins"
  description = "v2 description update"
}
`, mock.url())

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: mockProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config: v1Cfg,
				Check:  resource.TestCheckNoResourceAttr("sreagent_plugin_marketplace.oob", "credentials.auth_method"),
			},
			// Configure a PAT out of band (e.g., via portal) and verify refresh produces an empty plan.
			{
				PreConfig: func() {
					mock.mu.Lock()
					defer mock.mu.Unlock()
					rec := mock.items["oob-pat-mp"]
					rec.env.Properties.Credentials = &client.PluginMarketplaceCredentials{AuthMethod: "pat"}
					rec.storedPAT = oobPAT
				},
				Config: v1Cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectEmptyPlan(),
					},
				},
			},
			// Update description without declaring credentials: PUT must omit credentials and preserve the out-of-band PAT.
			{
				Config: v2Cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("sreagent_plugin_marketplace.oob", plancheck.ResourceActionUpdate),
					},
				},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_plugin_marketplace.oob", "description", "v2 description update"),
					resource.TestCheckNoResourceAttr("sreagent_plugin_marketplace.oob", "credentials.auth_method"),
					assertNoMarketplaceSecretInState(oobPAT),
					func(_ *terraform.State) error {
						props := mock.lastPutProps()
						if _, sent := props["credentials"]; sent {
							return fmt.Errorf("expected Update PUT to omit credentials when preserving out-of-band PAT, got %v", props)
						}
						mock.mu.Lock()
						defer mock.mu.Unlock()
						rec := mock.items["oob-pat-mp"]
						if rec.storedPAT != oobPAT {
							return fmt.Errorf("expected out-of-band PAT to be preserved, got %q", rec.storedPAT)
						}
						if rec.env.Properties.Credentials == nil || rec.env.Properties.Credentials.AuthMethod != "pat" {
							return fmt.Errorf("expected server authMethod to remain pat, got %+v", rec.env.Properties.Credentials)
						}
						return nil
					},
				),
			},
			contract.EmptyPlanStep(v2Cfg),
			// Importing a marketplace with an out-of-band PAT also keeps credentials null so HCL without credentials stays drift-free.
			{
				ResourceName:                         "sreagent_plugin_marketplace.oob",
				ImportState:                          true,
				ImportStateId:                        "oob-pat-mp",
				ImportStateVerify:                    true,
				ImportStateVerifyIdentifierAttribute: "name",
			},
		},
	})
}
