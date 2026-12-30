# Resource Contract Specification: `sreagent_repository`

`sreagent_repository` manages a connected Git code repository on an Azure SRE
Agent data-plane instance. Its companion data source is
`data.sreagent_repository` (single lookup by `name`).

Shared transport, pre-flight GET, unmodeled-key preservation, HTML/404 guards,
import validation, external-ownership protection, and retry rules are defined
in [README.md](README.md).

## Authentication Prerequisites and Write-Only Feed Credentials

- **Host and organization credentials:** Private repositories require host or
  organization credentials (such as `sreagent_github_auth` or
  `sreagent_azure_devops_auth`) to be configured on the agent before the
  background Git clone can succeed. Public repositories clone without host
  credentials.
- **Write-only `feed_credentials` (Terraform 1.11+):** Each element configures
  an Azure DevOps package feed (`NuGet`, `Npm`, or `Pip`) using `pat_wo`
  (`WriteOnly: true`) paired with `pat_wo_version` (`>= 1`) so PATs are never
  written to Terraform plan or state. Because `GET /api/v2/repos/{name}`
  intentionally omits `feedCredentials` (`null`) for security, the provider
  preserves non-secret feed metadata and `pat_wo_version` from prior Terraform
  state on `Read`, omits `feedCredentials` on metadata-only `Update` calls,
  sends `pat: ""` for unchanged feeds when a sibling feed changes, and sends
  `feedCredentials: []` when clearing all feed credentials.

## Data-Plane API Routes

| Operation | Method and Path |
|---|---|
| List | `GET /api/v2/repos` |
| Read | `GET /api/v2/repos/{name}` |
| Create / Update | `PUT /api/v2/repos/{name}` (`type: "CodeRepo"`) |
| Delete | `DELETE /api/v2/repos/{name}` |

### JSON Payload Shape

```json
{
  "name": "service-app",
  "type": "CodeRepo",
  "properties": {
    "url": "https://github.com/contoso/service-app",
    "description": "Primary service application source repository.",
    "branch": "main",
    "sparseCheckoutPaths": ["src", "deploy"],
    "autoRegisterSkills": false
  }
}
```

## Resource Schema (`sreagent_repository`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `name` | `string` | Required | `RequiresReplace()` | `ExtensionName` | Path key. Case-preserving in state when server casing differs. |
| `url` | `string` | Required | None | HTTPS on port 443, no embedded passwords or unrelated userinfo (Azure DevOps `https://<org>@dev.azure.com/<org>/...` allowed), no query/fragment, no trailing `/` or `.git` | HTTPS clone URL. Mutable in place. |
| `description` | `string` | Optional | None | Non-blank | Optional summary. Cleared in-place by sending `""`. |
| `type` | `string` | Computed | Preserves state when `url` is unchanged | Server-derived (`GitHub`, `AzureDevOps`, `GitLab`) | Unconditionally derived by the server from `url`. |
| `branch` | `string` | Optional | None | Valid Git branch name | Git branch to check out; omit for the default branch. Cleared in-place by sending `""`. |
| `sparse_checkout_paths` | `set(string)` | Optional | None | Relative directory paths | Repository-relative paths for Git sparse checkout. Glob patterns are not supported. Mutually exclusive with `auto_register_skills = true`. Cleared in-place by sending `[]`. |
| `auto_register_skills` | `bool` | Optional, Computed | Default `false` | Mutually exclusive with non-empty `sparse_checkout_paths` | Static constant default. |
| `feed_credentials` | `list(object({ org_name = string, feed_url = string, feed_type = string, source_name = optional(string), pat_wo = optional(string), pat_wo_version = int64 }))` | Optional | None | HTTPS `feed_url`, `feed_type` in `NuGet`/`Npm`/`Pip`, `pat_wo` is `WriteOnly`, `pat_wo_version >= 1` | Non-secret metadata preserved from state on `Read` because server `GET` omits `feedCredentials`. Cleared in-place by sending `[]`. |

Volatile async clone and scan fields (`cloneStatus`, `localPath`,
`latestCommit`, `lastSuccessfulSync`, `errorMessage`, `scanStatus`,
`scanPullRequestUrl`, `connection`) are excluded from the managed resource
schema so background Git cloning never causes drift on a subsequent
`terraform plan`.

## Data Source Schema

- **`data.sreagent_repository`:** `name` (Required), Computed attributes
  covering every non-write-only resource attribute above (`feed_credentials` is
  omitted because the server never returns it on `GET`), plus point-in-time
  read-only status attributes: `clone_status`, `local_path`, `latest_commit`,
  `last_successful_sync`, `error_message`, `scan_status`, and
  `scan_pull_request_url`.

## Provider Behavior (Unit-Tested)

- Inherits all shared behaviors documented in [README.md](README.md) across
  CRUD, import, retries, and external-ownership handling.
- `url` validation requires `https://`, rejects embedded passwords or unrelated
  userinfo (`user:pass@`) while allowing Azure DevOps clone URLs of the form
  `https://<org>@dev.azure.com/<org>/...` without a password. It rejects non-default
  ports, query strings, fragments, and trailing `/` or `.git` suffixes.
- The resource preserves hostname casing, the optional Azure DevOps organization
  prefix, and an explicit `:443` when the server returns the equivalent URL.
  A different path still produces a diff. Import and data sources use the server URL.
- `sparse_checkout_paths` entries must be plain directory paths in the form the
  server stores: no globs, no backslashes, and no leading, trailing, or repeated
  `/`.
- `branch` follows Git branch naming rules (no spaces, `..`, leading `-`, or
  `.lock` suffix), so an invalid name fails at plan time.
- `ValidateConfig` rejects `auto_register_skills = true` combined with non-empty
  `sparse_checkout_paths` at plan time.
- `Update` sends `""` for cleared `description` and `branch` and `[]` for
  cleared `sparse_checkout_paths`, omits `feedCredentials` on metadata-only
  updates (and when `feed_credentials` is omitted in HCL) so stored or
  out-of-band feed PATs remain intact, sends `pat: ""` for unchanged feeds when
  a sibling feed changes, sends `feedCredentials: []` when clearing all feed
  credentials, preserves unmodeled keys such as `authConnectorName`, and omits
  read-only runtime status fields.
- Preserves prior `name` casing whenever `env.Name` matches case-insensitively.

## Observed Server Behavior (Verified 2026-12-14)

- `GET /api/v2/repos/{name}` returns HTTP `404` (`application/problem+json`)
  when absent, so pre-flight existence checks on `Create` work reliably.
  Lookups match `name` case-insensitively and return canonical casing.
- `PUT /api/v2/repos/{name}` returns HTTP `200` with the full `CodeRepo`
  envelope; no post-PUT refetch is required.
- The server normalizes `properties.url` by stripping trailing `/` and `.git`
  suffixes. On 2026-12-29, the server also lowercased the hostname and removed
  the organization prefix from an Azure DevOps clone URL.
- The server strips a trailing `/` from `sparseCheckoutPaths` entries and rejects
  glob patterns such as `src/**` with HTTP `400`.
- The server unconditionally derives `properties.type` from the `url` host
  (`github.com` -> `GitHub`, `gitlab.com` -> `GitLab`, Azure DevOps and other
  hosts -> `AzureDevOps`), overriding any client-supplied `type` value.
- `properties.autoRegisterSkills` defaults to `false`. Combining
  `autoRegisterSkills: true` with non-empty `sparseCheckoutPaths` returns HTTP
  `400` (`ValidationFailure: Skill auto-registration is not supported for
  repositories with sparse checkout paths.`).
- Omitting `sparseCheckoutPaths` on `PUT` preserves the previously stored list
  instead of clearing it. Sending `description: ""`, `branch: ""`, and
  `sparseCheckoutPaths: []` clears all three fields in-place and allows setting
  `autoRegisterSkills: true` in the same `PUT` request.
- `properties.url` can be updated in-place via `PUT`, which resets
  `cloneStatus` to `NotStarted` and triggers an async re-clone.
- After `PUT`, background cloning mutates `cloneStatus` (`NotStarted` ->
  `Cloning` -> `Ready` or `Failed`), `localPath`, `latestCommit`,
  `lastSuccessfulSync`, and `errorMessage` (which captures raw Git stderr
  progress output even when `cloneStatus` is `Ready`).
- Sending `authConnectorName` on `PUT` is ignored by the server (returned as
  `null`) when no matching connector binding applies.
- `GET /api/v2/repos/{name}` always omits `feedCredentials` (`null`) for
  security. On `PUT /api/v2/repos/{name}`, omitting `feedCredentials` preserves
  the existing stored feed list, sending `feedCredentials: []` clears all
  stored feeds, and sending a feed entry with an empty or null `pat` preserves
  the previously stored PAT for the matching `feedUrl` (matched
  case-insensitively).
- `DELETE /api/v2/repos/{name}` returns HTTP `204` on first delete and HTTP
  `404` on repeat delete.
