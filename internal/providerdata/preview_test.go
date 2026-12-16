// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package providerdata

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azcore/policy"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
)

type stubCred struct{}

func (stubCred) GetToken(_ context.Context, _ policy.TokenRequestOptions) (azcore.AccessToken, error) {
	return azcore.AccessToken{Token: "t", ExpiresOn: time.Now().Add(time.Hour)}, nil
}

func newTestClient(t *testing.T, preview bool) *client.Client {
	t.Helper()
	c, err := client.New(client.Options{
		Endpoint:   "https://example.azuresre.ai",
		TokenScope: "https://azuresre.dev/.default",
		Credential: stubCred{},
		Preview:    preview,
	})
	if err != nil {
		t.Fatalf("client.New() error: %v", err)
	}
	return c
}

func TestRequirePreview(t *testing.T) {
	t.Parallel()

	var diags diag.Diagnostics
	if RequirePreview(newTestClient(t, false), "sreagent_a2a_incoming_connection", &diags) {
		t.Fatal("expected false when preview=false")
	}
	if !diags.HasError() || !strings.Contains(diags[0].Detail(), "SREAGENT_PREVIEW=true") {
		t.Fatalf("expected preview opt-in diagnostic, got: %v", diags)
	}

	var okDiags diag.Diagnostics
	if !RequirePreview(newTestClient(t, true), "sreagent_a2a_incoming_connection", &okDiags) {
		t.Fatal("expected true when preview=true")
	}
	if okDiags.HasError() {
		t.Fatalf("unexpected diagnostics when preview=true: %v", okDiags)
	}
}

func TestRequirePreviewDataSource(t *testing.T) {
	t.Parallel()

	var diags diag.Diagnostics
	if RequirePreviewDataSource(newTestClient(t, false), "sreagent_a2a_incoming_connections", &diags) {
		t.Fatal("expected false when preview=false")
	}
	if !diags.HasError() || !strings.Contains(diags[0].Detail(), "data.sreagent_a2a_incoming_connections") {
		t.Fatalf("expected preview data source diagnostic, got: %v", diags)
	}

	var okDiags diag.Diagnostics
	if !RequirePreviewDataSource(newTestClient(t, true), "sreagent_a2a_incoming_connections", &okDiags) {
		t.Fatal("expected true when preview=true")
	}
	if okDiags.HasError() {
		t.Fatalf("unexpected diagnostics when preview=true: %v", okDiags)
	}
}
