// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package plugin_marketplace

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

var shorthandSegmentPattern = regexp.MustCompile(`^[A-Za-z0-9_.-]+$`)

func pluginMarketplaceNameValidators() []validator.String {
	return []validator.String{
		validators.ExtensionName("plugin marketplace"),
	}
}

type pluginMarketplaceSourceURLValidator struct{}

func (v pluginMarketplaceSourceURLValidator) Description(_ context.Context) string {
	return "value must be either an owner/repo shorthand or an https:// Git repository URL without embedded credentials, query strings, or fragments"
}

func (v pluginMarketplaceSourceURLValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v pluginMarketplaceSourceURLValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	raw := req.ConfigValue.ValueString()
	if strings.TrimSpace(raw) != raw {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Plugin Marketplace Source URL",
			"Plugin marketplace source URL must not have leading or trailing whitespace.",
		)
		return
	}

	if strings.Contains(raw, "://") {
		if !strings.HasPrefix(raw, "https://") {
			resp.Diagnostics.AddAttributeError(
				req.Path,
				"Invalid Plugin Marketplace Source URL Scheme",
				"Plugin marketplace source URL must use the lowercase `https://` scheme.",
			)
			return
		}

		parsed, err := url.Parse(raw)
		if err != nil {
			detail := "Plugin marketplace source URL could not be parsed as a valid URL."
			var urlErr *url.Error
			if errors.As(err, &urlErr) && urlErr.Err != nil {
				detail = fmt.Sprintf("Plugin marketplace source URL could not be parsed: %s.", urlErr.Err)
			}
			resp.Diagnostics.AddAttributeError(
				req.Path,
				"Invalid Plugin Marketplace Source URL",
				detail,
			)
			return
		}

		if parsed.User != nil {
			resp.Diagnostics.AddAttributeError(
				req.Path,
				"Embedded Credentials Not Allowed in Source URL",
				"Plugin marketplace source URL must not contain embedded username, password, or token userinfo (`user:pass@`). Configure host authentication on the agent separately.",
			)
			return
		}

		if parsed.Host == "" || parsed.Hostname() == "" {
			resp.Diagnostics.AddAttributeError(
				req.Path,
				"Invalid Plugin Marketplace Source URL Host",
				"Plugin marketplace source URL must include a valid hostname.",
			)
			return
		}

		if parsed.RawQuery != "" || parsed.Fragment != "" {
			resp.Diagnostics.AddAttributeError(
				req.Path,
				"Invalid Plugin Marketplace Source URL",
				"Plugin marketplace source URL must not contain query parameters or fragments.",
			)
			return
		}

		if parsed.Path == "" || parsed.Path == "/" {
			resp.Diagnostics.AddAttributeError(
				req.Path,
				"Invalid Plugin Marketplace Source URL Path",
				fmt.Sprintf("Plugin marketplace source URL %q must include a repository path.", parsed.Redacted()),
			)
		}
		return
	}

	if strings.Contains(raw, "@") {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Embedded Credentials Not Allowed in Source URL",
			"Plugin marketplace source URL must not contain embedded credentials or `@` userinfo. Use `owner/repo` shorthand or an `https://` URL without userinfo.",
		)
		return
	}

	parts := strings.Split(raw, "/")
	if len(parts) != 2 || !validShorthandSegment(parts[0]) || !validShorthandSegment(parts[1]) {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Plugin Marketplace Source URL",
			"Plugin marketplace source URL must be either `owner/repo` shorthand (two non-empty segments matching `[A-Za-z0-9_.-]`, not `.` or `..`, not starting with `-`, and no trailing `/`) or a full `https://` Git repository URL.",
		)
	}
}

func validShorthandSegment(seg string) bool {
	if seg == "" || seg == "." || seg == ".." || strings.HasPrefix(seg, "-") {
		return false
	}
	return shorthandSegmentPattern.MatchString(seg)
}

func pluginMarketplaceResourceSchema() rschema.Schema {
	return rschema.Schema{
		Version:             0,
		MarkdownDescription: "Manages a connected Git plugin marketplace on an Azure SRE Agent data-plane instance. The target repository must contain a valid `marketplace.json` manifest.",
		Attributes: map[string]rschema.Attribute{
			"name": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Unique plugin marketplace identifier used in the data-plane API path. Must start with an alphanumeric character and contain only letters, digits, dots, underscores, or hyphens (no `/`, `\\`, or `..`). Marketplace names are matched case-insensitively server-side, so use lowercase canonical names to avoid replace diffs after import. Changing this forces a new plugin marketplace to be created.",
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
				Validators: pluginMarketplaceNameValidators(),
			},
			"source_type": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Plugin marketplace source type. Allowed values are `github` (for GitHub repositories) and `git-url` (for generic HTTPS Git URLs such as Azure DevOps, GitLab, or GitHub).",
				Validators: []validator.String{
					stringvalidator.OneOf("github", "git-url"),
				},
			},
			"source_url": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Git repository location for the plugin marketplace. Accepts either `owner/repo` shorthand (for example `contoso/sre-plugins`) or an `https://` clone URL (for example `https://github.com/contoso/sre-plugins` or `https://dev.azure.com/contoso/operations/_git/sre-plugins`). Must not contain embedded credentials (`user:pass@`), query strings, or fragments.",
				Validators: []validator.String{
					validators.NonBlankString(),
					pluginMarketplaceSourceURLValidator{},
				},
			},
			"description": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Optional human-readable description of the plugin marketplace.",
				Validators: []validator.String{
					validators.NonBlankString(),
				},
			},
			"owner": rschema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Optional owner metadata for the plugin marketplace.",
				Attributes: map[string]rschema.Attribute{
					"name": rschema.StringAttribute{
						Required:            true,
						MarkdownDescription: "Display name of the marketplace owner or maintaining team.",
						Validators: []validator.String{
							validators.NonBlankString(),
						},
					},
					"email": rschema.StringAttribute{
						Optional:            true,
						MarkdownDescription: "Optional contact email address for the marketplace owner.",
						Validators: []validator.String{
							validators.NonBlankString(),
						},
					},
				},
			},
			"credentials": rschema.SingleNestedAttribute{
				Optional:            true,
				MarkdownDescription: "Optional per-marketplace Git credential override. Omit to inherit the agent host-level identity (and preserve any out-of-band credentials on metadata-only updates). Uses Terraform 1.11+ write-only attributes (`pat_wo` paired with `pat_wo_version`) when `auth_method` is `pat` so Personal Access Tokens are never stored in Terraform plan or state.",
				Attributes: map[string]rschema.Attribute{
					"auth_method": rschema.StringAttribute{
						Required:            true,
						MarkdownDescription: "Credential mode for cloning this marketplace. Allowed values are `host-default` (use the agent host-level authentication and clear any stored per-marketplace PAT) and `pat` (use a dedicated GitHub Personal Access Token for this marketplace).",
						Validators: []validator.String{
							stringvalidator.OneOf("host-default", "pat"),
						},
					},
					"pat_wo": rschema.StringAttribute{
						Optional:            true,
						WriteOnly:           true,
						MarkdownDescription: "Write-only GitHub Personal Access Token used when `auth_method` is `pat`. Requires Terraform 1.11+ and is never stored in Terraform plan or state. Must be paired with `pat_wo_version`. Supported only for `github.com` marketplaces.",
						Validators: []validator.String{
							validators.NonBlankString(),
							stringvalidator.AlsoRequires(path.MatchRelative().AtParent().AtName("pat_wo_version")),
						},
					},
					"pat_wo_version": rschema.Int64Attribute{
						Optional:            true,
						MarkdownDescription: "Monotonically increasing integer version (`>= 1`) paired with `pat_wo` to trigger PAT rotation on update. Required when `auth_method` is `pat`.",
						Validators: []validator.Int64{
							int64validator.AtLeast(1),
						},
					},
				},
			},
		},
	}
}
