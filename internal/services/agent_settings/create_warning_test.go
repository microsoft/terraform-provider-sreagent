// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package agent_settings

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
)

type staticTokenCredential struct{}

func (staticTokenCredential) GetToken(_ context.Context, _ policy.TokenRequestOptions) (azcore.AccessToken, error) {
	return azcore.AccessToken{
		Token:     "mock-token",
		ExpiresOn: time.Now().Add(time.Hour),
	}, nil
}

func TestAgentSettingsResource_CreateWarnsOnOmittedNonDefaultFields(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	schema := agentSettingsResourceSchema()
	schemaType := schema.Type().TerraformType(ctx)

	runCreate := func(t *testing.T, serverPayload string, planModel AgentSettingsResourceModel) resource.CreateResponse {
		t.Helper()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			switch r.Method {
			case http.MethodGet:
				_, _ = w.Write([]byte(serverPayload))
			case http.MethodPut:
				buf := &bytes.Buffer{}
				_, _ = buf.ReadFrom(r.Body)
				_, _ = w.Write(buf.Bytes())
			default:
				http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			}
		}))
		t.Cleanup(srv.Close)

		c, err := client.New(client.Options{
			Endpoint:      srv.URL,
			TokenScope:    "https://azuresre.dev/.default",
			RetryBackoffs: []time.Duration{time.Millisecond},
			Credential:    staticTokenCredential{},
		})
		if err != nil {
			t.Fatalf("client.New() error: %v", err)
		}

		res := &AgentSettingsResource{client: c}
		plan := tfsdk.Plan{
			Schema: schema,
			Raw:    tftypes.NewValue(schemaType, nil),
		}
		if diags := plan.Set(ctx, &planModel); diags.HasError() {
			t.Fatalf("plan.Set() errors: %v", diags)
		}

		resp := resource.CreateResponse{
			State: tfsdk.State{
				Schema: schema,
				Raw:    tftypes.NewValue(schemaType, nil),
			},
		}
		res.Create(ctx, resource.CreateRequest{Plan: plan}, &resp)
		return resp
	}

	t.Run("warns when omitted fields have non-default server values", func(t *testing.T) {
		t.Parallel()
		serverJSON := `{
			"name": "default",
			"type": "GlobalSettings",
			"properties": {
				"customInstructions": "Existing portal instructions.",
				"toolPermissions": {"allow": ["SearchIncidents"], "ask": [], "deny": []},
				"toolStatuses": [{"name": "MitigateIncident", "enabled": true}],
				"skillStatuses": [],
				"approvalExpirationSetting": {"enabled": true, "approvalExpirationInMinutes": 30}
			}
		}`
		plan := AgentSettingsResourceModel{
			ID:                 types.StringUnknown(),
			CustomInstructions: types.StringNull(),
			ToolPermissions:    types.ObjectNull(toolPermissionsAttrTypes()),
			ApprovalExpiration: types.ObjectNull(approvalExpirationAttrTypes()),
			ToolStatuses:       types.MapNull(types.BoolType),
			MCPToolStatuses:    types.MapNull(types.BoolType),
			CustomToolStatuses: types.MapNull(types.BoolType),
			SkillStatuses:      types.MapNull(types.BoolType),
		}

		resp := runCreate(t, serverJSON, plan)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected errors: %v", resp.Diagnostics)
		}
		if resp.Diagnostics.WarningsCount() != 1 {
			t.Fatalf("warnings count = %d, want 1 (%v)", resp.Diagnostics.WarningsCount(), resp.Diagnostics)
		}
		detail := resp.Diagnostics.Warnings()[0].Detail()
		for _, want := range []string{"custom_instructions", "tool_permissions", "approval_expiration", "terraform import sreagent_agent_settings.default default"} {
			if !strings.Contains(detail, want) {
				t.Errorf("warning detail missing %q:\n%s", want, detail)
			}
		}
	})

	t.Run("no warning when server values are default", func(t *testing.T) {
		t.Parallel()
		serverJSON := `{
			"name": "default",
			"type": "GlobalSettings",
			"properties": {
				"customInstructions": "",
				"toolPermissions": {"allow": [], "ask": [], "deny": []},
				"toolStatuses": [{"name": "MitigateIncident", "enabled": true}],
				"skillStatuses": [],
				"approvalExpirationSetting": {"enabled": false, "approvalExpirationInMinutes": null}
			}
		}`
		plan := AgentSettingsResourceModel{
			ID:                 types.StringUnknown(),
			CustomInstructions: types.StringValue("New instructions."),
			ToolPermissions:    types.ObjectNull(toolPermissionsAttrTypes()),
			ApprovalExpiration: types.ObjectNull(approvalExpirationAttrTypes()),
			ToolStatuses:       types.MapNull(types.BoolType),
			MCPToolStatuses:    types.MapNull(types.BoolType),
			CustomToolStatuses: types.MapNull(types.BoolType),
			SkillStatuses:      types.MapNull(types.BoolType),
		}

		resp := runCreate(t, serverJSON, plan)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected errors: %v", resp.Diagnostics)
		}
		if resp.Diagnostics.WarningsCount() != 0 {
			t.Fatalf("warnings count = %d, want 0 (%v)", resp.Diagnostics.WarningsCount(), resp.Diagnostics)
		}
	})
}
