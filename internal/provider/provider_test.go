// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package provider

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/provider/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	providerconfig "github.com/microsoft/terraform-provider-sreagent/internal/provider/config"
)

type stubCredential struct{}

func (stubCredential) GetToken(_ context.Context, _ policy.TokenRequestOptions) (azcore.AccessToken, error) {
	return azcore.AccessToken{Token: "stub-token", ExpiresOn: time.Now().Add(time.Hour)}, nil
}

func TestProviderSchema(t *testing.T) {
	t.Parallel()

	p := New("test")()
	var resp provider.SchemaResponse
	p.Schema(context.Background(), provider.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("Schema() unexpected diagnostics: %v", resp.Diagnostics)
	}

	expectedAttrs := []string{
		"endpoint",
		"subscription_id",
		"resource_group_name",
		"agent_name",
		"timeout",
		"token_scope",
		"tenant_id",
		"client_id",
		"client_secret",
		"client_certificate",
		"client_certificate_password",
		"use_oidc",
		"oidc_request_token",
		"oidc_request_url",
		"oidc_token",
		"oidc_token_file_path",
		"azure_devops_service_connection_id",
		"use_cli",
		"use_dev_cli",
		"use_msi",
		"preview",
	}

	for _, name := range expectedAttrs {
		if _, ok := resp.Schema.Attributes[name]; !ok {
			t.Errorf("provider schema missing expected attribute %q", name)
		}
	}

	removedAttrs := []string{
		"agent_id",
		"environment",
		"partner_id",
		"disable_terraform_partner_id",
		"auxiliary_tenant_ids",
	}
	for _, name := range removedAttrs {
		if _, ok := resp.Schema.Attributes[name]; ok {
			t.Errorf("provider schema must not expose trimmed attribute %q", name)
		}
	}

	for _, secretAttr := range []string{
		"client_secret",
		"client_certificate",
		"client_certificate_password",
		"oidc_token",
		"oidc_request_token",
	} {
		attr, ok := resp.Schema.Attributes[secretAttr].(schema.StringAttribute)
		if !ok {
			t.Fatalf("attribute %q is not a StringAttribute", secretAttr)
		}
		if !attr.Sensitive {
			t.Errorf("attribute %q must be marked Sensitive", secretAttr)
		}
	}
}

func TestProviderConfigureUnknownEndpoint(t *testing.T) {
	t.Parallel()

	p := NewWithCredential("test", stubCredential{}, mapLookup(nil))()
	var schemaResp provider.SchemaResponse
	p.Schema(context.Background(), provider.SchemaRequest{}, &schemaResp)

	raw := newProviderConfigValue(t, schemaResp.Schema, map[string]tftypes.Value{
		"endpoint": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
	})

	var cfgResp provider.ConfigureResponse
	p.Configure(context.Background(), provider.ConfigureRequest{
		Config: tfsdk.Config{
			Schema: schemaResp.Schema,
			Raw:    raw,
		},
	}, &cfgResp)

	if !cfgResp.Diagnostics.HasError() {
		t.Fatal("Configure() expected error for unknown endpoint, got none")
	}
	if detail := cfgResp.Diagnostics[0].Detail(); !strings.Contains(detail, "azapi_resource") || !strings.Contains(detail, "azurerm_sre_agent") {
		t.Fatalf("expected two-stage azapi_resource and azurerm_sre_agent guidance, got %q", detail)
	}
}

func TestProviderConfigureAgentResourceIDDiscovery(t *testing.T) {
	t.Parallel()

	armSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wantPath := "/subscriptions/00000000-0000-0000-0000-000000000001/resourceGroups/ops-rg/providers/Microsoft.App/agents/my-agent"
		if r.URL.Path != wantPath {
			t.Errorf("ARM path = %q, want %q", r.URL.Path, wantPath)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"properties":{"agentEndpoint":"https://from-id.eastus2.azuresre.ai"}}`))
	}))
	defer armSrv.Close()

	env := mapLookup(map[string]string{
		providerconfig.EnvAgentResourceID: "/subscriptions/00000000-0000-0000-0000-000000000001/resourcegroups/ops-rg/providers/microsoft.app/agents/my-agent",
	})

	p := NewWithOptions(TestOptions{
		Version:       "1.0.0",
		Credential:    stubCredential{},
		LookupEnv:     env,
		ARMEndpoint:   armSrv.URL,
		RetryBackoffs: []time.Duration{time.Millisecond},
	})()

	var schemaResp provider.SchemaResponse
	p.Schema(context.Background(), provider.SchemaRequest{}, &schemaResp)

	raw := newProviderConfigValue(t, schemaResp.Schema, nil)
	var cfgResp provider.ConfigureResponse
	p.Configure(context.Background(), provider.ConfigureRequest{
		Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: raw},
	}, &cfgResp)

	if cfgResp.Diagnostics.HasError() {
		t.Fatalf("Configure() with agent_resource_id unexpected error: %v", cfgResp.Diagnostics)
	}
	apiClient := cfgResp.ResourceData.(*client.Client)
	if apiClient.Endpoint() != "https://from-id.eastus2.azuresre.ai" {
		t.Fatalf("Endpoint() = %q, want https://from-id.eastus2.azuresre.ai", apiClient.Endpoint())
	}
}

func TestProviderConfigureAgentResourceIDValidation(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		env     map[string]string
		wantErr string
	}{
		{
			name: "malformed resource ID rejected",
			env: map[string]string{
				providerconfig.EnvAgentResourceID: "/subscriptions/sub-1/resourceGroups/rg/providers/Microsoft.Compute/virtualMachines/vm1",
			},
			wantErr: "Microsoft.App/agents",
		},
		{
			name: "conflicting agent_name rejected",
			env: map[string]string{
				providerconfig.EnvAgentResourceID: "/subscriptions/sub-1/resourceGroups/rg/providers/Microsoft.App/agents/agent-a",
				providerconfig.EnvAgentName:       "agent-b",
			},
			wantErr: "does not match",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			p := NewWithCredential("test", stubCredential{}, mapLookup(tc.env))()
			var schemaResp provider.SchemaResponse
			p.Schema(context.Background(), provider.SchemaRequest{}, &schemaResp)

			raw := newProviderConfigValue(t, schemaResp.Schema, nil)
			var cfgResp provider.ConfigureResponse
			p.Configure(context.Background(), provider.ConfigureRequest{
				Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: raw},
			}, &cfgResp)

			if !cfgResp.Diagnostics.HasError() {
				t.Fatalf("expected error containing %q, got none", tc.wantErr)
			}
			if !strings.Contains(cfgResp.Diagnostics[0].Detail(), tc.wantErr) {
				t.Fatalf("diagnostic = %q, want substring %q", cfgResp.Diagnostics[0].Detail(), tc.wantErr)
			}
		})
	}
}

func TestProviderConfigureMissingEndpoint(t *testing.T) {
	t.Parallel()

	p := NewWithCredential("test", stubCredential{}, mapLookup(nil))()
	var schemaResp provider.SchemaResponse
	p.Schema(context.Background(), provider.SchemaRequest{}, &schemaResp)

	raw := newProviderConfigValue(t, schemaResp.Schema, nil)

	var cfgResp provider.ConfigureResponse
	p.Configure(context.Background(), provider.ConfigureRequest{
		Config: tfsdk.Config{
			Schema: schemaResp.Schema,
			Raw:    raw,
		},
	}, &cfgResp)

	if !cfgResp.Diagnostics.HasError() {
		t.Fatal("Configure() expected error when endpoint is missing, got none")
	}
}

func TestProviderConfigureSuccess(t *testing.T) {
	t.Parallel()

	env := mapLookup(map[string]string{
		providerconfig.EnvEndpoint:    "https://sreagent.example.com",
		providerconfig.EnvArmTenantID: "arm-tenant",
		providerconfig.EnvTenantID:    "sre-tenant",
	})

	p := NewWithCredential("1.2.3", stubCredential{}, env)()
	var schemaResp provider.SchemaResponse
	p.Schema(context.Background(), provider.SchemaRequest{}, &schemaResp)

	raw := newProviderConfigValue(t, schemaResp.Schema, nil)

	var cfgResp provider.ConfigureResponse
	p.Configure(context.Background(), provider.ConfigureRequest{
		Config: tfsdk.Config{
			Schema: schemaResp.Schema,
			Raw:    raw,
		},
	}, &cfgResp)

	if cfgResp.Diagnostics.HasError() {
		t.Fatalf("Configure() unexpected error: %v", cfgResp.Diagnostics)
	}

	apiClient, ok := cfgResp.DataSourceData.(*client.Client)
	if !ok || apiClient == nil {
		t.Fatalf("DataSourceData = %T, want *client.Client", cfgResp.DataSourceData)
	}
	if apiClient.Endpoint() != "https://sreagent.example.com" {
		t.Fatalf("Endpoint() = %q, want %q", apiClient.Endpoint(), "https://sreagent.example.com")
	}
	if apiClient.UserAgent() != "terraform-provider-sreagent/1.2.3" {
		t.Fatalf("UserAgent() = %q, want %q", apiClient.UserAgent(), "terraform-provider-sreagent/1.2.3")
	}
	if apiClient.PreviewEnabled() {
		t.Fatal("PreviewEnabled() = true, want false by default")
	}
}

func TestProviderConfigurePreviewOptIn(t *testing.T) {
	t.Parallel()

	t.Run("via SREAGENT_PREVIEW env var", func(t *testing.T) {
		t.Parallel()

		env := mapLookup(map[string]string{
			providerconfig.EnvEndpoint: "https://sreagent.example.com",
			providerconfig.EnvPreview:  "true",
		})
		p := NewWithCredential("1.0.0", stubCredential{}, env)()
		var schemaResp provider.SchemaResponse
		p.Schema(context.Background(), provider.SchemaRequest{}, &schemaResp)

		raw := newProviderConfigValue(t, schemaResp.Schema, nil)
		var cfgResp provider.ConfigureResponse
		p.Configure(context.Background(), provider.ConfigureRequest{
			Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: raw},
		}, &cfgResp)
		if cfgResp.Diagnostics.HasError() {
			t.Fatalf("Configure() unexpected error: %v", cfgResp.Diagnostics)
		}
		apiClient := cfgResp.ResourceData.(*client.Client)
		if !apiClient.PreviewEnabled() {
			t.Fatal("PreviewEnabled() = false, want true when SREAGENT_PREVIEW=true")
		}
	})

	t.Run("HCL preview=false overrides SREAGENT_PREVIEW=true", func(t *testing.T) {
		t.Parallel()

		env := mapLookup(map[string]string{
			providerconfig.EnvEndpoint: "https://sreagent.example.com",
			providerconfig.EnvPreview:  "true",
		})
		p := NewWithCredential("1.0.0", stubCredential{}, env)()
		var schemaResp provider.SchemaResponse
		p.Schema(context.Background(), provider.SchemaRequest{}, &schemaResp)

		raw := newProviderConfigValue(t, schemaResp.Schema, map[string]tftypes.Value{
			"preview": tftypes.NewValue(tftypes.Bool, false),
		})
		var cfgResp provider.ConfigureResponse
		p.Configure(context.Background(), provider.ConfigureRequest{
			Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: raw},
		}, &cfgResp)
		if cfgResp.Diagnostics.HasError() {
			t.Fatalf("Configure() unexpected error: %v", cfgResp.Diagnostics)
		}
		apiClient := cfgResp.ResourceData.(*client.Client)
		if apiClient.PreviewEnabled() {
			t.Fatal("PreviewEnabled() = true, want false when HCL explicitly sets preview=false")
		}
	})
}

func TestConfigResolveEnvPrecedence(t *testing.T) {
	t.Parallel()

	env := mapLookup(map[string]string{
		providerconfig.EnvTenantID:       "sre-tenant",
		providerconfig.EnvArmTenantID:    "arm-tenant",
		providerconfig.EnvArmClientID:    "arm-client",
		providerconfig.EnvTimeout:        "45s",
		providerconfig.EnvOIDCRequestURL: "https://oidc.example.com/token",
	})

	resolved, diags := providerconfig.Resolve(providerconfig.ProviderModel{
		Endpoint: types.StringValue("https://hcl.example.com"),
		ClientID: types.StringValue("hcl-client"),
	}, env)

	if diags.HasError() {
		t.Fatalf("Resolve() unexpected diagnostics: %v", diags)
	}
	if resolved.Auth.TenantID != "sre-tenant" {
		t.Fatalf("TenantID = %q, want sre-tenant (SREAGENT_* must beat ARM_*)", resolved.Auth.TenantID)
	}
	if resolved.Auth.ClientID != "hcl-client" {
		t.Fatalf("ClientID = %q, want hcl-client (HCL must beat env)", resolved.Auth.ClientID)
	}
	if resolved.TokenScope != "https://azuresre.dev/.default" {
		t.Fatalf("TokenScope = %q, want https://azuresre.dev/.default", resolved.TokenScope)
	}
	if resolved.Timeout != 45*time.Second {
		t.Fatalf("Timeout = %v, want 45s", resolved.Timeout)
	}
	if resolved.Auth.OIDCRequestURL != "https://oidc.example.com/token" {
		t.Fatalf("OIDCRequestURL = %q, want https://oidc.example.com/token", resolved.Auth.OIDCRequestURL)
	}
}

func TestProviderConfigureARMDiscovery(t *testing.T) {
	t.Parallel()

	armSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		wantPath := "/subscriptions/sub-001/resourceGroups/rg-sre/providers/Microsoft.App/agents/my-agent"
		if r.URL.Path != wantPath || r.URL.Query().Get("api-version") != "2026-07-01" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"properties":{"agentEndpoint":"https://discovered.eastus2.azuresre.ai"}}`))
	}))
	t.Cleanup(armSrv.Close)

	env := mapLookup(map[string]string{
		providerconfig.EnvArmSubscriptionID: "sub-001",
		providerconfig.EnvResourceGroupName: "rg-sre",
		providerconfig.EnvAgentName:         "my-agent",
	})

	p := NewWithOptions(TestOptions{
		Version:       "1.0.0",
		Credential:    stubCredential{},
		LookupEnv:     env,
		ARMEndpoint:   armSrv.URL,
		RetryBackoffs: []time.Duration{time.Millisecond},
	})()

	var schemaResp provider.SchemaResponse
	p.Schema(context.Background(), provider.SchemaRequest{}, &schemaResp)

	raw := newProviderConfigValue(t, schemaResp.Schema, nil)
	var cfgResp provider.ConfigureResponse
	p.Configure(context.Background(), provider.ConfigureRequest{
		Config: tfsdk.Config{
			Schema: schemaResp.Schema,
			Raw:    raw,
		},
	}, &cfgResp)

	if cfgResp.Diagnostics.HasError() {
		t.Fatalf("Configure() with ARM discovery unexpected error: %v", cfgResp.Diagnostics)
	}

	apiClient, ok := cfgResp.ResourceData.(*client.Client)
	if !ok || apiClient == nil {
		t.Fatalf("ResourceData = %T, want *client.Client", cfgResp.ResourceData)
	}
	if apiClient.Endpoint() != "https://discovered.eastus2.azuresre.ai" {
		t.Fatalf("Endpoint() = %q, want https://discovered.eastus2.azuresre.ai", apiClient.Endpoint())
	}
}

func TestProviderConfigurePartialARMCoordinatesRejected(t *testing.T) {
	t.Parallel()

	env := mapLookup(map[string]string{
		providerconfig.EnvSubscriptionID: "sub-001",
		providerconfig.EnvAgentName:      "my-agent",
	})

	p := NewWithCredential("test", stubCredential{}, env)()
	var schemaResp provider.SchemaResponse
	p.Schema(context.Background(), provider.SchemaRequest{}, &schemaResp)

	raw := newProviderConfigValue(t, schemaResp.Schema, nil)
	var cfgResp provider.ConfigureResponse
	p.Configure(context.Background(), provider.ConfigureRequest{
		Config: tfsdk.Config{
			Schema: schemaResp.Schema,
			Raw:    raw,
		},
	}, &cfgResp)

	if !cfgResp.Diagnostics.HasError() {
		t.Fatal("Configure() expected error when only partial ARM coordinates are configured")
	}
}

func mapLookup(values map[string]string) providerconfig.EnvLookup {
	return func(key string) (string, bool) {
		v, ok := values[key]
		return v, ok
	}
}

func newProviderConfigValue(t *testing.T, s schema.Schema, overrides map[string]tftypes.Value) tftypes.Value {
	t.Helper()

	objType, ok := s.Type().TerraformType(context.Background()).(tftypes.Object)
	if !ok {
		t.Fatalf("schema TerraformType is not tftypes.Object")
	}

	vals := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for name, attrType := range objType.AttributeTypes {
		if override, exists := overrides[name]; exists {
			vals[name] = override
		} else {
			vals[name] = tftypes.NewValue(attrType, nil)
		}
	}

	return tftypes.NewValue(objType, vals)
}
