// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package repository

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

func repositoryNameValidators() []validator.String {
	return []validator.String{
		validators.ExtensionName("repository"),
	}
}

type repositoryURLValidator struct{}

func (v repositoryURLValidator) Description(_ context.Context) string {
	return "value must be a canonical HTTPS Git repository URL without embedded credentials, query strings, fragments, trailing slash, or .git suffix"
}

func (v repositoryURLValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v repositoryURLValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	raw := req.ConfigValue.ValueString()
	if strings.TrimSpace(raw) != raw {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Repository URL",
			"Repository URL must not have leading or trailing whitespace.",
		)
		return
	}

	if !strings.HasPrefix(raw, "https://") {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Repository URL Scheme",
			"Repository URL must use the lowercase `https://` scheme.",
		)
		return
	}

	parsed, err := url.Parse(raw)
	if err != nil {
		detail := "Repository URL could not be parsed as a valid URL."
		var urlErr *url.Error
		if errors.As(err, &urlErr) && urlErr.Err != nil {
			detail = fmt.Sprintf("Repository URL could not be parsed: %s.", urlErr.Err)
		}
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Repository URL",
			detail,
		)
		return
	}

	if parsed.User != nil && !isAllowedAzureDevOpsOrgUserinfo(parsed) {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Embedded Credentials Not Allowed in Repository URL",
			"Repository URL must not contain embedded passwords, tokens, or unrelated userinfo (`user:pass@`). Only Azure DevOps organization-prefixed clone URLs (`https://<org>@dev.azure.com/<org>/...`) without a password are permitted. Configure host or organization authentication on the agent separately.",
		)
		return
	}

	if parsed.Host == "" || parsed.Hostname() == "" {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Repository URL Host",
			"Repository URL must include a valid hostname.",
		)
		return
	}

	if port := parsed.Port(); port != "" && port != "443" {
		resp.Diagnostics.AddAttributeError(req.Path, "Unsupported Repository Port",
			"The service drops the port from clone URLs. Use the default HTTPS port (443).")
		return
	}

	if parsed.RawQuery != "" || parsed.Fragment != "" {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Repository URL",
			"Repository URL must not contain query parameters or fragments.",
		)
		return
	}

	if parsed.Path == "" || parsed.Path == "/" {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Repository URL Path",
			fmt.Sprintf("Repository URL %q must include a repository path.", parsed.Redacted()),
		)
		return
	}

	if strings.HasSuffix(raw, "/") {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Trailing Slash Not Allowed in Repository URL",
			fmt.Sprintf("Remove the trailing `/` from %q because the SRE Agent data plane normalizes repository URLs by stripping trailing slashes.", parsed.Redacted()),
		)
		return
	}

	if strings.HasSuffix(strings.ToLower(parsed.Path), ".git") {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Trailing .git Suffix Not Allowed in Repository URL",
			fmt.Sprintf("Remove the trailing `.git` suffix from %q because the SRE Agent data plane normalizes repository URLs by stripping `.git`.", parsed.Redacted()),
		)
	}
}

// isAllowedAzureDevOpsOrgUserinfo allows Azure DevOps clone URLs of the form
// https://<org>@dev.azure.com/<org>/... when no password is present and the
// username matches the first path segment.
func isAllowedAzureDevOpsOrgUserinfo(parsed *url.URL) bool {
	if parsed == nil || parsed.User == nil {
		return false
	}
	if !strings.EqualFold(parsed.Hostname(), "dev.azure.com") {
		return false
	}
	if _, hasPassword := parsed.User.Password(); hasPassword {
		return false
	}
	username := parsed.User.Username()
	if username == "" {
		return false
	}
	trimmedPath := strings.TrimPrefix(parsed.Path, "/")
	if trimmedPath == "" {
		return false
	}
	firstSeg, _, _ := strings.Cut(trimmedPath, "/")
	return firstSeg != "" && strings.EqualFold(username, firstSeg)
}

type preserveTypeWhenURLUnchanged struct{}

func (m preserveTypeWhenURLUnchanged) Description(_ context.Context) string {
	return "Preserves the server-derived repository type when url is unchanged, and marks type unknown when url changes."
}

func (m preserveTypeWhenURLUnchanged) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m preserveTypeWhenURLUnchanged) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() {
		return
	}

	var stateURL, planURL types.String
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("url"), &stateURL)...)
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("url"), &planURL)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if stateURL.IsNull() || stateURL.IsUnknown() || planURL.IsNull() || planURL.IsUnknown() {
		return
	}
	if stateURL.ValueString() == planURL.ValueString() {
		resp.PlanValue = req.StateValue
	}
}

type feedURLValidator struct{}

func (v feedURLValidator) Description(_ context.Context) string {
	return "value must be a valid https:// package feed URL without embedded credentials"
}

func (v feedURLValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v feedURLValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	raw := req.ConfigValue.ValueString()
	if strings.TrimSpace(raw) != raw || !strings.HasPrefix(raw, "https://") {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Package Feed URL",
			"Package feed URL must use the lowercase `https://` scheme without leading or trailing whitespace.",
		)
		return
	}
	parsed, err := url.Parse(raw)
	if err != nil || parsed.Host == "" || parsed.Hostname() == "" || parsed.Path == "" || parsed.Path == "/" {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Package Feed URL",
			"Package feed URL must be a valid `https://` URL including a host and path.",
		)
		return
	}
	if parsed.User != nil {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Embedded Credentials Not Allowed in Package Feed URL",
			"Package feed URL must not contain embedded userinfo (`user:pass@`). Provide the PAT through `pat_wo` instead.",
		)
	}
}

func repositoryResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version:             0,
		MarkdownDescription: "Manages a connected Git code repository on an Azure SRE Agent data-plane instance. Private repositories require host or organization credentials to be configured on the agent before background cloning succeeds.",
		Attributes: map[string]rschema.Attribute{
			"name": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Unique repository identifier used in the data-plane API path. Must start with an alphanumeric character and contain only letters, digits, dots, underscores, or hyphens (no `/`, `\\`, or `..`). Repository names are matched case-insensitively server-side, so use lowercase canonical names to avoid replace diffs after import. Changing this forces a new repository to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: repositoryNameValidators(),
			},
			"url": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "HTTPS clone URL of the Git repository, for example `https://github.com/contoso/service-app` or `https://contoso@dev.azure.com/contoso/project/_git/service-app`. Use the default HTTPS port (443). Omit passwords, query strings, fragments, trailing `/`, and trailing `.git`. Terraform preserves the configured hostname casing and optional Azure DevOps organization prefix.",
				Validators: []validator.String{
					validators.NonBlankString(),
					repositoryURLValidator{},
				},
			},
			"description": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional human-readable description of the repository.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"type": rschema.StringAttribute{
				Computed:            true,
				MarkdownDescription: "Repository host type derived by the SRE Agent data plane from `url` (`GitHub`, `AzureDevOps`, or `GitLab`).",
				PlanModifiers: []planmodifier.String{
					preserveTypeWhenURLUnchanged{},
				},
			},
			"branch": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional Git branch name to check out. Omit to track the repository's default branch.",
				Validators: []validator.String{
					validators.NonBlankString(),
					validators.GitBranch(),
				},
			},
			"sparse_checkout_paths": rschema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Optional unordered set of repository-relative directory paths to check out using Git sparse checkout (for example `[\"src\", \"deploy/prod\"]`). Use `/` separators without a leading or trailing slash. Glob patterns such as `src/**` are not supported. Cannot be combined with `auto_register_skills = true`.",
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(validators.RepositoryDirectoryPath()),
				},
			},
			"auto_register_skills": rschema.BoolAttribute{
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(false),
				MarkdownDescription: "Whether skills discovered in the repository are automatically registered on the agent. Defaults to `false`. Cannot be `true` when `sparse_checkout_paths` is non-empty. Turning it on requires permission to write agent configuration. Turning it off, or deleting the repository while it is on, requires permission to delete agent configuration.",
			},
			"feed_credentials": rschema.ListNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Optional list of Azure DevOps package feed credentials (NuGet, npm, or pip) used when restoring dependencies in this repository. Uses Terraform 1.11+ write-only attributes (`pat_wo` paired with `pat_wo_version`) so PATs are never stored in Terraform plan or state. Because the server omits `feedCredentials` from `GET` responses for security, non-secret feed metadata and `pat_wo_version` are preserved from prior Terraform state on refresh.",
				NestedObject: rschema.NestedAttributeObject{
					Attributes: map[string]rschema.Attribute{
						"org_name": rschema.StringAttribute{
							Required:            true,
							MarkdownDescription: "Azure DevOps organization name hosting the package feed.",
							Validators: []validator.String{
								validators.NonBlankString(),
							},
						},
						"feed_url": rschema.StringAttribute{
							Required:            true,
							MarkdownDescription: "Full `https://` URL of the package feed (for example `https://pkgs.dev.azure.com/contoso/_packaging/main/nuget/v3/index.json`). Must not contain embedded credentials.",
							Validators: []validator.String{
								validators.NonBlankString(),
								feedURLValidator{},
							},
						},
						"feed_type": rschema.StringAttribute{
							Required:            true,
							MarkdownDescription: "Package manager type for the feed. Allowed values are `NuGet`, `Npm`, and `Pip`.",
							Validators: []validator.String{
								stringvalidator.OneOf("NuGet", "Npm", "Pip"),
							},
						},
						"source_name": rschema.StringAttribute{
							Optional:            true,
							MarkdownDescription: "Optional package source key name (primarily used for NuGet feeds).",
							Validators: []validator.String{
								validators.NonBlankString(),
							},
						},
						"pat_wo": rschema.StringAttribute{
							Optional:            true,
							WriteOnly:           true,
							MarkdownDescription: "Write-only Personal Access Token with packaging read scope for this feed. Requires Terraform 1.11+ and is never stored in Terraform plan or state. Must be paired with `pat_wo_version`.",
							Validators: []validator.String{
								validators.NonBlankString(),
								stringvalidator.AlsoRequires(path.MatchRelative().AtParent().AtName("pat_wo_version")),
							},
						},
						"pat_wo_version": rschema.Int64Attribute{
							Required:            true,
							MarkdownDescription: "Monotonically increasing integer version (`>= 1`) paired with `pat_wo` to trigger package feed PAT rotation on update.",
							Validators: []validator.Int64{
								int64validator.AtLeast(1),
							},
						},
					},
				},
			},
		},
	}
}
