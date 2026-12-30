# Resource Contract Specification: `sreagent_github_auth`

`sreagent_github_auth` manages a GitHub authentication credential on an Azure
SRE Agent data-plane instance. Its companion data source is
`data.sreagent_github_auth` (single lookup by `name`).

Shared transport, pre-flight GET, unmodeled-key preservation, HTML/404 guards,
import validation, external-ownership protection, and retry rules are defined
in [README.md](README.md).

## Authentication Modes and Write-Only Secret Safety

- **Supported managed modes:** `Pat` (Personal Access Token, supported on
  `github.com` only) and `GitHubApp` (bring-your-own GitHub App using an Azure
  Key Vault RSA signing key URI, supported on `github.com` and
  `<tenant>.ghe.com`). Interactive browser OAuth (`OAuth`) is readable through
  the data source but is not writable via `PUT`.
- **Write-only PAT handling (Terraform 1.11+):** `pat_wo` sets `WriteOnly: true`
  so Terraform never writes the token into plan or state artifacts. `pat_wo` is
  read exclusively from `req.Config`, never from `req.Plan` or `req.State`, and
  is always stored as `null` in state. Increment `pat_wo_version` (`>= 1`) to
  trigger in-place PAT rotation.
- **Synchronous server-side validation:** The data plane validates both `Pat`
  (live `GET /user` against GitHub) and `GitHubApp` (Key Vault signing and
  GitHub authentication) synchronously during `PUT`, rejecting invalid
  credentials with HTTP `400` (`AuthConfigurationFailure`).

## Data-Plane API Routes

| Operation | Method and Path |
|---|---|
| List | `GET /api/v2/extendedAgent/githubAuths` |
| Read | `GET /api/v2/extendedAgent/githubAuths/{name}` |
| Create / Update | `PUT /api/v2/extendedAgent/githubAuths/{name}` (`type: "GitHubAuth"`) |
| Delete | `DELETE /api/v2/extendedAgent/githubAuths/{name}` |

Use lowercase names for resources, data source lookups, and import IDs.
Replace dots with underscores only in the hostname (`github_com` or
`contoso_ghe_com`). Keep dots in owner and repository names, for example
`github_com|contoso|service.app`. The provider encodes `|` as `%7C` in the URL.

### JSON Payload Shapes

PAT authentication:

```json
{
  "name": "github_com|contoso",
  "type": "GitHubAuth",
  "properties": {
    "authType": "Pat",
    "pat": "<write-only-token>",
    "scope": {
      "githubDomain": "github.com",
      "organizationOrUser": "contoso"
    }
  }
}
```

Bring-your-own GitHub App authentication:

```json
{
  "name": "contoso_ghe_com",
  "type": "GitHubAuth",
  "properties": {
    "authType": "GitHubApp",
    "clientId": "Iv1.0123456789abcdef",
    "privateKeySecretUri": "https://contoso-kv.vault.azure.net/keys/github-app-signing",
    "keyVaultManagedIdentityId": "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/contoso-rg/providers/Microsoft.ManagedIdentity/userAssignedIdentities/kv-reader",
    "scope": {
      "githubDomain": "contoso.ghe.com"
    }
  }
}
```

## Resource Schema (`sreagent_github_auth`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `name` | `string` | Required | `RequiresReplace()` | Lowercase, underscore-encoded host with optional `\|owner` and `\|repo` | Path key. |
| `auth_type` | `string` | Required | None | One of `Pat`, `GitHubApp` | Mutable in-place. |
| `pat_wo` | `string` | Optional, WriteOnly | None | Non-blank, `AlsoRequires(pat_wo_version)` | Never stored in state or plan. Required on `Create`/`Update` when `auth_type = "Pat"`. |
| `pat_wo_version` | `int64` | Optional | None | `>= 1` | Persisted rotation trigger. Required when `auth_type = "Pat"`. |
| `client_id` | `string` | Optional | None | Non-blank | Required when `auth_type = "GitHubApp"`. |
| `private_key_secret_uri` | `string` | Optional | None | HTTPS Key Vault URI; `/secrets/` warns | Key Vault key URI (`.../keys/<name>`). Required when `auth_type = "GitHubApp"`. |
| `key_vault_managed_identity_id` | `string` | Optional | None | User-assigned identity resource ID | Optional UAMI ARM resource ID for Key Vault access when `auth_type = "GitHubApp"`. |
| `scope` | `object({ github_domain = string, organization_or_user = optional(string), repository_name = optional(string) })` | Optional, Computed | Derived from `name` when omitted | All fields must be lowercase and match `name`. Use `github.com` or `<tenant>.ghe.com` for the domain. | Sending `scope` enforces exact single-tier storage on the server. |
| `expires_on` | `string` | Computed | Preserves state when `auth_type` and `pat_wo_version` are unchanged | None | Read-only UTC expiration timestamp, or null when non-expiring. |

Volatile server health fields (`isHealthy`, `lastError`, `lastCheckedAt`) are
excluded from the managed resource schema to prevent background health checks
from causing plan drift, and are surfaced on the read-only data source.

## Data Source Schema

- **`data.sreagent_github_auth`:** `name` (Required), Computed attributes
  covering all non-write-only resource attributes (`auth_type`, `client_id`,
  `private_key_secret_uri`, `key_vault_managed_identity_id`, `scope`,
  `expires_on`) plus read-only health attributes (`is_healthy`, `last_error`,
  `last_checked_at`). Never exposes `pat_wo` or `pat_wo_version`.

## Observed Server Behavior (Verified 2026-12-15, updated 2026-12-30)

- On 2026-12-30, `GET` returned HTTP `400` for mixed-case hosts, owners, or
  repositories and for a dotted host in the path. A lowercase repository name
  containing a dot passed validation and returned HTTP `404` for the absent credential.
- `GET /api/v2/extendedAgent/githubAuths` returns HTTP `200` with
  `{"value": [...], "nextLink": null}` and omits all stored tokens.
- `GET /api/v2/extendedAgent/githubAuths/{name}` returns HTTP `200` for both
  host-level (`github_com`) and `%7C`-escaped scoped names
  (`github_com%7C<org>`), and returns HTTP `404` (`application/problem+json`)
  when absent.
- `PUT /api/v2/extendedAgent/githubAuths/{name}` validates credentials live
  against GitHub and Key Vault and returns HTTP `400`
  (`AuthConfigurationFailure`) when authentication fails. Including `scope` in
  the request body forces exact single-tier storage (`exact = true`).
- `DELETE /api/v2/extendedAgent/githubAuths/{name}` is idempotent and returns
  HTTP `204`.
