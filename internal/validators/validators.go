// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package validators provides shared Terraform schema and import validators for SRE Agent resources.
package validators

import (
	"context"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"strings"
	"unicode"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

var (
	extensionNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)
	lowercaseUUIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
	strictNamePattern    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)
	dnsLabelPattern      = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?$`)
	nilUUIDString        = "00000000-0000-0000-0000-000000000000"
	maxResourceIDLen     = 2048
)

// ValidateExtensionName verifies that value is a safe SRE Agent extension resource name
// without path separators, traversal segments, or control characters.
func ValidateExtensionName(value, noun string) error {
	if value == "" {
		return fmt.Errorf("%s name must not be empty", noun)
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return fmt.Errorf("%s name %q must not contain control characters", noun, value)
		}
	}
	if strings.Contains(value, "..") || strings.ContainsAny(value, `/\`) {
		return fmt.Errorf("%s name %q must not contain `/`, `\\`, or `..`", noun, value)
	}
	if !extensionNamePattern.MatchString(value) {
		return fmt.Errorf("%s name %q must start with an alphanumeric character and contain only letters, digits, dots, underscores, or hyphens", noun, value)
	}
	return nil
}

// ExtensionName returns a string validator enforcing ValidateExtensionName for the given resource noun.
func ExtensionName(noun string) validator.String {
	return extensionNameValidator{noun: noun}
}

type extensionNameValidator struct {
	noun string
}

func (v extensionNameValidator) Description(_ context.Context) string {
	return fmt.Sprintf("value must be a valid %s name without path separators, traversal sequences, or control characters", v.noun)
}

func (v extensionNameValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v extensionNameValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if err := ValidateExtensionName(req.ConfigValue.ValueString(), v.noun); err != nil {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			fmt.Sprintf("Invalid %s Name", capitalizeWord(v.noun)),
			err.Error(),
		)
	}
}

// NonBlankString returns a string validator that rejects empty or whitespace-only values.
func NonBlankString() validator.String {
	return nonBlankStringValidator{}
}

type nonBlankStringValidator struct{}

func (v nonBlankStringValidator) Description(_ context.Context) string {
	return "value must not be empty or whitespace only"
}

func (v nonBlankStringValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v nonBlankStringValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if strings.TrimSpace(req.ConfigValue.ValueString()) == "" {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Blank Value",
			"Value must not be empty or whitespace only.",
		)
	}
}

func capitalizeWord(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// ValidateLowercaseUUID verifies that value is a non-nil lowercase canonical GUID (xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx).
func ValidateLowercaseUUID(value, field string) error {
	if !lowercaseUUIDPattern.MatchString(value) || value == nilUUIDString {
		return fmt.Errorf("%s %q must be a non-empty lowercase UUID (for example `11111111-1111-1111-1111-111111111111`)", field, value)
	}
	return nil
}

// LowercaseUUID returns a string validator enforcing ValidateLowercaseUUID.
func LowercaseUUID(field string) validator.String {
	return stringRuleValidator{
		summary: fmt.Sprintf("Invalid %s", capitalizeWord(field)),
		desc:    fmt.Sprintf("value must be a non-empty lowercase UUID for %s", field),
		check: func(v string) error {
			return ValidateLowercaseUUID(v, field)
		},
	}
}

// ValidateA2ACallerKey verifies the canonical incoming A2A caller key (<lowercase_tenant_uuid>_<lowercase_object_uuid>).
func ValidateA2ACallerKey(value string) error {
	if len(value) != 73 || value[36] != '_' {
		return fmt.Errorf("A2A incoming connection caller key %q must be `<lowercase_tenant_id>_<lowercase_object_id>`", value)
	}
	if err := ValidateLowercaseUUID(value[:36], "tenant_id"); err != nil {
		return fmt.Errorf("A2A incoming connection caller key %q: %w", value, err)
	}
	if err := ValidateLowercaseUUID(value[37:], "object_id"); err != nil {
		return fmt.Errorf("A2A incoming connection caller key %q: %w", value, err)
	}
	return nil
}

// A2ACallerKey returns a string validator enforcing ValidateA2ACallerKey.
func A2ACallerKey() validator.String {
	return stringRuleValidator{
		summary: "Invalid A2A Incoming Connection Key",
		desc:    "value must be `<lowercase_tenant_id>_<lowercase_object_id>`",
		check:   ValidateA2ACallerKey,
	}
}

// ValidateStrictName verifies that value matches the name rule the server applies to subagents, hooks,
// common prompts, tools, and A2A outgoing connections (^[A-Za-z0-9_-]{1,128}$). Unlike
// ValidateExtensionName, it rejects dots and limits the length.
func ValidateStrictName(value, noun string) error {
	if !strictNamePattern.MatchString(value) {
		return fmt.Errorf("%s name %q must contain 1 to 128 ASCII letters, digits, underscores, or hyphens", noun, value)
	}
	return nil
}

// StrictName returns a string validator enforcing ValidateStrictName for the given resource noun.
func StrictName(noun string) validator.String {
	return stringRuleValidator{
		summary: fmt.Sprintf("Invalid %s Name", capitalizeWord(noun)),
		desc:    fmt.Sprintf("value must be a valid %s name of 1 to 128 ASCII letters, digits, underscores, or hyphens", noun),
		check: func(v string) error {
			return ValidateStrictName(v, noun)
		},
	}
}

// ValidateA2AOutgoingName verifies that value matches the server's outgoing connection name pattern (^[A-Za-z0-9_-]{1,128}$).
func ValidateA2AOutgoingName(value string) error {
	return ValidateStrictName(value, "A2A outgoing connection")
}

// A2AOutgoingName returns a string validator enforcing ValidateA2AOutgoingName.
func A2AOutgoingName() validator.String {
	return stringRuleValidator{
		summary: "Invalid A2A Outgoing Connection Name",
		desc:    "value must contain 1 to 128 ASCII letters, digits, underscores, or hyphens",
		check:   ValidateA2AOutgoingName,
	}
}

// ValidateA2AAgentCardURL verifies that value is an absolute HTTPS DNS URL on the default port
// without credentials, fragments, backslashes, control characters, or dot traversal segments. The hostname
// must be lowercase and the path must be present, because the server otherwise stores a different URL.
func ValidateA2AAgentCardURL(value string) error {
	if strings.TrimSpace(value) == "" || strings.ContainsRune(value, '\\') {
		return fmt.Errorf("agent_card_url %q must be a valid absolute HTTPS DNS URL", value)
	}
	for _, r := range value {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return fmt.Errorf("agent_card_url %q must not contain whitespace or control characters", value)
		}
	}
	u, err := url.Parse(value)
	if err != nil || !u.IsAbs() || u.Scheme != "https" || u.User != nil || u.Fragment != "" || u.Port() != "" {
		return fmt.Errorf("agent_card_url %q must be an absolute HTTPS URL on the default port without credentials or fragments", value)
	}
	host := u.Hostname()
	if host == "" || net.ParseIP(host) != nil {
		return fmt.Errorf("agent_card_url %q must target a DNS hostname", value)
	}
	labels := strings.Split(host, ".")
	if len(labels) < 2 {
		return fmt.Errorf("agent_card_url %q must use a fully qualified DNS hostname", value)
	}
	for _, label := range labels {
		if !dnsLabelPattern.MatchString(label) {
			return fmt.Errorf("agent_card_url %q contains an invalid DNS label %q", value, label)
		}
	}
	if host != strings.ToLower(host) || u.Path == "" {
		return fmt.Errorf("agent_card_url %q must use a lowercase hostname and include a path (for example `https://example.com/.well-known/agent-card.json`), because the server rewrites other forms", value)
	}
	decodedPath, err := url.PathUnescape(u.EscapedPath())
	if err != nil {
		return fmt.Errorf("agent_card_url %q has an invalid URL path: %w", value, err)
	}
	for _, seg := range strings.FieldsFunc(decodedPath, func(r rune) bool { return r == '/' || r == '\\' }) {
		if seg == "." || seg == ".." {
			return fmt.Errorf("agent_card_url %q must not contain dot traversal path segments", value)
		}
	}
	return nil
}

// A2AAgentCardURL returns a string validator enforcing ValidateA2AAgentCardURL.
func A2AAgentCardURL() validator.String {
	return stringRuleValidator{
		summary: "Invalid Agent Card URL",
		desc:    "value must be an absolute HTTPS DNS URL on the default port with a lowercase hostname and a path, and without credentials, fragments, or dot traversal segments",
		check:   ValidateA2AAgentCardURL,
	}
}

// ValidateA2AManagedIdentityReference verifies that resourceID is an Azure managed identity resource ID
// that the server accepts for miType.
func ValidateA2AManagedIdentityReference(miType, resourceID string) error {
	if miType != "systemAssigned" && miType != "userAssigned" {
		return fmt.Errorf("managed_identity_reference.type %q must be `systemAssigned` or `userAssigned`", miType)
	}
	if strings.TrimSpace(resourceID) == "" || len(resourceID) > maxResourceIDLen {
		return fmt.Errorf("managed_identity_reference.resource_id must be a non-empty Azure resource ID of at most %d characters", maxResourceIDLen)
	}
	for _, r := range resourceID {
		if unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune("?#%\\", r) {
			return fmt.Errorf("managed_identity_reference.resource_id %q contains invalid characters", resourceID)
		}
	}
	segments := strings.Split(resourceID, "/")
	if len(segments) < 9 || len(segments)%2 != 1 || segments[0] != "" {
		return fmt.Errorf("managed_identity_reference.resource_id %q must be a valid Azure resource ID", resourceID)
	}
	if !strings.EqualFold(segments[1], "subscriptions") ||
		ValidateLowercaseUUID(strings.ToLower(segments[2]), "subscription ID") != nil ||
		!strings.EqualFold(segments[3], "resourceGroups") ||
		!strings.EqualFold(segments[5], "providers") {
		return fmt.Errorf("managed_identity_reference.resource_id %q must start with `/subscriptions/<subscription_id>/resourceGroups/<rg>/providers/...`", resourceID)
	}
	for _, seg := range segments[1:] {
		if seg == "" || seg == "." || seg == ".." {
			return fmt.Errorf("managed_identity_reference.resource_id %q contains empty or traversal path segments", resourceID)
		}
	}
	if miType == "userAssigned" {
		if len(segments) != 9 ||
			!strings.EqualFold(segments[6], "Microsoft.ManagedIdentity") ||
			!strings.EqualFold(segments[7], "userAssignedIdentities") {
			return fmt.Errorf("managed_identity_reference.resource_id %q must reference a `Microsoft.ManagedIdentity/userAssignedIdentities` resource when type is `userAssigned`", resourceID)
		}
	}
	return nil
}

// ValidateA2ADisplayName verifies an optional caller display name (max 128 characters, no control chars or line separators).
func ValidateA2ADisplayName(value string) error {
	if len([]rune(value)) > 128 || len(value) > 128 {
		return fmt.Errorf("caller_display_name must be at most 128 characters")
	}
	for _, r := range value {
		if unicode.IsControl(r) || r == '\u2028' || r == '\u2029' {
			return fmt.Errorf("caller_display_name must not contain line breaks or control characters")
		}
	}
	return nil
}

// A2ADisplayName returns a string validator enforcing ValidateA2ADisplayName.
func A2ADisplayName() validator.String {
	return stringRuleValidator{
		summary: "Invalid Caller Display Name",
		desc:    "value must be at most 128 characters without line breaks or control characters",
		check:   ValidateA2ADisplayName,
	}
}

// AgentMode returns a string validator that accepts `review` and `autonomous`. It also accepts the older
// `readonly` value with a warning because the server still stores it.
func AgentMode() validator.String {
	return agentModeValidator{}
}

type agentModeValidator struct{}

func (v agentModeValidator) Description(_ context.Context) string {
	return "value must be `review` or `autonomous`"
}

func (v agentModeValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v agentModeValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	switch value := req.ConfigValue.ValueString(); value {
	case "review", "autonomous":
	case "readonly":
		resp.Diagnostics.AddAttributeWarning(
			req.Path,
			"Deprecated Agent Mode",
			"The SRE Agent no longer has a separate `readonly` mode and treats this value as `review`. Use `review` instead.",
		)
	default:
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid Agent Mode",
			fmt.Sprintf("Agent mode %q must be `review` or `autonomous`.", value),
		)
	}
}

type stringRuleValidator struct {
	summary string
	desc    string
	check   func(string) error
}

func (v stringRuleValidator) Description(_ context.Context) string {
	return v.desc
}

func (v stringRuleValidator) MarkdownDescription(_ context.Context) string {
	return v.desc
}

func (v stringRuleValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if err := v.check(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, v.summary, err.Error())
	}
}

// CustomInstructions returns a validator for the server's limits on custom instruction text.
func CustomInstructions() validator.String {
	return stringRuleValidator{
		summary: "Invalid Custom Instructions",
		desc:    "value must be at most 16384 bytes and must not contain null bytes, `{{`, `}}`, or `<user-instruction>` tags",
		check: func(value string) error {
			if len(value) > 16*1024 {
				return fmt.Errorf("custom instructions are %d bytes long, and the limit is 16384 bytes", len(value))
			}
			lower := strings.ToLower(value)
			for _, forbidden := range []string{"\x00", "{{", "}}", "<user-instruction>", "</user-instruction>"} {
				if strings.Contains(lower, forbidden) {
					return fmt.Errorf("custom instructions must not contain %q", forbidden)
				}
			}
			return nil
		},
	}
}

// NonNullMapValues returns a map validator that rejects null map element values at plan time.
func NonNullMapValues() validator.Map {
	return nonNullMapValuesValidator{}
}

type nonNullMapValuesValidator struct{}

func (v nonNullMapValuesValidator) Description(_ context.Context) string {
	return "map entries must not have null values"
}

func (v nonNullMapValuesValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v nonNullMapValuesValidator) ValidateMap(_ context.Context, req validator.MapRequest, resp *validator.MapResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	for k, elem := range req.ConfigValue.Elements() {
		if elem.IsNull() {
			resp.Diagnostics.AddAttributeError(
				req.Path.AtMapKey(k),
				"Null Map Entry Value",
				fmt.Sprintf("Map entry %q must not be null. Remove the key to omit it instead of assigning null.", k),
			)
		}
	}
}
