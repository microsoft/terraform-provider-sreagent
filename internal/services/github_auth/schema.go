// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package github_auth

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

var (
	githubScopeSegmentPattern = regexp.MustCompile(`^[a-z0-9._-]+$`)
	githubNameHostPattern     = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
)

// validateGitHubAuthName validates a canonical GitHub auth resource name such as
// github_com, contoso_ghe_com, github_com|org, or github_com|org|repo.
func validateGitHubAuthName(value string) error {
	if value == "" {
		return fmt.Errorf("resource name must not be empty")
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return fmt.Errorf("resource name %q must not contain control characters", value)
		}
	}
	if strings.Contains(value, "..") || strings.ContainsAny(value, `/\`) {
		return fmt.Errorf("resource name %q must not contain `/`, `\\`, or `..`", value)
	}
	parts := strings.Split(value, "|")
	if len(parts) > 3 {
		return fmt.Errorf("resource name %q supports at most three `|`-separated segments (`host|owner|repo`)", value)
	}
	if !githubNameHostPattern.MatchString(parts[0]) {
		return fmt.Errorf("use a lowercase host with underscores in place of dots in the resource name (for example `github_com` or `contoso_ghe_com`)")
	}
	for i := 1; i < len(parts); i++ {
		if parts[i] == "" || !githubScopeSegmentPattern.MatchString(parts[i]) {
			return fmt.Errorf("scope segment %q must contain only lowercase letters, digits, `.`, `_`, or `-`", parts[i])
		}
	}
	return nil
}

func isValidGitHubDomain(domain string) bool {
	d := strings.ToLower(strings.TrimSpace(domain))
	if d == "github.com" {
		return true
	}
	return isGheDomain(d)
}

func isGheDomain(domain string) bool {
	d := strings.ToLower(strings.TrimSpace(domain))
	if !strings.HasSuffix(d, ".ghe.com") {
		return false
	}
	tenant := strings.TrimSuffix(d, ".ghe.com")
	return tenant != "" && !strings.Contains(tenant, ".") && githubScopeSegmentPattern.MatchString(tenant)
}

func encodeGitHubScopeName(domain, owner, repo string) string {
	encoded := strings.ReplaceAll(strings.ToLower(strings.TrimSpace(domain)), ".", "_")
	if owner != "" {
		encoded += "|" + owner
		if repo != "" {
			encoded += "|" + repo
		}
	}
	return encoded
}

func decodeScopeFromName(name string) (domain string, owner *string, repo *string) {
	parts := strings.Split(name, "|")
	domain = strings.ToLower(strings.ReplaceAll(parts[0], "_", "."))
	if len(parts) > 1 && parts[1] != "" {
		o := parts[1]
		owner = &o
	}
	if len(parts) > 2 && parts[2] != "" {
		r := parts[2]
		repo = &r
	}
	return domain, owner, repo
}

type githubAuthNameValidator struct{}

func (v githubAuthNameValidator) Description(_ context.Context) string {
	return "value must be a lowercase GitHub auth name with an underscore-encoded host, such as github_com|org|repo"
}

func (v githubAuthNameValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v githubAuthNameValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if err := validateGitHubAuthName(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid GitHub Auth Name",
			err.Error(),
		)
	}
}

func githubAuthNameValidators() []validator.String {
	return []validator.String{
		githubAuthNameValidator{},
	}
}

type githubDomainValidator struct{}

func (v githubDomainValidator) Description(_ context.Context) string {
	return "value must be github.com or <tenant>.ghe.com"
}

func (v githubDomainValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v githubDomainValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	raw := req.ConfigValue.ValueString()
	if raw != strings.ToLower(strings.TrimSpace(raw)) || !isValidGitHubDomain(raw) {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid GitHub Domain",
			"GitHub domain must be lowercase `github.com` or `<tenant>.ghe.com`.",
		)
	}
}

type deriveScopeFromNameModifier struct{}

func (m deriveScopeFromNameModifier) Description(_ context.Context) string {
	return "Derives the canonical scope object from name when scope is omitted in configuration."
}

func (m deriveScopeFromNameModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m deriveScopeFromNameModifier) PlanModifyObject(ctx context.Context, req planmodifier.ObjectRequest, resp *planmodifier.ObjectResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}

	var planName types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("name"), &planName)...)
	if resp.Diagnostics.HasError() || planName.IsNull() || planName.IsUnknown() {
		return
	}

	domain, owner, repo := decodeScopeFromName(planName.ValueString())
	ownerVal := types.StringNull()
	if owner != nil {
		ownerVal = types.StringValue(*owner)
	}
	repoVal := types.StringNull()
	if repo != nil {
		repoVal = types.StringValue(*repo)
	}

	objVal, diags := types.ObjectValueFrom(ctx, githubAuthScopeAttrTypes(), GitHubAuthScopeModel{
		GitHubDomain:       types.StringValue(domain),
		OrganizationOrUser: ownerVal,
		RepositoryName:     repoVal,
	})
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.PlanValue = objVal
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

func githubAuthResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version:             0,
		MarkdownDescription: "Manages a GitHub authentication credential on an Azure SRE Agent data-plane instance. Prefer `GitHubApp` (bring-your-own GitHub App with an Azure Key Vault signing key) for production and CI/CD workloads; `Pat` authentication is not recommended and is provided only for legacy or short-lived workflows. When `Pat` is used, Terraform 1.11+ write-only attributes (`pat_wo` paired with `pat_wo_version`) prevent Personal Access Tokens from being written to Terraform plan or state.",
		Attributes: map[string]rschema.Attribute{
			"name": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Lowercase GitHub auth name, such as `github_com`, `contoso_ghe_com`, `github_com|contoso`, or `github_com|contoso|service.app`. Replace dots with underscores only in the host. Use the same name for import. Changing `name` replaces the resource.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: githubAuthNameValidators(),
			},
			"auth_type": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Authentication method for this GitHub scope. Allowed values are `GitHubApp` (recommended: bring-your-own GitHub App with an Azure Key Vault signing key, supported on `github.com` and `<tenant>.ghe.com`) and `Pat` (not recommended: Personal Access Token for legacy workflows only, supported on `github.com` only).",
				Validators: []validator.String{
					stringvalidator.OneOf("Pat", "GitHubApp"),
				},
			},
			"pat_wo": rschema.StringAttribute{
				Optional:            true,
				WriteOnly:           true,
				MarkdownDescription: "Write-only GitHub Personal Access Token used when `auth_type` is `Pat`. Requires Terraform 1.11+ and is never stored in Terraform plan or state. Must be paired with `pat_wo_version`. Not supported on `<tenant>.ghe.com` hosts.",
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
			"client_id": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "GitHub App Client ID. Required when `auth_type` is `GitHubApp` and must be omitted when `auth_type` is `Pat`.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"private_key_secret_uri": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Azure Key Vault key URI (`https://<vault>.vault.azure.net/keys/<key-name>`) used to sign GitHub App JWTs. Required when `auth_type` is `GitHubApp` and must be omitted when `auth_type` is `Pat`. The agent accepts a `/secrets/` URI only when an existing credential already uses it.",
				Validators: []validator.String{
					validators.KeyVaultKeyURI(),
				},
			},
			"key_vault_managed_identity_id": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional full Azure Resource Manager ID of a user-assigned managed identity (`/subscriptions/.../providers/Microsoft.ManagedIdentity/userAssignedIdentities/<name>`) used to access Azure Key Vault when `auth_type` is `GitHubApp`. Omit to use the agent default identity.",
				Validators: []validator.String{
					validators.UserAssignedIdentityID(),
				},
			},
			"scope": rschema.SingleNestedAttribute{
				Optional:            true,
				Computed:            true,
				MarkdownDescription: "Optional explicit authentication scope matching `name`. When omitted, the scope is derived automatically from `name`.",
				PlanModifiers: []planmodifier.Object{
					deriveScopeFromNameModifier{},
				},
				Attributes: map[string]rschema.Attribute{
					"github_domain": rschema.StringAttribute{
						Required:            true,
						MarkdownDescription: "Lowercase GitHub host (`github.com` or `<tenant>.ghe.com`).",
						Validators: []validator.String{
							githubDomainValidator{},
						},
					},
					"organization_or_user": rschema.StringAttribute{
						Optional:            true,
						MarkdownDescription: "Lowercase GitHub organization or user name to scope the credential.",
						Validators: []validator.String{
							validators.NonBlankString(),
							stringvalidator.RegexMatches(githubScopeSegmentPattern, "must contain only lowercase letters, digits, `.`, `_`, or `-`"),
						},
					},
					"repository_name": rschema.StringAttribute{
						Optional:            true,
						MarkdownDescription: "Lowercase GitHub repository name. Keep any dots in the name. Requires `organization_or_user`.",
						Validators: []validator.String{
							validators.NonBlankString(),
							stringvalidator.RegexMatches(githubScopeSegmentPattern, "must contain only lowercase letters, digits, `.`, `_`, or `-`"),
							stringvalidator.AlsoRequires(path.MatchRelative().AtParent().AtName("organization_or_user")),
						},
					},
				},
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
