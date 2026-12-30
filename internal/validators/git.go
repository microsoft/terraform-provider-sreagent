// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package validators

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// GitBranch returns a string validator that applies the agent's branch name rules.
func GitBranch() validator.String {
	return stringRuleValidator{
		summary: "Invalid Git Branch Name",
		desc:    "value must be a valid Git branch name without spaces",
		check: func(value string) error {
			if !validGitBranch(value) {
				return fmt.Errorf("value %q is not a valid Git branch name", value)
			}
			return nil
		},
	}
}

func validGitBranch(value string) bool {
	if value == "" || value == "@" || strings.ContainsAny(value, " \\~^:?*[") || strings.ContainsFunc(value, unicode.IsControl) {
		return false
	}
	for _, sequence := range []string{"..", "//", "@{", "/."} {
		if strings.Contains(value, sequence) {
			return false
		}
	}
	for _, prefix := range []string{"-", "/", "."} {
		if strings.HasPrefix(value, prefix) {
			return false
		}
	}
	for _, suffix := range []string{"/", ".", ".lock"} {
		if strings.HasSuffix(value, suffix) {
			return false
		}
	}
	return true
}

// ValidateRepositoryDirectoryPath verifies that value is a relative directory path in the form the server
// stores: `/` separators, no glob characters, and no leading, trailing, or repeated slashes.
func ValidateRepositoryDirectoryPath(value string) error {
	if strings.TrimSpace(value) == "" || strings.TrimSpace(value) != value {
		return fmt.Errorf("path %q must not be empty or have leading or trailing whitespace", value)
	}
	for _, r := range value {
		if unicode.IsControl(r) || strings.ContainsRune(`\*?[]:`, r) {
			return fmt.Errorf("path %q must be a plain directory path without backslashes, colons, control characters, or the glob characters `*`, `?`, `[`, and `]`", value)
		}
	}
	if strings.HasPrefix(value, "-") || strings.HasPrefix(value, "!") {
		return fmt.Errorf("path %q must not start with `-` or `!`", value)
	}
	for _, seg := range strings.Split(value, "/") {
		switch {
		case seg == "":
			return fmt.Errorf("path %q must not have a leading, trailing, or repeated `/`", value)
		case seg == "." || seg == ".." || strings.EqualFold(seg, ".git"):
			return fmt.Errorf("path %q must not contain the segment %q", value, seg)
		}
	}
	return nil
}

// RepositoryDirectoryPath returns a string validator enforcing ValidateRepositoryDirectoryPath.
func RepositoryDirectoryPath() validator.String {
	return stringRuleValidator{
		summary: "Invalid Repository Directory Path",
		desc:    "value must be a repository-relative directory path without glob characters or a leading or trailing slash",
		check:   ValidateRepositoryDirectoryPath,
	}
}
