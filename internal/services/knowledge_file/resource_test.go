// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package knowledge_file_test

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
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
	"github.com/microsoft/terraform-provider-sreagent/internal/services/knowledge_file"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

type mockConnector struct {
	name       string
	properties map[string]any
	content    []byte
}

// mockKnowledgeFileServer simulates /api/v2/extendedAgent/connectors: case-insensitive names,
// server-computed file metadata, and GET responses that never include file content.
type mockKnowledgeFileServer struct {
	mu               sync.Mutex
	items            map[string]*mockConnector
	putCount         int
	deleteCount      int
	uploadSeq        int
	returnHTMLStatus int
	failAfterPut     bool
	lastPutProps     map[string]any
	server           *httptest.Server
}

func newMockKnowledgeFileServer(t *testing.T) *mockKnowledgeFileServer {
	t.Helper()
	m := &mockKnowledgeFileServer{items: make(map[string]*mockConnector)}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockKnowledgeFileServer) url() string { return m.server.URL }

func (m *mockKnowledgeFileServer) seed(name string, props map[string]any) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.items[strings.ToLower(name)] = &mockConnector{name: name, properties: props}
}

func (m *mockKnowledgeFileServer) get(name string) (*mockConnector, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item, ok := m.items[strings.ToLower(name)]
	return item, ok
}

func (m *mockKnowledgeFileServer) remove(name string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.items, strings.ToLower(name))
}

func (m *mockKnowledgeFileServer) puts() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.putCount
}

func (m *mockKnowledgeFileServer) deletes() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.deleteCount
}

func (m *mockKnowledgeFileServer) setReturnHTMLStatus(status int) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.returnHTMLStatus = status
}

// reuploadOutOfBand simulates another client replacing the file content.
func (m *mockKnowledgeFileServer) reuploadOutOfBand(name string, content []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	item := m.items[strings.ToLower(name)]
	m.uploadSeq++
	ext := item.properties["extendedProperties"].(map[string]any)
	ext["fileSize"] = len(content)
	ext["lastModifiedAt"] = fmt.Sprintf("2026-12-18T00:00:%02dZ", m.uploadSeq)
	item.content = content
}

func (m *mockKnowledgeFileServer) envelope(item *mockConnector) map[string]any {
	return map[string]any{"name": item.name, "type": "KnowledgeItem", "properties": item.properties}
}

func (m *mockKnowledgeFileServer) handle(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+providertest.MockToken {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	m.mu.Lock()
	defer m.mu.Unlock()

	if m.returnHTMLStatus != 0 {
		w.Header().Set("Content-Type", "text/html")
		w.WriteHeader(m.returnHTMLStatus)
		_, _ = w.Write([]byte("<!doctype html><html><body>SPA fallback</body></html>"))
		return
	}

	const prefix = "/api/v2/extendedAgent/connectors"
	if r.URL.Path == prefix && r.Method == http.MethodGet {
		items := make([]any, 0, len(m.items))
		for _, item := range m.items {
			items = append(items, m.envelope(item))
		}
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
	notFound := func() {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
	}

	switch r.Method {
	case http.MethodGet:
		item, ok := m.items[key]
		if !ok {
			notFound()
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(m.envelope(item))
	case http.MethodPut:
		var body struct {
			Properties map[string]any `json:"properties"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		m.putCount++
		m.uploadSeq++
		m.lastPutProps = body.Properties
		ext, _ := body.Properties["extendedProperties"].(map[string]any)
		encoded, hasContent := ext["fileContent"].(string)
		content, err := base64.StdEncoding.DecodeString(encoded)
		if existing, ok := m.items[key]; ok && !hasContent {
			// Like the live server, a PUT without fileContent keeps the stored bytes.
			content = existing.content
		}
		if err != nil {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"Invalid base64 in 'fileContent'."}`))
			return
		}
		createdAt := fmt.Sprintf("2026-12-18T00:00:%02dZ", m.uploadSeq)
		storedName := name
		if existing, ok := m.items[key]; ok {
			storedName = existing.name
			createdAt = existing.properties["extendedProperties"].(map[string]any)["createdAt"].(string)
		}
		props := map[string]any{}
		for k, v := range body.Properties {
			props[k] = v
		}
		props["dataSource"] = storedName
		props["source"] = "Agent"
		description, hasDescription := ext["description"]
		if existing, ok := m.items[key]; ok && !hasDescription {
			description = existing.properties["extendedProperties"].(map[string]any)["description"]
		}
		props["extendedProperties"] = map[string]any{
			"displayName":       ext["displayName"],
			"description":       description,
			"contentType":       ext["contentType"],
			"fileSize":          len(content),
			"createdAt":         createdAt,
			"lastModifiedAt":    fmt.Sprintf("2026-12-18T00:00:%02dZ", m.uploadSeq),
			"metadata.filename": ext["fileName"],
		}
		item := &mockConnector{name: storedName, properties: props, content: content}
		m.items[key] = item
		if m.failAfterPut {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"indexing failed"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(m.envelope(item))
	case http.MethodDelete:
		m.deleteCount++
		if _, ok := m.items[key]; !ok {
			notFound()
			return
		}
		delete(m.items, key)
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
	}
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

func TestUnit_KnowledgeFileResource_LifecycleContract(t *testing.T) {
	t.Parallel()

	srv := newMockKnowledgeFileServer(t)

	createCfg := providertest.ProviderBlock(srv.url()) + `
resource "sreagent_knowledge_file" "test" {
  name        = "contoso-architecture.md"
  description = "Contoso service map"
  content     = "# Contoso architecture\n"
}
`
	updateCfg := providertest.ProviderBlock(srv.url()) + `
resource "sreagent_knowledge_file" "test" {
  name      = "contoso-architecture.md"
  file_name = "contoso-architecture-v2.md"
  content   = "# Contoso architecture v2\n"
}

data "sreagent_knowledge_file" "read" {
  name       = sreagent_knowledge_file.test.name
  depends_on = [sreagent_knowledge_file.test]
}
`
	replaceCfg := providertest.ProviderBlock(srv.url()) + `
resource "sreagent_knowledge_file" "test" {
  name    = "contoso-runbook.md"
  content = "# Contoso runbook\n"
}
`

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		ProtoV6ProviderFactories: providertest.ProviderFactories(knowledge_file.NewResource, knowledge_file.NewDataSource),
		ResourceAddress:          "sreagent_knowledge_file.test",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "name", "contoso-architecture.md"),
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "file_name", "contoso-architecture.md"),
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "description", "Contoso service map"),
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "content_type", "text/markdown"),
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "content_sha256", sha256Hex("# Contoso architecture\n")),
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "file_size", "23"),
			resource.TestCheckResourceAttrSet("sreagent_knowledge_file.test", "created_at"),
			resource.TestCheckResourceAttrSet("sreagent_knowledge_file.test", "last_modified_at"),
			func(_ *terraform.State) error {
				srv.mu.Lock()
				defer srv.mu.Unlock()
				if _, sent := srv.lastPutProps["dataSource"]; sent {
					return fmt.Errorf("PUT sent dataSource; az sre omits it for knowledge files")
				}
				ext := srv.lastPutProps["extendedProperties"].(map[string]any)
				if ext["fileName"] != "contoso-architecture.md" || ext["displayName"] != "contoso-architecture.md" || ext["contentType"] != "text/markdown" {
					return fmt.Errorf("unexpected PUT extendedProperties: %v", ext)
				}
				return nil
			},
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "file_name", "contoso-architecture-v2.md"),
			resource.TestCheckNoResourceAttr("sreagent_knowledge_file.test", "description"),
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "content_type", "text/markdown"),
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "content_sha256", sha256Hex("# Contoso architecture v2\n")),
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "file_size", "26"),
			resource.TestCheckResourceAttr("data.sreagent_knowledge_file.read", "file_name", "contoso-architecture-v2.md"),
			resource.TestCheckResourceAttr("data.sreagent_knowledge_file.read", "content_type", "text/markdown"),
			resource.TestCheckResourceAttr("data.sreagent_knowledge_file.read", "file_size", "26"),
			resource.TestCheckResourceAttrPair("data.sreagent_knowledge_file.read", "last_modified_at", "sreagent_knowledge_file.test", "last_modified_at"),
		},
		ImportStateID:                        "contoso-architecture.md",
		ImportStateVerifyIdentifierAttribute: "name",
		ImportStateVerifyIgnore:              []string{"content", "content_sha256"},
		MutateOutOfBand: func() {
			srv.reuploadOutOfBand("contoso-architecture.md", []byte("edited in the portal"))
		},
		DeleteOutOfBand: func() {
			srv.remove("contoso-architecture.md")
		},
		ReplaceConfig: replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "name", "contoso-runbook.md"),
		},
		CheckDestroy: func(_ *terraform.State) error {
			srv.mu.Lock()
			defer srv.mu.Unlock()
			if len(srv.items) != 0 {
				return fmt.Errorf("expected 0 remaining connectors, found %d", len(srv.items))
			}
			return nil
		},
	})
}

func TestUnit_KnowledgeFileResource_BinaryContentAndCasePreservation(t *testing.T) {
	t.Parallel()

	srv := newMockKnowledgeFileServer(t)
	pdf := []byte("%PDF-1.7\x00\xff\xfe binary")

	cfg := providertest.ProviderBlock(srv.url()) + fmt.Sprintf(`
resource "sreagent_knowledge_file" "guide" {
  name           = "Ops-Guide"
  file_name      = "ops-guide.pdf"
  content_base64 = %q
}
`, base64.StdEncoding.EncodeToString(pdf))

	sum := sha256.Sum256(pdf)
	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(knowledge_file.NewResource, knowledge_file.NewDataSource),
		Steps: []resource.TestStep{
			{
				Config: cfg,
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_knowledge_file.guide", "name", "Ops-Guide"),
					resource.TestCheckResourceAttr("sreagent_knowledge_file.guide", "content_type", "application/pdf"),
					resource.TestCheckResourceAttr("sreagent_knowledge_file.guide", "content_sha256", hex.EncodeToString(sum[:])),
					resource.TestCheckResourceAttr("sreagent_knowledge_file.guide", "file_size", fmt.Sprintf("%d", len(pdf))),
					func(_ *terraform.State) error {
						item, ok := srv.get("ops-guide")
						if !ok || string(item.content) != string(pdf) {
							return fmt.Errorf("uploaded bytes do not match the configured binary content")
						}
						return nil
					},
				),
			},
			{
				// The server matches names case-insensitively and may echo a different casing.
				PreConfig: func() {
					srv.mu.Lock()
					defer srv.mu.Unlock()
					srv.items["ops-guide"].name = "ops-guide"
				},
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

func TestUnit_KnowledgeFileResource_NonKnowledgeConnectorsUntouched(t *testing.T) {
	t.Parallel()

	srv := newMockKnowledgeFileServer(t)
	srv.seed("mcp-server", map[string]any{
		"dataConnectorType": "Mcp",
		"dataSource":        "https://mcp.contoso.com",
	})

	createCfg := providertest.ProviderBlock(srv.url()) + `
resource "sreagent_knowledge_file" "clash" {
  name    = "mcp-server"
  content = "should never be uploaded"
}
`
	dsCfg := providertest.ProviderBlock(srv.url()) + `
data "sreagent_knowledge_file" "wrong" {
  name = "mcp-server"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(knowledge_file.NewResource, knowledge_file.NewDataSource),
		Steps: []resource.TestStep{
			contract.ExpectErrorStep(createCfg, regexp.MustCompile(`Knowledge File Already Exists`)),
			contract.ExpectErrorStep(dsCfg, regexp.MustCompile(`Connector Is Not a Knowledge File`)),
			{
				Config:        createCfg,
				ResourceName:  "sreagent_knowledge_file.clash",
				ImportState:   true,
				ImportStateId: "mcp-server",
				ExpectError:   regexp.MustCompile(`Connector Is Not a Knowledge File`),
			},
		},
	})

	if srv.puts() != 0 || srv.deletes() != 0 {
		t.Fatalf("expected 0 PUT and 0 DELETE calls against a non-KnowledgeFile connector, got %d PUT and %d DELETE", srv.puts(), srv.deletes())
	}
}

func TestUnit_KnowledgeFileResource_ExternalOwnershipProtection(t *testing.T) {
	t.Parallel()

	srv := newMockKnowledgeFileServer(t)

	createCfg := providertest.ProviderBlock(srv.url()) + `
resource "sreagent_knowledge_file" "owned" {
  name    = "plugin-runbook.md"
  content = "v1"
}
`
	modifyCfg := providertest.ProviderBlock(srv.url()) + `
resource "sreagent_knowledge_file" "owned" {
  name    = "plugin-runbook.md"
  content = "v2"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(knowledge_file.NewResource, knowledge_file.NewDataSource),
		Steps: []resource.TestStep{
			{Config: createCfg},
			{
				PreConfig: func() {
					item, _ := srv.get("plugin-runbook.md")
					srv.mu.Lock()
					item.properties["sourcePluginInstallation"] = "contoso/plugin@1.0.0"
					srv.mu.Unlock()
				},
				Config:      modifyCfg,
				ExpectError: regexp.MustCompile(`Externally Managed`),
			},
			{
				Config:  createCfg,
				Destroy: true,
				Check: func(_ *terraform.State) error {
					if srv.deletes() != 0 {
						return fmt.Errorf("expected 0 remote DELETE calls for externally owned knowledge file, got %d", srv.deletes())
					}
					if _, ok := srv.get("plugin-runbook.md"); !ok {
						return fmt.Errorf("expected remote knowledge file to remain intact after destroy")
					}
					return nil
				},
			},
		},
	})
}

func TestUnit_KnowledgeFileResource_ExtensionChangeForcesReplacement(t *testing.T) {
	t.Parallel()
	srv := newMockKnowledgeFileServer(t)

	cfg := func(fileName string) string {
		var fileNameAttr string
		if fileName != "" {
			fileNameAttr = fmt.Sprintf("file_name = %q", fileName)
		}
		return providertest.ProviderBlock(srv.url()) + fmt.Sprintf(`
resource "sreagent_knowledge_file" "test" {
  name      = "contoso-runbook.md"
  %s
  content   = "restart the service"
}
`, fileNameAttr)
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(knowledge_file.NewResource, knowledge_file.NewDataSource),
		Steps: []resource.TestStep{
			{Config: cfg("runbook.md")},
			contract.ExpectActionStep(cfg("RUNBOOK-v2.MD"), "sreagent_knowledge_file.test", plancheck.ResourceActionUpdate),
			contract.ExpectActionStep(cfg("runbook.txt"), "sreagent_knowledge_file.test", plancheck.ResourceActionReplace,
				resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "content_type", "text/plain"),
			),
			contract.ExpectActionStep(cfg(""), "sreagent_knowledge_file.test", plancheck.ResourceActionReplace,
				resource.TestCheckResourceAttr("sreagent_knowledge_file.test", "file_name", "contoso-runbook.md"),
			),
		},
	})
}

func TestUnit_KnowledgeFileResource_UpdateToEmptyContentReplacesBytes(t *testing.T) {
	t.Parallel()

	srv := newMockKnowledgeFileServer(t)

	cfg := func(content string) string {
		return providertest.ProviderBlock(srv.url()) + fmt.Sprintf(`
resource "sreagent_knowledge_file" "empty" {
  name    = "emptied.md"
  content = %q
}
`, content)
	}

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(knowledge_file.NewResource, knowledge_file.NewDataSource),
		Steps: []resource.TestStep{
			{Config: cfg("original content")},
			{
				Config: cfg(""),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr("sreagent_knowledge_file.empty", "file_size", "0"),
					resource.TestCheckResourceAttr("sreagent_knowledge_file.empty", "content_sha256", sha256Hex("")),
					func(_ *terraform.State) error {
						item, ok := srv.get("emptied.md")
						if !ok || len(item.content) != 0 {
							return fmt.Errorf("expected stored content to be empty after update")
						}
						return nil
					},
				),
			},
		},
	})
}

func TestUnit_KnowledgeFileResource_HTMLGuards(t *testing.T) {
	t.Parallel()

	srv := newMockKnowledgeFileServer(t)

	cfg := providertest.ProviderBlock(srv.url()) + `
resource "sreagent_knowledge_file" "guard" {
  name    = "html-guard.md"
  content = "guarded"
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(knowledge_file.NewResource, knowledge_file.NewDataSource),
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig:   func() { srv.setReturnHTMLStatus(http.StatusOK) },
				Config:      cfg,
				ExpectError: regexp.MustCompile(`route unavailable`),
			},
			{
				PreConfig:   func() { srv.setReturnHTMLStatus(http.StatusNotFound) },
				Config:      cfg,
				ExpectError: regexp.MustCompile(`route unavailable`),
			},
			{
				PreConfig: func() { srv.setReturnHTMLStatus(0) },
				Config:    cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

func TestUnit_KnowledgeFileResource_ValidateConfig(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		hcl       string
		wantError string
	}{
		{
			name: "missing content rejected",
			hcl: `
resource "sreagent_knowledge_file" "bad" {
  name = "runbook.md"
}
`,
			wantError: `Invalid Attribute Combination`,
		},
		{
			name: "content and content_base64 together rejected",
			hcl: `
resource "sreagent_knowledge_file" "bad" {
  name           = "runbook.md"
  content        = "text"
  content_base64 = "dGV4dA=="
}
`,
			wantError: `Invalid Attribute Combination`,
		},
		{
			name: "invalid base64 rejected",
			hcl: `
resource "sreagent_knowledge_file" "bad" {
  name           = "guide.pdf"
  content_base64 = "not base64!!"
}
`,
			wantError: `Invalid Base64 Content`,
		},
		{
			name: "file_name with path separator rejected",
			hcl: `
resource "sreagent_knowledge_file" "bad" {
  name      = "runbook"
  file_name = "docs/runbook.md"
  content   = "text"
}
`,
			wantError: `must not contain path separators`,
		},
		{
			name: "name with slash rejected",
			hcl: `
resource "sreagent_knowledge_file" "bad" {
  name    = "docs/runbook.md"
  content = "text"
}
`,
			wantError: `Invalid Knowledge file Name`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			srv := newMockKnowledgeFileServer(t)
			providertest.ExpectConfigError(t, providertest.ProviderFactories(knowledge_file.NewResource, knowledge_file.NewDataSource), providertest.ProviderBlock(srv.url())+tc.hcl, regexp.MustCompile(tc.wantError))
			if srv.puts() != 0 {
				t.Fatalf("expected 0 PUT calls for plan-time validation failure, got %d", srv.puts())
			}
		})
	}
}

func TestUnit_KnowledgeFileResource_FailedCreateThatSavedSuggestsImport(t *testing.T) {
	t.Parallel()
	srv := newMockKnowledgeFileServer(t)
	srv.failAfterPut = true

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(knowledge_file.NewResource, knowledge_file.NewDataSource),
		Steps: []resource.TestStep{
			contract.ExpectErrorStep(providertest.ProviderBlock(srv.url())+`
resource "sreagent_knowledge_file" "runbook" {
  name      = "runbook"
  file_name = "runbook.md"
  content   = "Restart the service."
}
`, regexp.MustCompile(`(?s)Unable to Create Knowledge File.*terraform import`)),
		},
	})
}
