# Resource Contract Specification: `sreagent_plugin_marketplace`

`sreagent_plugin_marketplace` manages a connected Git plugin marketplace on an
Azure SRE Agent data-plane instance. Its companion data source is
`data.sreagent_plugin_marketplace` (single lookup by `name`).

Shared transport, pre-flight GET, unmodeled-key preservation, HTML/404 guards,
import validation, external-ownership protection, and retry rules are defined
in [README.md](README.md).

## Prerequisites and Write-Only Credentials

- **Valid `marketplace.json` manifest:** The SRE Agent data plane validates
  the target repository synchronously during `PUT` and rejects repositories
  that do not contain a valid `marketplace.json` manifest in one of the
  supported paths (such as `marketplace.json`, `.plugin/marketplace.json`, or
  `.github/plugin/marketplace.json`).
- **Host authentication:** Private repositories require shared host or
  organization authentication (such as GitHub or Azure DevOps OAuth) to be
  configured on the agent, or a per-marketplace PAT override via
  `credentials`. Public repositories clone without per-marketplace credentials.
- **Write-only `credentials` (Terraform 1.11+):** `credentials.pat_wo` sets
  `WriteOnly: true` and is paired with `credentials.pat_wo_version` (`>= 1`) so
  Personal Access Tokens are never stored in Terraform plan or state. On
  metadata-only updates (when `source_url` and `credentials.pat_wo_version`
  are unchanged), `PUT` omits `credentials` so the server preserves the stored
  PAT without resending it. To clear a stored PAT, set
  `credentials.auth_method = "host-default"` or remove the `credentials` block
  (both send `{"authMethod": "host-default"}`).

## Data-Plane API Routes

| Operation | Method and Path |
|---|---|
| List | `GET /api/v2/extendedAgent/pluginMarketplaces` |
| Read | `GET /api/v2/extendedAgent/pluginMarketplaces/{name}` |
| Create / Update | `PUT /api/v2/extendedAgent/pluginMarketplaces/{name}` (`type: "Marketplace"`) |
| Delete | `DELETE /api/v2/extendedAgent/pluginMarketplaces/{name}` |

### JSON Payload Shape

```json
{
  "name": "contoso-plugins",
  "type": "Marketplace",
  "properties": {
    "sourceType": "github",
    "sourceUrl": "contoso/sre-plugins",
    "description": "Shared Contoso SRE Agent plugin catalog.",
    "owner": {
      "name": "Contoso Platform Team",
      "email": "platform@contoso.example"
    }
  }
}
```

## Resource Schema (`sreagent_plugin_marketplace`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `name` | `string` | Required | `RequiresReplace()` | `ExtensionName` | Path key. Case-preserving in state when server casing differs. |
| `source_type` | `string` | Required | None | One of `github`, `git-url` | Marketplace source kind. Mutable in-place. |
| `source_url` | `string` | Required | None | `owner/repo` shorthand or `https://` URL without embedded userinfo, query strings, or fragments | Repository location stored verbatim by the server. Mutable in-place. |
| `description` | `string` | Optional | None | Non-blank | Optional summary. Cleared in-place by sending `""`. |
| `owner` | `object({ name = string, email = optional(string) })` | Optional | None | Non-blank `name` (required inside `owner`) and non-blank `email` when set | Optional marketplace owner metadata. Cleared in-place by sending `{"name": "", "email": ""}`. |
| `credentials` | `object({ auth_method = string, pat_wo = optional(string), pat_wo_version = optional(int64) })` | Optional | None | `auth_method` in `host-default`, `pat`; `pat_wo` is `WriteOnly` and requires `pat_wo_version >= 1` | Optional per-marketplace credential override. Metadata-only updates omit `credentials` to preserve stored PAT; clearing sends `{"authMethod": "host-default"}`. |

Volatile async clone and host-authentication fields (`cloneStatus`,
`cloneOperationId`, `authentication`) are excluded from the managed resource
schema. Excluding them prevents background Git cloning and health checks from
causing drift on a subsequent `terraform plan`.

## Data Source Schema

- **`data.sreagent_plugin_marketplace`:** `name` (Required), Computed
  attributes covering every non-write-only resource attribute above (including
  read-only `credentials.auth_method`, never `pat_wo` or `pat_wo_version`),
  plus point-in-time read-only status attributes: `clone_status`,
  `clone_error`, `clone_operation_id`, `authentication_mode`,
  `authentication_provider`, and `authentication_healthy`.

## Provider Behavior (Unit-Tested)

- Inherits all shared behaviors documented in [README.md](README.md) across
  CRUD, import, retries, and external-ownership handling.
- `source_type` validation restricts values to `github` or `git-url` at plan
  time.
- `source_url` validation accepts either strict `owner/repo` shorthand or a
  lowercase `https://` URL with a valid host and path. Shorthand segments must
  match `[A-Za-z0-9_.-]` without leading `-`, `.` or `..`, or a trailing `/`.
  Both forms reject embedded credentials (`user:pass@`), query strings, and
  fragments.
- `Update` sends `""` for cleared `description` and `{"name": "", "email": ""}`
  for cleared `owner` (or `email: ""` when only `owner.email` is cleared),
  omits `credentials` on metadata-only updates (and when `credentials` is
  omitted from HCL) so stored or out-of-band PATs remain intact, preserves
  unmodeled keys, and omits read-only runtime status fields (`cloneStatus`,
  `cloneOperationId`, `authentication`).
- `Read` normalizes empty server `owner` objects (`{"name": "", "email": null}`
  or `{"name": "", "email": ""}`) to `null` so minimal configurations and
  cleared updates stay free of drift.
- Preserves prior `name` casing whenever `env.Name` matches case-insensitively.

## Observed Server Behavior (Verified 2026-12-14)

- `GET /api/v2/extendedAgent/pluginMarketplaces` returns HTTP `200` with
  `{"value": [...], "nextLink": null}`.
- `GET /api/v2/extendedAgent/pluginMarketplaces/{name}` returns HTTP `404`
  (`application/problem+json`) when absent, so pre-flight existence checks on
  `Create` work reliably. Lookups match `name` case-insensitively and return
  stored casing.
- `PUT /api/v2/extendedAgent/pluginMarketplaces/{name}` validates
  `marketplace.json` synchronously and returns HTTP `400` (`ValidationFailure`)
  when no valid manifest exists in the repository. On success, `PUT` returns
  HTTP `200` with the full `Marketplace` envelope; no post-PUT refetch is
  needed.
- Both `sourceType` and `sourceUrl` can be updated in-place via `PUT`. The
  server stores `sourceUrl` verbatim (including `.git` suffixes when provided)
  and rejects invalid `owner/repo` shorthand such as trailing `/` with HTTP
  `400`.
- When `owner` is omitted on create, the server returns
  `"owner": {"name": "", "email": null}`.
- Omitting `description` or `owner`, or sending `"owner": null`, on `PUT`
  preserves the previously stored values. Sending `"description": ""` clears
  `description`, sending `"owner": {"name": "<name>", "email": ""}` clears
  `owner.email`, and sending `"owner": {"name": "", "email": ""}` clears both
  `owner` fields.
- After `PUT`, background cloning starts immediately with
  `cloneStatus: "Cloning"` and a new UUID `cloneOperationId`, then transitions
  to `cloneStatus: "Ready"` without overwriting `owner` or `description`. The
  `authentication` object reports shared connection health (`mode`,
  `connection.provider`, `connection.isHealthy`, `connection.lastCheckedAt`).
- `DELETE /api/v2/extendedAgent/pluginMarketplaces/{name}` returns HTTP `202`
  on first delete (with an immediate subsequent `GET` returning HTTP `404`) and
  HTTP `204` on repeat delete of a non-existent marketplace.
- `cloneError` holds the clone failure text and is null after a successful
  clone. A repository that the server cannot reach fails the `PUT` itself with
  HTTP `401` (2026-12-23), so `cloneError` reports only later failures.
