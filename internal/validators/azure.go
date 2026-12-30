// Copyright Microsoft Corporation 2026
// SPDX-License-Identifier: MIT

package validators

import (
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

var (
	guidPattern                 = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	userAssignedIdentityPattern = regexp.MustCompile(`(?i)^/subscriptions/[0-9a-f-]{36}/resourceGroups/[^/]+/providers/Microsoft\.ManagedIdentity/userAssignedIdentities/[^/]+$`)
)

// GUID returns a string validator that accepts a GUID in 8-4-4-4-12 hexadecimal format.
func GUID() validator.String {
	return stringRuleValidator{
		summary: "Invalid GUID",
		desc:    "value must be a valid GUID (for example 11111111-2222-3333-4444-555555555555)",
		check: func(value string) error {
			if !guidPattern.MatchString(value) {
				return fmt.Errorf("value %q must be a valid GUID in 8-4-4-4-12 hexadecimal format (for example \"11111111-2222-3333-4444-555555555555\")", value)
			}
			return nil
		},
	}
}

// UserAssignedIdentityID returns a string validator that accepts the resource ID of a user-assigned managed identity.
func UserAssignedIdentityID() validator.String {
	return stringRuleValidator{
		summary: "Invalid User-Assigned Identity ID",
		desc:    "value must be the full Azure resource ID of a user-assigned managed identity",
		check: func(value string) error {
			if !userAssignedIdentityPattern.MatchString(value) {
				return fmt.Errorf("value %q must be a resource ID like `/subscriptions/<subscription-id>/resourceGroups/<group>/providers/Microsoft.ManagedIdentity/userAssignedIdentities/<name>`", value)
			}
			return nil
		},
	}
}

// KeyVaultKeyURI returns a string validator that accepts an HTTPS Azure Key Vault key or secret URI.
// The host is not checked against a suffix because it differs between Azure clouds.
func KeyVaultKeyURI() validator.String {
	return stringRuleValidator{
		summary: "Invalid Key Vault Key URI",
		desc:    "value must be an HTTPS Azure Key Vault key URI without credentials, a port, a query, or a fragment",
		check: func(value string) error {
			if keyVaultCollection(value) == "" {
				return fmt.Errorf("value %q must be an HTTPS Key Vault key URI like `https://<vault>.vault.azure.net/keys/<key-name>`, without credentials, a port, a query, or a fragment", value)
			}
			return nil
		},
	}
}

// IsKeyVaultSecretURI reports whether value is a well-formed Key Vault URI in the secrets collection.
func IsKeyVaultSecretURI(value string) bool {
	return keyVaultCollection(value) == "secrets"
}

func keyVaultCollection(value string) string {
	u, err := url.Parse(value)
	if err != nil || !strings.EqualFold(u.Scheme, "https") || u.Hostname() == "" || u.User != nil ||
		(u.Port() != "" && u.Port() != "443") || u.RawQuery != "" || u.ForceQuery || strings.Contains(value, "#") {
		return ""
	}
	segments := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
	if len(segments) < 2 || len(segments) > 3 || segments[1] == "" || segments[len(segments)-1] == "" {
		return ""
	}
	switch collection := strings.ToLower(segments[0]); collection {
	case "keys", "secrets":
		return collection
	default:
		return ""
	}
}
