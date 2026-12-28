// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package mcp_server_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/terraform-provider-sreagent/internal/services/mcp_server"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

const (
	testAddress = "sreagent_mcp_server.test"
	basePath    = "/api/v2/extendedAgent/connectors/"
)

type storedConnector struct {
	Type     string
	Identity string
	Source   string
	Extended map[string]any
}

type mockMCPServer struct {
	mu          sync.Mutex
	connectors  map[string]storedConnector
	deleteCount int
	server      *httptest.Server
}

func newMockMCPServer(t *testing.T) *mockMCPServer {
	t.Helper()
	m := &mockMCPServer{connectors: map[string]storedConnector{}}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockMCPServer) handle(w http.ResponseWriter, r *http.Request) {
	m.mu.Lock()
	defer m.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	name := strings.TrimPrefix(r.URL.Path, basePath)
	current, exists := m.connectors[name]

	switch r.Method {
	case http.MethodPut:
		var body struct {
			Properties struct {
				DataConnectorType  string         `json:"dataConnectorType"`
				Identity           string         `json:"identity"`
				ExtendedProperties map[string]any `json:"extendedProperties"`
			} `json:"properties"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		extended := maps.Clone(body.Properties.ExtendedProperties)
		for k, v := range extended {
			if v == nil {
				extended[k] = current.Extended[k]
			}
		}
		m.connectors[name] = storedConnector{Type: body.Properties.DataConnectorType, Identity: body.Properties.Identity, Source: "Agent", Extended: extended}
	case http.MethodDelete:
		m.deleteCount++
		delete(m.connectors, name)
		w.WriteHeader(http.StatusNoContent)
		return
	default:
		if !exists {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
			return
		}
	}

	stored := m.connectors[name]
	returned := map[string]bool{"authType": true, "scopes": true, "requireApprovalTools": true, "toolsVisibleToMetaAgent": true, "sourcePluginInstallation": true}
	masked := map[string]any{}
	for k, v := range stored.Extended {
		if masked[k] = nil; returned[k] {
			masked[k] = v
		}
	}
	_ = json.NewEncoder(w).Encode(map[string]any{
		"name": name, "type": "AgentConnector",
		"properties": map[string]any{
			"dataConnectorType": stored.Type, "identity": stored.Identity, "source": stored.Source,
			"endpoint": nil, "extendedProperties": masked,
		},
	})
}

func (m *mockMCPServer) edit(name string, change func(*storedConnector)) {
	m.mu.Lock()
	defer m.mu.Unlock()
	c := m.connectors[name]
	change(&c)
	m.connectors[name] = c
}

// expectExtended checks the exact extended properties that the server stored for "docs".
func (m *mockMCPServer) expectExtended(want map[string]any) resource.TestCheckFunc {
	return func(_ *terraform.State) error {
		m.mu.Lock()
		defer m.mu.Unlock()
		if got := m.connectors["docs"].Extended; !reflect.DeepEqual(got, want) {
			return fmt.Errorf("stored extendedProperties = %v, want %v", got, want)
		}
		return nil
	}
}

func mcpConfig(name, body string) string {
	return fmt.Sprintf("\nresource \"sreagent_mcp_server\" \"test\" {\n  name = %q\n%s\n}\n", name, body)
}

func TestUnit_MCPServerResource_LifecycleContract(t *testing.T) {
	t.Parallel()

	srv := newMockMCPServer(t)
	provider := providertest.ProviderBlock(srv.server.URL)
	const data = "data.sreagent_mcp_server.read"

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		ProtoV6ProviderFactories: providertest.ProviderFactories(mcp_server.NewResource, mcp_server.NewDataSource),
		ResourceAddress:          testAddress,
		CreateConfig: provider + mcpConfig("docs", `
  endpoint = "https://mcp.example.com/mcp"
`),
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(testAddress, "transport", "http"),
			resource.TestCheckResourceAttr(testAddress, "auth_type", "None"),
			resource.TestCheckResourceAttr(testAddress, "header_names.#", "0"),
			srv.expectExtended(map[string]any{
				"type": "http", "endpoint": "https://mcp.example.com/mcp", "authType": "None", "toolsVisibleToMetaAgent": []any{},
			}),
		},
		UpdateConfig: provider + mcpConfig("docs", `
  endpoint                    = "https://mcp2.example.com/mcp"
  auth_type                   = "CustomHeaders"
  headers_wo                  = { "X-Api-Key" = "secret", "X-Team" = "sre" }
  credentials_wo_version      = 1
  require_approval_tools      = ["delete_page"]
  tools_visible_to_meta_agent = ["*"]
`) + `
data "sreagent_mcp_server" "read" {
  name       = sreagent_mcp_server.test.name
  depends_on = [sreagent_mcp_server.test]
}
`,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckNoResourceAttr(testAddress, "headers_wo.%"),
			resource.TestCheckResourceAttr(testAddress, "header_names.#", "2"),
			resource.TestCheckResourceAttr(data, "auth_type", "CustomHeaders"),
			resource.TestCheckTypeSetElemAttr(data, "header_names.*", "X-Api-Key"),
			resource.TestCheckTypeSetElemAttr(data, "require_approval_tools.*", "delete_page"),
			resource.TestCheckTypeSetElemAttr(data, "tools_visible_to_meta_agent.*", "*"),
			srv.expectExtended(map[string]any{
				"type": "http", "endpoint": "https://mcp2.example.com/mcp", "authType": "CustomHeaders", "X-Api-Key": "secret", "X-Team": "sre",
				"requireApprovalTools": []any{"delete_page"}, "toolsVisibleToMetaAgent": []any{"*"},
			}),
		},
		ImportStateID:                        "docs",
		ImportStateVerifyIdentifierAttribute: "name",
		ImportStateVerifyIgnore:              []string{"endpoint", "credentials_wo_version"},
		MutateOutOfBand: func() {
			srv.edit("docs", func(c *storedConnector) { c.Extended["X-Added"] = "outside" })
		},
		DeleteOutOfBand: func() {
			srv.mu.Lock()
			defer srv.mu.Unlock()
			delete(srv.connectors, "docs")
		},
		ReplaceConfig: provider + mcpConfig("docs-v2", `
  endpoint = "https://mcp.example.com/mcp"
`),
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr(testAddress, "name", "docs-v2"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			srv.mu.Lock()
			defer srv.mu.Unlock()
			if len(srv.connectors) != 0 {
				return fmt.Errorf("expected no remaining connectors, found %d", len(srv.connectors))
			}
			return nil
		},
	})
}

func TestUnit_MCPServerResource_AuthAndTransportPayloads(t *testing.T) {
	t.Parallel()

	const identity = "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/rg/providers/Microsoft.ManagedIdentity/userAssignedIdentities/id-mcp"
	srv := newMockMCPServer(t)
	provider := providertest.ProviderBlock(srv.server.URL)
	step := func(body string, want map[string]any, checks ...resource.TestCheckFunc) resource.TestStep {
		want["toolsVisibleToMetaAgent"] = []any{}
		return resource.TestStep{
			Config: provider + mcpConfig("docs", body),
			Check:  resource.ComposeAggregateTestCheckFunc(append(checks, srv.expectExtended(want))...),
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
		}
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(mcp_server.NewResource, mcp_server.NewDataSource),
		Steps: []resource.TestStep{
			step(`
  endpoint               = "https://mcp.example.com"
  auth_type              = "BearerToken"
  bearer_token_wo        = "token-1"
  credentials_wo_version = 1`,
				map[string]any{"type": "http", "endpoint": "https://mcp.example.com", "authType": "BearerToken", "bearerToken": "token-1"},
				resource.TestCheckNoResourceAttr(testAddress, "bearer_token_wo")),
			step(`
  endpoint               = "https://mcp.example.com"
  auth_type              = "BearerToken"
  bearer_token_wo        = "token-2"
  credentials_wo_version = 2`,
				map[string]any{"type": "http", "endpoint": "https://mcp.example.com", "authType": "BearerToken", "bearerToken": "token-2"}),
			step(`
  endpoint    = "https://mcp.example.com"
  auth_type   = "AzureARM"
  identity    = "`+identity+`"
  token_scope = "https://management.azure.com/.default"`,
				map[string]any{"type": "http", "endpoint": "https://mcp.example.com", "authType": "AzureARM", "armScope": "https://management.azure.com/.default"},
				resource.TestCheckResourceAttr(testAddress, "identity", identity)),
			step(`
  endpoint               = "https://mcp.example.com"
  auth_type              = "StaticOAuth"
  scopes                 = ["write", "read"]
  oauth_client_id        = "client"
  oauth_client_secret_wo = "secret"
  credentials_wo_version = 3`,
				map[string]any{"type": "http", "endpoint": "https://mcp.example.com", "authType": "StaticOAuth", "scopes": []any{"read", "write"}, "oauthClientId": "client", "oauthClientSecret": "secret"},
				resource.TestCheckNoResourceAttr(testAddress, "identity")),
			step(`
  transport              = "stdio"
  command                = "npx"
  args                   = ["-y", "@example/mcp-server"]
  env                    = { LOG_LEVEL = "debug" }
  env_wo                 = { API_KEY = "secret" }
  credentials_wo_version = 4`,
				map[string]any{"type": "stdio", "command": "npx", "args": []any{"-y", "@example/mcp-server"}, "envs": map[string]any{"LOG_LEVEL": "debug", "API_KEY": "secret"}},
				resource.TestCheckResourceAttr(testAddress, "auth_type", "None"),
				resource.TestCheckResourceAttr(testAddress, "env.%", "1")),
		},
	})
}

func TestUnit_MCPServerResource_ImportSendsConfiguredValues(t *testing.T) {
	t.Parallel()

	srv := newMockMCPServer(t)
	srv.connectors["docs"] = storedConnector{Type: "Mcp", Source: "Agent", Extended: map[string]any{
		"type": "http", "endpoint": "https://old.example.com", "authType": "bearer", "bearerToken": "old", "selectedTools": []any{"a"},
	}}
	config := providertest.ProviderBlock(srv.server.URL) + mcpConfig("docs", `
  endpoint               = "https://mcp.example.com"
  auth_type              = "BearerToken"
  bearer_token_wo        = "new"
  credentials_wo_version = 1
`)
	update := resource.TestStep{
		Config: config,
		ConfigPlanChecks: resource.ConfigPlanChecks{
			PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(testAddress, plancheck.ResourceActionUpdate)},
			PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
		},
		Check: resource.ComposeAggregateTestCheckFunc(
			resource.TestCheckNoResourceAttr(testAddress, "bearer_token_wo"),
			resource.TestCheckResourceAttr(testAddress, "credentials_wo_version", "1"),
			srv.expectExtended(map[string]any{
				"type": "http", "endpoint": "https://mcp.example.com", "authType": "BearerToken", "bearerToken": "new",
				"selectedTools": []any{"a"}, "toolsVisibleToMetaAgent": []any{},
			}),
		),
	}
	repair := update
	repair.PreConfig = func() {
		srv.edit("docs", func(c *storedConnector) { delete(c.Extended, "bearerToken") })
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(mcp_server.NewResource, mcp_server.NewDataSource),
		Steps: []resource.TestStep{
			{
				Config:             config,
				ResourceName:       testAddress,
				ImportState:        true,
				ImportStateId:      "docs",
				ImportStatePersist: true,
			},
			update,
			repair,
		},
	})
}

func TestUnit_MCPServerResource_ApplyOwnershipGuard(t *testing.T) {
	t.Parallel()

	var gets atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("unexpected %s for externally managed connector", r.Method)
			w.WriteHeader(http.StatusForbidden)
			return
		}
		gets.Add(1)
		_, _ = w.Write([]byte(`{"name":"docs","properties":{"dataConnectorType":"Mcp","source":"AgentSpace"}}`))
	}))
	defer srv.Close()

	ctx := t.Context()
	server, err := providertest.ProviderFactories(mcp_server.NewResource)["sreagent"]()
	if err != nil {
		t.Fatal(err)
	}
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{
		Config: &tfprotov6.DynamicValue{JSON: []byte(fmt.Sprintf(`{"endpoint":%q}`, srv.URL))},
	})
	if err != nil || len(configured.Diagnostics) > 0 {
		t.Fatalf("ConfigureProvider: %v, %v", configured, err)
	}
	const typeName = "sreagent_mcp_server"
	prior := &tfprotov6.DynamicValue{JSON: []byte(`{"name":"docs","endpoint":"https://mcp.example.com"}`)}
	updated := &tfprotov6.DynamicValue{JSON: []byte(`{"name":"docs","endpoint":"https://new.example.com"}`)}
	deleted := &tfprotov6.DynamicValue{JSON: []byte("null")}
	read, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: typeName, CurrentState: prior})
	if err != nil || len(read.Private) == 0 {
		t.Fatalf("ReadResource did not save private ownership: %v, %v", read, err)
	}
	for _, tc := range []struct {
		plan     *tfprotov6.DynamicValue
		private  []byte
		wantGets int32
		severity tfprotov6.DiagnosticSeverity
	}{
		{updated, read.Private, 0, tfprotov6.DiagnosticSeverityError},
		{deleted, read.Private, 0, tfprotov6.DiagnosticSeverityWarning},
		{updated, nil, 1, tfprotov6.DiagnosticSeverityError},
		{deleted, nil, 1, tfprotov6.DiagnosticSeverityWarning},
	} {
		gets.Store(0)
		resp, err := server.ApplyResourceChange(ctx, &tfprotov6.ApplyResourceChangeRequest{
			TypeName: typeName, PriorState: prior, PlannedState: tc.plan, Config: tc.plan, PlannedPrivate: tc.private,
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(resp.Diagnostics) != 1 || resp.Diagnostics[0].Severity != tc.severity || !strings.Contains(resp.Diagnostics[0].Summary, "Externally Managed") {
			t.Fatalf("expected an ownership diagnostic, got %v", resp.Diagnostics)
		}
		if got := gets.Load(); got != tc.wantGets {
			t.Errorf("GET calls = %d, want %d", got, tc.wantGets)
		}
	}
}

func TestUnit_MCPServerResource_ExternalOwnershipGuard(t *testing.T) {
	t.Parallel()

	srv := newMockMCPServer(t)
	srv.connectors["taken"] = storedConnector{Type: "KustoClient", Source: "Agent"}
	provider := providertest.ProviderBlock(srv.server.URL)
	const endpoint = `  endpoint = "https://mcp.example.com"`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(mcp_server.NewResource, mcp_server.NewDataSource),
		Steps: []resource.TestStep{
			{
				Config:      provider + mcpConfig("taken", endpoint),
				ExpectError: regexp.MustCompile(`Already Exists`),
			},
			{
				Config: provider + mcpConfig("docs", endpoint),
			},
			{
				PreConfig: func() {
					srv.edit("docs", func(c *storedConnector) {
						c.Extended["sourcePluginInstallation"] = "contoso/sre-plugin@1.0.0"
					})
				},
				Config:      provider + mcpConfig("docs", `  endpoint = "https://changed.example.com"`),
				ExpectError: regexp.MustCompile(`Externally Managed MCP server[\s\S]*docs`),
			},
			{
				Config:  provider + mcpConfig("docs", endpoint),
				Destroy: true,
			},
		},
	})

	if srv.deleteCount != 0 {
		t.Fatalf("expected no DELETE calls for an externally owned MCP server, got %d", srv.deleteCount)
	}
}

func TestUnit_MCPServerResource_ValidationHidesCredentials(t *testing.T) {
	t.Parallel()

	server, err := providertest.ProviderFactories(mcp_server.NewResource)["sreagent"]()
	if err != nil {
		t.Fatal(err)
	}
	check := func(cfg, wantSummary string) {
		t.Helper()
		resp, err := server.ValidateResourceConfig(t.Context(), &tfprotov6.ValidateResourceConfigRequest{
			TypeName: "sreagent_mcp_server", Config: &tfprotov6.DynamicValue{JSON: []byte(cfg)},
		})
		if err != nil {
			t.Fatal(err)
		}
		var found bool
		for _, d := range resp.Diagnostics {
			found = found || d.Summary == wantSummary
			text := d.Summary + d.Detail
			if strings.Contains(text, "private.example.com") || strings.Contains(text, "example-secret") {
				t.Error("validation exposed the endpoint or a credential")
			}
		}
		if !found {
			t.Errorf("expected %q diagnostic", wantSummary)
		}
	}
	for _, endpoint := range []string{
		"https://user:example-secret@private.example.com:%zz",
		"http://user:example-secret@private.example.com",
		"https://user:example-secret@private.example.com:8443",
		"https://user:example-secret@private.example.com",
		"https://private.example.com?key=example-secret#fragment",
	} {
		check(fmt.Sprintf(`{"name":"docs","endpoint":%q}`, endpoint), "Invalid MCP Server Endpoint")
	}
	check(`{"name":"docs","endpoint":"https://private.example.com","headers_wo":{"X-Key":"example-secret\n"},"credentials_wo_version":1}`, "Invalid HTTP Header Value")
	check(`{"name":"docs","endpoint":"https://private.example.com","bearer_token_wo":"example-secret","credentials_wo_version":1}`, "Invalid Attribute Combination")
}

func TestUnit_MCPServerResource_Validation(t *testing.T) {
	t.Parallel()

	provider := providertest.ProviderBlock("http://127.0.0.1:1")
	factories := providertest.ProviderFactories(mcp_server.NewResource)
	reject := func(name, body, pattern string) {
		t.Helper()
		providertest.ExpectConfigError(t, factories, provider+mcpConfig(name, body), regexp.MustCompile(pattern))
	}
	const endpoint = "endpoint = \"https://mcp.example.com\"\n"
	headers := func(authType, values string) string {
		return endpoint + "credentials_wo_version = 1\nauth_type = \"" + authType + "\"\nheaders_wo = {" + values + "}"
	}

	for _, name := range []string{"a", "1docs", "docs-", "docs_v2", "system-mcp-docs", strings.Repeat("a", 33)} {
		reject(name, endpoint, `Invalid MCP Server Name`)
	}
	for _, url := range []string{"http://mcp.example.com", "https://mcp.example.com:8443", "https://user:pw@mcp.example.com", "https://mcp.example.com#x", "mcp.example.com"} {
		reject("docs", fmt.Sprintf("endpoint = %q", url), `Invalid MCP Server Endpoint`)
	}
	for body, pattern := range map[string]string{
		"":                           `Missing Required endpoint`,
		endpoint + `command = "npx"`: `Invalid Attribute Combination`,
		`transport = "stdio"`:        `Missing Required command`,
		"transport = \"stdio\"\ncommand = \"npx\"\n" + endpoint:     `Invalid Attribute Combination`,
		endpoint + `auth_type = "BearerToken"`:                      `Missing Required bearer_token_wo`,
		endpoint + `auth_type = "CustomHeaders"`:                    `Missing Required headers_wo`,
		endpoint + `auth_type = "AzureARM"`:                         `(?s)Missing Required identity.*Missing Required token_scope`,
		endpoint + `auth_type = "StaticOAuth"`:                      `Missing Required oauth_client_id`,
		endpoint + `scopes = ["read"]`:                              `Invalid Attribute Combination`,
		endpoint + "auth_type = \"AzureARM\"\nidentity = \"my-id\"": `Invalid Managed Identity`,
		endpoint + `headers_wo = { "X-Key" = "v" }`:                 `credentials_wo_version`,
		"transport = \"stdio\"\ncommand = \"npx\"\ncredentials_wo_version = 1\nenv = { A = \"1\" }\nenv_wo = { A = \"2\" }": `Duplicate Environment Variable`,
		headers("CustomHeaders", `"Host" = "v"`):                   `set by the agent`,
		headers("CustomHeaders", `"Content-Type" = "v"`):           `set by the agent`,
		headers("CustomHeaders", `"Endpoint" = "v"`):               `reserved`,
		headers("CustomHeaders", `"Bad Name" = "v"`):               `Invalid HTTP Header Name`,
		headers("CustomHeaders", `"X-Key" = "a", "x-key" = "b"`):   `Duplicate HTTP Header Name`,
		headers("CustomHeaders", `"X-Key" = "a\nb"`):               `Invalid HTTP Header Value`,
		headers("StaticOAuth", `"Authorization" = "Basic secret"`): `Conflicting Authorization Header`,
	} {
		reject("docs", body, pattern)
	}
}
