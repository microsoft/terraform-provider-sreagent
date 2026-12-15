// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package common_prompt_test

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
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/contract"
	"github.com/microsoft/terraform-provider-sreagent/internal/testhelp/providertest"
)

type mockCommonPromptServer struct {
	mu          sync.Mutex
	items       map[string]client.CommonPromptEnvelope
	deleteCount int
	server      *httptest.Server
}

func newMockCommonPromptServer(t *testing.T) *mockCommonPromptServer {
	t.Helper()
	m := &mockCommonPromptServer{
		items: make(map[string]client.CommonPromptEnvelope),
	}
	m.server = httptest.NewServer(http.HandlerFunc(m.handle))
	t.Cleanup(m.server.Close)
	return m
}

func (m *mockCommonPromptServer) handle(w http.ResponseWriter, r *http.Request) {
	if r.Header.Get("Authorization") != "Bearer "+providertest.MockToken {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	const prefix = "/api/v2/extendedAgent/commonprompts"
	if r.URL.Path == prefix && r.Method == http.MethodGet {
		m.mu.Lock()
		items := make([]client.CommonPromptEnvelope, 0, len(m.items))
		for _, item := range m.items {
			items = append(items, item)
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

	name := strings.TrimPrefix(r.URL.Path, prefix+"/")
	key := strings.ToLower(name)

	switch r.Method {
	case http.MethodGet:
		m.mu.Lock()
		item, ok := m.items[key]
		m.mu.Unlock()
		if !ok {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(item)
	case http.MethodPut:
		var env client.CommonPromptEnvelope
		if err := json.NewDecoder(r.Body).Decode(&env); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		env.Name = name
		m.mu.Lock()
		m.items[key] = env
		m.mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(env)
	case http.MethodDelete:
		m.mu.Lock()
		m.deleteCount++
		_, exists := m.items[key]
		delete(m.items, key)
		m.mu.Unlock()
		if !exists {
			w.Header().Set("Content-Type", "application/problem+json")
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"title":"Not Found","status":404}`))
			return
		}
		w.WriteHeader(http.StatusAccepted)
	default:
		http.NotFound(w, r)
	}
}

func TestUnit_CommonPromptResource_LifecycleContract(t *testing.T) {
	t.Parallel()

	srv := newMockCommonPromptServer(t)

	createCfg := providertest.ProviderBlock(srv.server.URL) + `
resource "sreagent_common_prompt" "test" {
  name   = "example-common-prompt"
  prompt = "Always cite the runbook section and Azure resource ID."
}
`
	updateCfg := providertest.ProviderBlock(srv.server.URL) + `
resource "sreagent_common_prompt" "test" {
  name   = "example-common-prompt"
  prompt = "Always cite the runbook section, resource ID, and metric window."
}

data "sreagent_common_prompt" "read" {
  name       = sreagent_common_prompt.test.name
  depends_on = [sreagent_common_prompt.test]
}

data "sreagent_common_prompts" "all" {
  depends_on = [sreagent_common_prompt.test]
}
`
	replaceCfg := providertest.ProviderBlock(srv.server.URL) + `
resource "sreagent_common_prompt" "test" {
  name   = "example-common-prompt-v2"
  prompt = "Replaced common prompt guidance."
}
`

	contract.RunLifecycleContract(t, contract.LifecycleConfig{
		ProtoV6ProviderFactories: providertest.ProviderFactories(),
		ResourceAddress:          "sreagent_common_prompt.test",
		CreateConfig:             createCfg,
		CreateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_common_prompt.test", "name", "example-common-prompt"),
			resource.TestCheckResourceAttr("sreagent_common_prompt.test", "prompt", "Always cite the runbook section and Azure resource ID."),
		},
		UpdateConfig: updateCfg,
		UpdateChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_common_prompt.test", "name", "example-common-prompt"),
			resource.TestCheckResourceAttr("sreagent_common_prompt.test", "prompt", "Always cite the runbook section, resource ID, and metric window."),
			resource.TestCheckResourceAttr("data.sreagent_common_prompt.read", "name", "example-common-prompt"),
			resource.TestCheckResourceAttr("data.sreagent_common_prompt.read", "prompt", "Always cite the runbook section, resource ID, and metric window."),
			resource.TestCheckResourceAttr("data.sreagent_common_prompts.all", "common_prompts.#", "1"),
			resource.TestCheckResourceAttr("data.sreagent_common_prompts.all", "common_prompts.0.name", "example-common-prompt"),
			resource.TestCheckResourceAttr("data.sreagent_common_prompts.all", "common_prompts.0.prompt", "Always cite the runbook section, resource ID, and metric window."),
		},
		ImportStateID:                        "example-common-prompt",
		ImportStateVerifyIdentifierAttribute: "name",
		MutateOutOfBand: func() {
			srv.mu.Lock()
			defer srv.mu.Unlock()
			env := srv.items["example-common-prompt"]
			env.Properties.Prompt = "Drifted outside Terraform."
			srv.items["example-common-prompt"] = env
		},
		DeleteOutOfBand: func() {
			srv.mu.Lock()
			defer srv.mu.Unlock()
			delete(srv.items, "example-common-prompt")
		},
		ReplaceConfig: replaceCfg,
		ReplaceChecks: []resource.TestCheckFunc{
			resource.TestCheckResourceAttr("sreagent_common_prompt.test", "name", "example-common-prompt-v2"),
			resource.TestCheckResourceAttr("sreagent_common_prompt.test", "prompt", "Replaced common prompt guidance."),
		},
		CheckDestroy: func(_ *terraform.State) error {
			srv.mu.Lock()
			defer srv.mu.Unlock()
			if len(srv.items) != 0 {
				return fmt.Errorf("expected 0 remaining common prompts, found %d", len(srv.items))
			}
			return nil
		},
	})
}

func TestUnit_CommonPromptResource_ExternalOwnershipGuard(t *testing.T) {
	t.Parallel()

	srv := newMockCommonPromptServer(t)
	srv.mu.Lock()
	srv.items["owned-common-prompt"] = client.CommonPromptEnvelope{
		Name: "owned-common-prompt",
		Type: "CommonPrompt",
		Properties: client.CommonPromptProperties{
			Prompt: "Plugin-managed common prompt.",
			OwnershipFields: client.OwnershipFields{
				SourcePluginInstallation: "contoso/sre-plugin@1.0.0",
			},
		},
	}
	srv.mu.Unlock()

	collisionCfg := providertest.ProviderBlock(srv.server.URL) + `
resource "sreagent_common_prompt" "owned" {
  name   = "owned-common-prompt"
  prompt = "Attempted Terraform creation over existing object."
}
`
	managedCfg := providertest.ProviderBlock(srv.server.URL) + `
resource "sreagent_common_prompt" "managed" {
  name   = "taken-over-prompt"
  prompt = "Initially managed by Terraform."
}
`
	updateManagedCfg := providertest.ProviderBlock(srv.server.URL) + `
resource "sreagent_common_prompt" "managed" {
  name   = "taken-over-prompt"
  prompt = "Attempted update after external takeover."
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      collisionCfg,
				ExpectError: regexp.MustCompile(`Already Exists`),
			},
			{
				Config: managedCfg,
				Check:  resource.TestCheckResourceAttr("sreagent_common_prompt.managed", "name", "taken-over-prompt"),
			},
			{
				PreConfig: func() {
					srv.mu.Lock()
					defer srv.mu.Unlock()
					env := srv.items["taken-over-prompt"]
					env.Properties.SourcePluginInstallation = "contoso/sre-plugin@1.0.0"
					srv.items["taken-over-prompt"] = env
				},
				Config:      updateManagedCfg,
				ExpectError: regexp.MustCompile(`Externally Managed Common prompt[\s\S]*sourcePluginInstallation`),
			},
			{
				Config:  managedCfg,
				Destroy: true,
			},
		},
	})

	srv.mu.Lock()
	defer srv.mu.Unlock()
	if srv.deleteCount != 0 {
		t.Fatalf("expected 0 remote DELETE calls for externally owned common prompt, got %d", srv.deleteCount)
	}
	if _, stillPresent := srv.items["taken-over-prompt"]; !stillPresent {
		t.Fatalf("externally owned common prompt should remain on server after destroy")
	}
}

func TestUnit_CommonPromptResource_ValidationAndCasePreservation(t *testing.T) {
	t.Parallel()

	srv := newMockCommonPromptServer(t)
	srv.mu.Lock()
	srv.items["citation-rules"] = client.CommonPromptEnvelope{
		Name: "CITATION-RULES",
		Type: "CommonPrompt",
		Properties: client.CommonPromptProperties{
			Prompt: "Always cite the source tool output.",
		},
	}
	srv.mu.Unlock()

	blankPromptCfg := providertest.ProviderBlock(srv.server.URL) + `
resource "sreagent_common_prompt" "bad" {
  name   = "valid-name"
  prompt = "   "
}
`
	invalidNameCfg := providertest.ProviderBlock(srv.server.URL) + `
resource "sreagent_common_prompt" "bad" {
  name   = "../escape"
  prompt = "Valid prompt."
}
`
	caseCfg := providertest.ProviderBlock(srv.server.URL) + `
resource "sreagent_common_prompt" "cased" {
  name   = "citation-rules"
  prompt = "Always cite the source tool output."
}
`

	resource.UnitTest(t, resource.TestCase{
		ProtoV6ProviderFactories: providertest.ProviderFactories(),
		Steps: []resource.TestStep{
			{
				Config:      blankPromptCfg,
				ExpectError: regexp.MustCompile(`Invalid Blank Value`),
			},
			{
				Config:      invalidNameCfg,
				ExpectError: regexp.MustCompile(`must not contain`),
			},
			{
				Config:             caseCfg,
				ResourceName:       "sreagent_common_prompt.cased",
				ImportState:        true,
				ImportStateId:      "citation-rules",
				ImportStatePersist: true,
			},
			{
				Config:   caseCfg,
				PlanOnly: true,
			},
			{
				Config:        caseCfg,
				ResourceName:  "sreagent_common_prompt.cased",
				ImportState:   true,
				ImportStateId: "../escape",
				ExpectError:   regexp.MustCompile(`Invalid Import ID`),
			},
		},
	})
}
