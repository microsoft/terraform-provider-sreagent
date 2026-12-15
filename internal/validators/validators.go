// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

// Package validators provides shared Terraform schema and import validators for SRE Agent resources.
package validators

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

var extensionNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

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
