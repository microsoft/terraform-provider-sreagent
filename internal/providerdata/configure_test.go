// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package providerdata

import (
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
)

func TestClientFromProviderData(t *testing.T) {
	t.Parallel()

	t.Run("nil provider data returns nil without error", func(t *testing.T) {
		t.Parallel()
		var diags diag.Diagnostics
		if got := ClientFromProviderData(nil, "Resource", &diags); got != nil {
			t.Fatalf("got %v, want nil", got)
		}
		if diags.HasError() {
			t.Fatalf("unexpected diagnostics: %v", diags)
		}
	})

	t.Run("valid client is returned", func(t *testing.T) {
		t.Parallel()
		var diags diag.Diagnostics
		want := &client.Client{}
		got := ClientFromProviderData(want, "Resource", &diags)
		if got != want {
			t.Fatalf("got %p, want %p", got, want)
		}
		if diags.HasError() {
			t.Fatalf("unexpected diagnostics: %v", diags)
		}
	})

	t.Run("wrong type appends diagnostic with kind", func(t *testing.T) {
		t.Parallel()
		var diags diag.Diagnostics
		if got := ClientFromProviderData("wrong", "Data Source", &diags); got != nil {
			t.Fatalf("got %v, want nil", got)
		}
		if !diags.HasError() {
			t.Fatal("expected error diagnostic, got none")
		}
		if !strings.Contains(diags[0].Summary(), "Unexpected Data Source Configure Type") {
			t.Fatalf("summary = %q, want Unexpected Data Source Configure Type", diags[0].Summary())
		}
	})
}
