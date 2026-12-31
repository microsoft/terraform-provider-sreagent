// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package azure_devops_auth

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

var azureDevOpsOrgNamePattern = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9-]{0,48}[A-Za-z0-9])?$`)

func validateAzureDevOpsOrgName(value string) error {
	if value == "" {
		return fmt.Errorf("organization name must not be empty")
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return fmt.Errorf("organization name %q must not contain control characters", value)
		}
	}
	if strings.Contains(value, "..") || strings.ContainsAny(value, `/\`) {
		return fmt.Errorf("organization name %q must not contain `/`, `\\`, or `..`", value)
	}
	if len(value) > 50 || !azureDevOpsOrgNamePattern.MatchString(value) {
		return fmt.Errorf("organization name %q must start and end with a letter or digit, contain only letters, digits, and hyphens, and be at most 50 characters", value)
	}
	return nil
}

type azureDevOpsOrgNameValidator struct{}

func (v azureDevOpsOrgNameValidator) Description(_ context.Context) string {
	return "value must be a valid Azure DevOps organization name (1-50 alphanumeric or hyphen characters, starting and ending with alphanumeric)"
}

func (v azureDevOpsOrgNameValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v azureDevOpsOrgNameValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if err := validateAzureDevOpsOrgName(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Azure DevOps Organization Name",
			err.Error(),
		)
	}
}

func azureDevOpsOrgNameValidators() []validator.String {
	return []validator.String{
		azureDevOpsOrgNameValidator{},
	}
}

type deriveOrgNameFromNameModifier struct{}

func (m deriveOrgNameFromNameModifier) Description(_ context.Context) string {
	return "Defaults organization_name to lowercase name when omitted in configuration."
}

func (m deriveOrgNameFromNameModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m deriveOrgNameFromNameModifier) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}

	var planName types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("name"), &planName)...)
	if resp.Diagnostics.HasError() || planName.IsNull() || planName.IsUnknown() {
		return
	}
	resp.PlanValue = types.StringValue(strings.ToLower(planName.ValueString()))
}

type preserveExpiresOnWhenCredentialUnchanged struct{}

func (m preserveExpiresOnWhenCredentialUnchanged) Description(_ context.Context) string {
	return "Preserves expires_on from state when auth_type and pat_wo_version are unchanged, and marks it unknown on credential rotation or auth_type changes."
}

func (m preserveExpiresOnWhenCredentialUnchanged) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m preserveExpiresOnWhenCredentialUnchanged) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	if req.StateValue.IsUnknown() {
		return
	}

	var stateAuthType, planAuthType types.String
	var statePatVer, planPatVer types.Int64
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("auth_type"), &stateAuthType)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("auth_type"), &planAuthType)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("pat_wo_version"), &statePatVer)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("pat_wo_version"), &planPatVer)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if stateAuthType.IsUnknown() || planAuthType.IsUnknown() || statePatVer.IsUnknown() || planPatVer.IsUnknown() {
		return
	}
	if stateAuthType.Equal(planAuthType) && statePatVer.Equal(planPatVer) {
		resp.PlanValue = req.StateValue
	}
}

func azureDevOpsAuthResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version:             0,
		MarkdownDescription: "Manages an Azure DevOps organization authentication credential on an Azure SRE Agent data-plane instance. Prefer `ManagedIdentity` (with optional workload identity federation) for production and CI/CD workloads; `Pat` authentication is not recommended and is provided only for legacy workflows. When `Pat` is used, Terraform 1.11+ write-only attributes (`pat_wo` paired with `pat_wo_version`) prevent Personal Access Tokens from being written to Terraform plan or state.\n\nThe deployment identity needs the `Microsoft.App/agents/memory/read` and `Microsoft.App/agents/memory/write` data actions for this resource. `SRE Agent Administrator` includes them; a custom role that grants only `Microsoft.App/agents/extendedagents/*` does not.",
		Attributes: map[string]rschema.Attribute{
			"name": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Azure DevOps organization name (the first path segment after `https://dev.azure.com/`). Must start and end with a letter or digit, contain only letters, digits, and hyphens, and be at most 50 characters. Changing this forces a new resource to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: azureDevOpsOrgNameValidators(),
			},
			"auth_type": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Authentication method for this Azure DevOps organization. Allowed values are `ManagedIdentity` (recommended: Azure Managed Identity with optional federated identity credentials) and `Pat` (not recommended: Personal Access Token for legacy workflows only).",
				Validators: []validator.String{
					stringvalidator.OneOf("Pat", "ManagedIdentity"),
				},
			},
			"pat_wo": rschema.StringAttribute{
				Optional:            true,
				WriteOnly:           true,
				MarkdownDescription: "Write-only Azure DevOps Personal Access Token used when `auth_type` is `Pat`. Requires Terraform 1.11+ and is never stored in Terraform plan or state. Must be paired with `pat_wo_version`.",
				Validators: []validator.String{
					validators.NonBlankString(),
					stringvalidator.AlsoRequires(path.MatchRoot("pat_wo_version")),
				},
			},
			"pat_wo_version": rschema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Monotonically increasing integer version (`>= 1`) paired with `pat_wo` to trigger Personal Access Token rotation on update. Required when `auth_type` is `Pat`.",
				Validators: []validator.Int64{
					int64validator.AtLeast(1),
				},
			},
			"identity": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Managed identity identifier used when `auth_type` is `ManagedIdentity` (for example `system` or the full user-assigned managed identity resource ID `/subscriptions/.../providers/Microsoft.ManagedIdentity/userAssignedIdentities/<name>`). Must be omitted when `auth_type` is `Pat`.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"federated_client_id": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional Microsoft Entra application (client) ID for federated identity credential exchange when `auth_type` is `ManagedIdentity`. Must be paired with `federated_tenant_id`.",
				Validators: []validator.String{
					validators.NonBlankString(),
					stringvalidator.AlsoRequires(path.MatchRoot("federated_tenant_id")),
				},
			},
			"federated_tenant_id": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional Microsoft Entra tenant ID for federated identity credential exchange when `auth_type` is `ManagedIdentity`. Must be paired with `federated_client_id`.",
				Validators: []validator.String{
					validators.NonBlankString(),
					stringvalidator.AlsoRequires(path.MatchRoot("federated_client_id")),
				},
			},
			"organization_name": rschema.StringAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Normalized Azure DevOps organization scope name (`scope.organizationName`). Defaults to lowercase `name` when omitted.",
				PlanModifiers: []planmodifier.String{
					deriveOrgNameFromNameModifier{},
				},
				Validators: azureDevOpsOrgNameValidators(),
			},
			"expires_on": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Read-only UTC expiration timestamp reported by the server, or null when the credential does not expire.",
				PlanModifiers: []planmodifier.String{
					preserveExpiresOnWhenCredentialUnchanged{},
				},
			},
		},
	}
}
