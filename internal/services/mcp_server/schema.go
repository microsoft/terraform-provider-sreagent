// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package mcp_server

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/microsoft/terraform-provider-sreagent/internal/provider/client"
	"github.com/microsoft/terraform-provider-sreagent/internal/validators"
)

const (
	maxHeaderNameLength   = 256
	maxHeaderValueLength  = 8192
	maxHeadersTotalLength = 32768
)

var (
	namePattern       = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9-]{0,30}[A-Za-z0-9]$`)
	headerNamePattern = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]+$")
	envNamePattern    = regexp.MustCompile(`^[^=\x00-\x20]+$`)
	identityPattern   = regexp.MustCompile(`(?i)^/subscriptions/[^/\s]+/resourceGroups/[^/\s]+/providers/Microsoft\.ManagedIdentity/userAssignedIdentities/[^/\s]+$`)

	// controlledHeaders are set by the agent's MCP client, so the server rejects them.
	controlledHeaders = []string{
		"accept", "connection", "expect", "forwarded", "host", "keep-alive", "mcp-protocol-version", "mcp-session-id",
		"proxy-authorization", "te", "trailer", "transfer-encoding", "upgrade", "user-agent",
	}
	controlledHeaderPrefixes = []string{"content-", "x-forwarded-"}
)

func validateName(value string) error {
	if !namePattern.MatchString(value) {
		return errors.New("use 2 to 32 letters, digits, or hyphens; start with a letter and end with a letter or digit")
	}
	if strings.HasPrefix(strings.ToLower(value), "system-mcp") {
		return errors.New("MCP server names must not start with the reserved prefix `system-mcp`")
	}
	return nil
}

func validateEndpoint(value string) error {
	parsed, err := url.Parse(value)
	switch {
	case err != nil:
		return errors.New("endpoint must be a valid URL")
	case !strings.EqualFold(parsed.Scheme, "https") || parsed.Hostname() == "":
		return errors.New("endpoint must be an absolute `https://` URL")
	case parsed.Port() != "" && parsed.Port() != "443":
		return errors.New("endpoint must use port 443")
	case parsed.User != nil:
		return errors.New("endpoint must not contain credentials")
	case parsed.Fragment != "":
		return errors.New("endpoint must not contain a fragment")
	}
	return nil
}

func validateIdentity(value string) error {
	if value != identitySystem && !identityPattern.MatchString(value) {
		return errors.New("identity must be `system` or the resource ID of a user-assigned managed identity")
	}
	return nil
}

func validateHeaderName(name string) error {
	lower := strings.ToLower(name)
	switch {
	case len(name) > maxHeaderNameLength || !headerNamePattern.MatchString(name):
		return fmt.Errorf("header name %q must be a valid HTTP header name of at most %d characters", name, maxHeaderNameLength)
	case client.IsReservedMCPKey(name):
		return fmt.Errorf("header name %q is reserved for an MCP server setting", name)
	case slices.Contains(controlledHeaders, lower),
		slices.ContainsFunc(controlledHeaderPrefixes, func(prefix string) bool { return strings.HasPrefix(lower, prefix) }):
		return fmt.Errorf("header %q is set by the agent and can't be overridden", name)
	}
	return nil
}

// validateHeaders checks header names and the values that are already known.
func validateHeaders(headers types.Map, authType string, diags *diag.Diagnostics) {
	root := path.Root("headers_wo")
	seen := map[string]string{}
	total := 0
	for name, element := range headers.Elements() {
		// Diagnostics never include header values, because they are usually credentials.
		at := root.AtMapKey(name)
		if err := validateHeaderName(name); err != nil {
			diags.AddAttributeError(at, "Invalid HTTP Header Name", err.Error())
			continue
		}
		lower := strings.ToLower(name)
		if other, dup := seen[lower]; dup {
			diags.AddAttributeError(root, "Duplicate HTTP Header Name", fmt.Sprintf("Headers %q and %q differ only by case. HTTP header names are case-insensitive.", min(name, other), max(name, other)))
		}
		seen[lower] = name
		if lower == "authorization" && authType != authNone && authType != authCustomHeaders {
			diags.AddAttributeError(at, "Conflicting Authorization Header", fmt.Sprintf("The agent sets the `Authorization` header when `auth_type` is `%s`. Remove the header or use `CustomHeaders`.", authType))
		}
		value, ok := element.(types.String)
		if !ok || value.IsNull() || value.IsUnknown() {
			continue
		}
		total += len(name) + len(value.ValueString())
		if len(value.ValueString()) > maxHeaderValueLength {
			diags.AddAttributeError(at, "HTTP Header Value Too Long", fmt.Sprintf("Header %q has a value longer than %d bytes.", name, maxHeaderValueLength))
		}
		if strings.ContainsFunc(value.ValueString(), func(r rune) bool { return r < 0x20 || r == 0x7f }) {
			diags.AddAttributeError(at, "Invalid HTTP Header Value", fmt.Sprintf("Header %q has a value with control characters.", name))
		}
	}
	if total > maxHeadersTotalLength {
		diags.AddAttributeError(root, "HTTP Headers Too Large", fmt.Sprintf("All header names and values together must be at most %d bytes.", maxHeadersTotalLength))
	}
}

// ruleValidator adapts a check function to a string validator.
type ruleValidator struct {
	summary string
	desc    string
	check   func(string) error
}

func (v ruleValidator) Description(_ context.Context) string { return v.desc }

func (v ruleValidator) MarkdownDescription(_ context.Context) string { return v.desc }

func (v ruleValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if err := v.check(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, v.summary, err.Error())
	}
}

func nameValidators() []validator.String {
	return []validator.String{ruleValidator{
		summary: "Invalid MCP Server Name",
		desc:    "value must be 2 to 32 letters, digits, and hyphens, start with a letter, and end with a letter or digit",
		check:   validateName,
	}}
}

func mcpServerResourceSchema() rschema.Schema {
	nonBlank := []validator.String{validators.NonBlankString()}
	needsVersion := stringvalidator.AlsoRequires(path.MatchRoot("credentials_wo_version"))
	envValidators := func(extra ...validator.Map) []validator.Map {
		return append([]validator.Map{
			mapvalidator.SizeAtLeast(1),
			mapvalidator.KeysAre(stringvalidator.RegexMatches(envNamePattern, "must be a valid environment variable name")),
			validators.NonNullMapValues(),
		}, extra...)
	}

	return rschema.Schema{
		Version: 0,
		MarkdownDescription: "Connects Azure SRE Agent to a remote or local Model Context Protocol (MCP) server. Subagents select tools through `mcp_tools`. Use `tools_visible_to_meta_agent` to grant the main agent access.\n\n" +
			"~> The API masks `endpoint`, `command`, `args`, `env`, `token_scope`, `dcr_client_name`, `oauth_client_id`, and credentials. Terraform cannot detect changes to masked values. After import, the first apply overwrites these settings and removes omitted headers.\n\n" +
			"Write-only arguments require Terraform 1.11 or later and `credentials_wo_version`. Terraform omits their values from plans and state. Increase the version when you rotate credentials.",
		Attributes: map[string]rschema.Attribute{
			"name": rschema.StringAttribute{
				Required:            true,
				MarkdownDescription: "Name unique across the agent's connectors. Use 2 to 32 letters, digits, or hyphens. Start with a letter and end with a letter or digit. The prefix `system-mcp` is reserved. Changing the name replaces the resource.",
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          nameValidators(),
			},
			"transport": rschema.StringAttribute{
				Optional:            true,
				Computed:            true,
				Default:             stringdefault.StaticString(transportHTTP),
				MarkdownDescription: "Use `http` (default) for a remote `endpoint` or `stdio` to run a local `command`.",
				Validators:          []validator.String{stringvalidator.OneOf(transportHTTP, transportStdio)},
			},
			"endpoint": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "For `http`, supply an HTTPS URL on port 443 without credentials or a fragment. Terraform stores this URL in state. Keep secrets out of the query string.",
				Validators: []validator.String{ruleValidator{
					summary: "Invalid MCP Server Endpoint",
					desc:    "value must be an absolute https URL on port 443 without credentials or a fragment",
					check:   validateEndpoint,
				}},
			},
			"command": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Program that starts the local MCP server, for example `npx` or `uvx`. Required when `transport` is `stdio`.",
				Validators:          nonBlank,
			},
			"args": rschema.ListAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Ordered arguments for `command`. Only valid when `transport` is `stdio`. Don't put secrets here, because Terraform stores the arguments in state.",
				Validators:          []validator.List{listvalidator.SizeAtLeast(1), listvalidator.NoNullValues()},
			},
			"env": rschema.MapAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Environment variables for the local MCP server process. Only valid when `transport` is `stdio`. Put secrets in `env_wo` instead.",
				Validators:          envValidators(),
			},
			"env_wo": rschema.MapAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				Sensitive:           true,
				WriteOnly:           true,
				MarkdownDescription: "Write-only environment variables for `stdio`. Use distinct names in `env` and `env_wo`.",
				Validators:          envValidators(mapvalidator.AlsoRequires(path.MatchRoot("credentials_wo_version"))),
			},
			"auth_type": rschema.StringAttribute{
				Optional: true,
				Computed: true,
				Default:  stringdefault.StaticString(authNone),
				MarkdownDescription: "Authentication method. Defaults to `None`, the only option for `stdio`. Both OAuth methods require interactive sign-in through the Azure SRE Agent portal.\n" +
					"  - `None`: no credentials.\n" +
					"  - `AzureARM`: a Microsoft Entra token for `token_scope` using `identity`.\n" +
					"  - `CustomHeaders`: the HTTP headers in `headers_wo`, for example an API key.\n" +
					"  - `BearerToken`: the static token in `bearer_token_wo`.\n" +
					"  - `SpecOAuth`: OAuth with dynamic client registration.\n" +
					"  - `StaticOAuth`: OAuth with the registered client in `oauth_client_id`.",
				Validators: []validator.String{stringvalidator.OneOf(authTypes...)},
			},
			"bearer_token_wo": rschema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				WriteOnly:           true,
				MarkdownDescription: "Write-only token. Required for `BearerToken`. If the token key disappears, Terraform plans an update to restore it.",
				Validators:          []validator.String{validators.NonBlankString(), needsVersion},
			},
			"identity": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Required for `AzureARM`. Use `system` for the agent's system-assigned identity or the resource ID of an attached user-assigned identity.",
				Validators: []validator.String{ruleValidator{
					summary: "Invalid Managed Identity",
					desc:    "value must be `system` or the resource ID of a user-assigned managed identity",
					check:   validateIdentity,
				}},
			},
			"token_scope": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Microsoft Entra scope, for example `https://management.azure.com/.default`. Required for `AzureARM`.",
				Validators:          nonBlank,
			},
			"scopes": rschema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "OAuth scopes to request. Only valid when `auth_type` is `SpecOAuth` or `StaticOAuth`.",
				Validators:          []validator.Set{setvalidator.SizeAtLeast(1), setvalidator.ValueStringsAre(stringvalidator.RegexMatches(regexp.MustCompile(`^\S+$`), "must not be empty or contain spaces"))},
			},
			"dcr_client_name": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "Client name to send during OAuth dynamic client registration. Only valid when `auth_type` is `SpecOAuth`.",
				Validators:          nonBlank,
			},
			"oauth_client_id": rschema.StringAttribute{
				Optional:            true,
				MarkdownDescription: "ID of an OAuth client that is already registered with the MCP server's authorization server. Required when `auth_type` is `StaticOAuth`.",
				Validators:          nonBlank,
			},
			"oauth_client_secret_wo": rschema.StringAttribute{
				Optional:            true,
				Sensitive:           true,
				WriteOnly:           true,
				MarkdownDescription: "Write-only client secret for `StaticOAuth`. Omit it for a public client.",
				Validators:          []validator.String{validators.NonBlankString(), needsVersion},
			},
			"headers_wo": rschema.MapAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				Sensitive:           true,
				WriteOnly:           true,
				MarkdownDescription: "Write-only HTTP headers by name. Required for `CustomHeaders`. Only `None` and `CustomHeaders` allow `Authorization`. Updates remove omitted headers.",
				Validators: []validator.Map{
					mapvalidator.SizeAtLeast(1),
					validators.NonNullMapValues(),
					mapvalidator.AlsoRequires(path.MatchRoot("credentials_wo_version")),
				},
			},
			"header_names": rschema.SetAttribute{
				ElementType:         types.StringType,
				Computed:            true,
				MarkdownDescription: "Stored HTTP header names. Terraform detects additions and removals, but cannot compare header values.",
			},
			"credentials_wo_version": rschema.Int64Attribute{
				Optional:            true,
				MarkdownDescription: "Version (`>= 1`) of the write-only values. Increase it to send changed `bearer_token_wo`, `oauth_client_secret_wo`, `headers_wo`, or `env_wo` values. Required when any of them is set.",
				Validators:          []validator.Int64{int64validator.AtLeast(1)},
			},
			"require_approval_tools": rschema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Tool names that require approval before use. Use `*` for all tools.",
				Validators:          []validator.Set{setvalidator.ValueStringsAre(nonBlank...)},
			},
			"tools_visible_to_meta_agent": rschema.SetAttribute{
				ElementType:         types.StringType,
				Optional:            true,
				MarkdownDescription: "Tool names available to the main agent. Use `*` for all tools. By default, the main agent has no access.",
				Validators:          []validator.Set{setvalidator.ValueStringsAre(nonBlank...)},
			},
		},
	}
}
