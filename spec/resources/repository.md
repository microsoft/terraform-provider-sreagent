# Resource Contract Specification: `sreagent_repository`

`sreagent_repository` manages a connected Git code repository on an Azure SRE
Agent data-plane instance. Companion data sources are
`data.sreagent_repository` (single lookup by `name`) and
`data.sreagent_repositories` (sorted list of all connected repositories).

Shared transport, pre-flight GET, unmodeled-key preservation, HTML/404 guards,
import validation, external-ownership protection, and retry rules are defined
in [README.md](README.md).

## Authentication Prerequisites and Deferred Fields

- **Host and organization credentials:** Private repositories require host or
  organization credentials (such as GitHub OAuth/PAT or Azure DevOps
  organization authentication) to be configured on the agent before the
  background Git clone can succeed. Public repositories clone without host
  credentials.
- **Deferred `feedCredentials`:** Package feed credentials (`feedCredentials`
  containing secret PATs) are deferred for v0.1. Because `extensionClient.Update`
  merges unmodeled server keys on `PUT`, any `feedCredentials` configured out
  of band are preserved automatically during Terraform updates.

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
| `url` | `string` | Required | None | HTTPS URL, no embedded passwords or unrelated userinfo (Azure DevOps `https://<org>@dev.azure.com/<org>/...` allowed), no query/fragment, no trailing `/` or `.git` | Canonical HTTPS clone URL. Mutable in-place. |
| `description` | `string` | Optional | None | Non-blank | Optional summary. Cleared in-place by sending `""`. |
| `type` | `string` | Computed | Preserves state when `url` is unchanged | Server-derived (`GitHub`, `AzureDevOps`, `GitLab`) | Unconditionally derived by the server from `url`. |
| `branch` | `string` | Optional | None | Non-blank | Git branch to check out; omit for the default branch. Cleared in-place by sending `""`. |
| `sparse_checkout_paths` | `set(string)` | Optional | None | Non-blank elements | Repository-relative paths for Git sparse checkout. Mutually exclusive with `auto_register_skills = true`. Cleared in-place by sending `[]`. |
| `auto_register_skills` | `bool` | Optional, Computed | Default `false` | Mutually exclusive with non-empty `sparse_checkout_paths` | Static constant default. |

Volatile async clone and scan fields (`cloneStatus`, `localPath`,
`latestCommit`, `lastSuccessfulSync`, `errorMessage`, `scanStatus`,
`scanPullRequestUrl`, `connection`) are excluded from the managed resource
schema so background Git cloning never causes drift on a subsequent
`terraform plan`.

## Data Source Schemas

- **`data.sreagent_repository`:** `name` (Required), Computed attributes
  covering every resource attribute above, plus point-in-time read-only status
  attributes: `clone_status`, `local_path`, `latest_commit`,
  `last_successful_sync`, and `scan_status`.
- **`data.sreagent_repositories`:** Computed `repositories` list sorted by
  `name` using the same item attributes.

## Provider Behavior (Unit-Tested)

- Inherits all shared behaviors documented in [README.md](README.md) across
  CRUD, import, retries, and external-ownership handling.
- `url` validation requires `https://`, rejects embedded passwords or unrelated
  userinfo (`user:pass@`) while allowing Azure DevOps clone URLs of the form
  `https://<org>@dev.azure.com/<org>/...` without a password, rejects query
  strings or fragments, and rejects trailing `/` or `.git` suffixes so
  Terraform configuration matches the canonical URL stored by the server.
- `ValidateConfig` rejects `auto_register_skills = true` combined with non-empty
  `sparse_checkout_paths` at plan time.
- `Update` sends `""` for cleared `description` and `branch` and `[]` for
  cleared `sparse_checkout_paths`, while preserving unmodeled keys such as
  `feedCredentials` and `authConnectorName` and omitting read-only runtime
  status fields.
- Preserves prior `name` casing whenever `env.Name` matches case-insensitively.

## Observed Server Behavior (Verified 2026-12-14)

- `GET /api/v2/repos/{name}` returns HTTP `404` (`application/problem+json`)
  when absent, so pre-flight existence checks on `Create` work reliably.
  Lookups match `name` case-insensitively and return canonical casing.
- `PUT /api/v2/repos/{name}` returns HTTP `200` with the full `CodeRepo`
  envelope; no post-PUT refetch is required.
- The server normalizes `properties.url` by stripping trailing `/` and `.git`
  suffixes.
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
- `DELETE /api/v2/repos/{name}` returns HTTP `204` on first delete and HTTP
  `404` on repeat delete.
