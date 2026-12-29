// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package providerdata

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// ExternalOwnerPrivateKey stores external-ownership details in Terraform private state
// so ModifyPlan refuses non-destroy changes and Delete skips the remote DELETE call.
const ExternalOwnerPrivateKey = "external_owner"

// PrivateStateSetter abstracts Plugin Framework private-state writes (such as ReadResponse.Private).
type PrivateStateSetter interface {
	SetKey(ctx context.Context, key string, value []byte) diag.Diagnostics
}

// HandleExternalOwnershipRead records or clears the external_owner private-state key during Read.
// When ownership markers are present, it emits a Warning (not an Error) and returns true so the
// caller preserves prior state without blocking terraform destroy.
func HandleExternalOwnershipRead(
	ctx context.Context,
	private PrivateStateSetter,
	diags *diag.Diagnostics,
	titleKind string,
	resourceType string,
	name string,
	reasons []string,
) bool {
	if len(reasons) == 0 {
		if private != nil {
			diags.Append(private.SetKey(ctx, ExternalOwnerPrivateKey, nil)...)
		}
		return false
	}

	detail := strings.Join(reasons, ", ")
	if private != nil {
		if raw, err := json.Marshal(detail); err == nil {
			diags.Append(private.SetKey(ctx, ExternalOwnerPrivateKey, raw)...)
		}
	}

	diags.AddWarning(
		fmt.Sprintf("Externally Managed %s", titleKind),
		fmt.Sprintf(
			"%s %q is externally managed (%s). Terraform will refuse non-destroy updates so apply cannot strip external ownership. Run `terraform destroy` or `terraform state rm` to stop managing it without deleting the remote object, and read it with data.%s instead.",
			titleKind, name, detail, resourceType,
		),
	)
	return true
}

// CheckExternalOwnershipModifyPlan refuses non-destroy plans when prior private state marks
// the resource as externally owned. Destroy plans (req.Plan.Raw.IsNull()) are allowed so users
// can cleanly remove the resource from Terraform state.
func CheckExternalOwnershipModifyPlan(
	ctx context.Context,
	req resource.ModifyPlanRequest,
	resp *resource.ModifyPlanResponse,
	titleKind string,
	resourceType string,
) {
	if req.Plan.Raw.IsNull() || req.Private == nil {
		return
	}
	// Terraform runs a no-op refresh plan check (Plan == State) during `terraform plan -destroy`
	// before planning the null destroy state. Allow no-op plans (which never call Update) so
	// `terraform destroy` can proceed cleanly, while refusing every modifying plan.
	if !req.State.Raw.IsNull() && req.Plan.Raw.Equal(req.State.Raw) {
		return
	}

	raw, diags := req.Private.GetKey(ctx, ExternalOwnerPrivateKey)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || len(raw) == 0 {
		return
	}

	detail := decodeOwnerDetail(raw)
	name := extractNameAttribute(ctx, req)

	resp.Diagnostics.AddError(
		fmt.Sprintf("Externally Managed %s", titleKind),
		fmt.Sprintf(
			"%s %q is externally managed (%s). Terraform refuses to modify externally owned objects so apply cannot strip external ownership. Run `terraform destroy` or `terraform state rm` to remove it from state without deleting the remote object, and read it with data.%s instead.",
			titleKind, name, detail, resourceType,
		),
	)
}

// SkipDeleteIfExternallyOwned checks prior private state during Delete. When the resource is
// externally owned, it emits a Warning and returns true so the caller skips the remote DELETE
// and only removes the resource from Terraform state.
func SkipDeleteIfExternallyOwned(
	ctx context.Context,
	req resource.DeleteRequest,
	resp *resource.DeleteResponse,
	titleKind string,
	name string,
) bool {
	if req.Private == nil {
		return false
	}

	raw, diags := req.Private.GetKey(ctx, ExternalOwnerPrivateKey)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || len(raw) == 0 {
		return false
	}

	detail := decodeOwnerDetail(raw)
	resp.Diagnostics.AddWarning(
		fmt.Sprintf("Skipped Remote Delete for Externally Managed %s", titleKind),
		fmt.Sprintf(
			"%s %q is externally managed (%s). The remote object was left intact and only removed from Terraform state.",
			titleKind, name, detail,
		),
	)
	return true
}

func decodeOwnerDetail(raw []byte) string {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil && s != "" {
		return s
	}
	return strings.TrimSpace(string(raw))
}

func extractNameAttribute(ctx context.Context, req resource.ModifyPlanRequest) string {
	for _, attrName := range []string{"name", "id", "host_pattern"} {
		var val types.String
		if !req.State.Raw.IsNull() {
			if d := req.State.GetAttribute(ctx, path.Root(attrName), &val); !d.HasError() && !val.IsNull() && !val.IsUnknown() {
				return val.ValueString()
			}
		}
		if !req.Plan.Raw.IsNull() {
			if d := req.Plan.GetAttribute(ctx, path.Root(attrName), &val); !d.HasError() && !val.IsNull() && !val.IsUnknown() {
				return val.ValueString()
			}
		}
	}
	return "<unknown>"
}
