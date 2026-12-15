// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package providerdata

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

type fakePrivateState struct {
	data map[string][]byte
}

func (f *fakePrivateState) SetKey(_ context.Context, key string, value []byte) diag.Diagnostics {
	if f.data == nil {
		f.data = make(map[string][]byte)
	}
	if value == nil {
		delete(f.data, key)
		return nil
	}
	f.data[key] = append([]byte(nil), value...)
	return nil
}

func TestHandleExternalOwnershipRead(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	priv := &fakePrivateState{}
	var diags diag.Diagnostics

	owned := HandleExternalOwnershipRead(ctx, priv, &diags, "Skill", "sreagent_skill", "plugin-skill", []string{`sourcePluginInstallation="p@1.0"`})
	if !owned {
		t.Fatal("expected owned = true")
	}
	if diags.HasError() {
		t.Fatalf("expected warning only, got errors: %v", diags)
	}
	if diags.WarningsCount() != 1 {
		t.Fatalf("warnings count = %d, want 1", diags.WarningsCount())
	}
	raw, ok := priv.data[ExternalOwnerPrivateKey]
	if !ok || !strings.Contains(decodeOwnerDetail(raw), "sourcePluginInstallation") {
		t.Fatalf("private state = %q, want encoded ownership detail", string(raw))
	}

	var clearDiags diag.Diagnostics
	owned = HandleExternalOwnershipRead(ctx, priv, &clearDiags, "Skill", "sreagent_skill", "plugin-skill", nil)
	if owned {
		t.Fatal("expected owned = false when reasons empty")
	}
	if _, exists := priv.data[ExternalOwnerPrivateKey]; exists {
		t.Fatal("expected external_owner key to be cleared when reasons empty")
	}
}
