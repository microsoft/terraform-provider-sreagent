# Resource Contract Specification: `sreagent_azure_devops_auth`

`sreagent_azure_devops_auth` manages an Azure DevOps organization
authentication credential on an Azure SRE Agent data-plane instance. Its
companion data source is `data.sreagent_azure_devops_auth` (single lookup by
`name`).

Shared transport, pre-flight GET, HTML/404 guards, import validation,
external-ownership protection, and retry rules are defined in
[README.md](README.md).

## Authentication Modes and Write-Only Secret Safety

- **Supported managed modes:** `Pat` (Personal Access Token) and
  `ManagedIdentity` (system-assigned or user-assigned Azure Managed Identity,
  optionally paired with Microsoft Entra federated identity credentials via
  `federated_client_id` and `federated_tenant_id`). Interactive browser OAuth
  (`OAuth`) is readable through the data source but is not writable via `PUT`.
- **Write-only PAT handling (Terraform 1.11+):** `pat_wo` sets `WriteOnly: true`
  so Terraform never writes the token into plan or state artifacts. `pat_wo` is
  read exclusively from `req.Config`, never from `req.Plan` or `req.State`, and
  is always stored as `null` in state. Increment `pat_wo_version` (`>= 1`) to
  trigger in-place PAT rotation.
- **Server-side validation:**
  - `Pat`: The server probes Azure DevOps organization access synchronously
    during `PUT` and rejects invalid tokens or inaccessible organizations with
    HTTP `401`/`403`.
  - `ManagedIdentity`: The server acquires an Entra token for the specified
    managed identity. If the token is acquired but organization-level access
    cannot be verified yet, the server stores the configuration, returns HTTP
    `200` with a non-fatal `warning` field (surfaced as a Terraform warning
    diagnostic), and records the warning in `lastError`.

## Data-Plane API Routes

| Operation | Method and Path |
|---|---|
| List | `GET /api/v2/azuredevops/orgs` |
| Read | `GET /api/v2/azuredevops/orgs/{name}` |
| Create / Update | `PUT /api/v2/azuredevops/orgs/{name}` (followed by `GET` refetch) |
| Delete | `DELETE /api/v2/azuredevops/orgs/{name}` (or `DELETE /api/v2/azuredevops/orgs?org={name}` when `name` contains `/`) |

`GET` needs the `Microsoft.App/agents/memory/read` data action. `PUT` and
`DELETE` need `Microsoft.App/agents/memory/write`. GitHub authentication uses
the `Microsoft.App/agents/extendedagents/*` data actions instead, so a custom
role that covers both resources needs both sets.

### JSON Payload Shapes

Managed Identity authentication:

```json
{
  "authType": "ManagedIdentity",
  "identity": "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/contoso-rg/providers/Microsoft.ManagedIdentity/userAssignedIdentities/ado-reader",
  "scope": {
    "organizationName": "contoso"
  }
}
```

PAT authentication:

```json
{
  "authType": "Pat",
  "pat": "<write-only-token>",
  "scope": {
    "organizationName": "contoso"
  }
}
```

## Resource Schema (`sreagent_azure_devops_auth`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `name` | `string` | Required | `RequiresReplace()` | 1-50 chars, alphanumeric + hyphens, starts/ends alphanumeric | Azure DevOps organization name. |
| `auth_type` | `string` | Required | None | One of `Pat`, `ManagedIdentity` | Mutable in-place. |
| `pat_wo` | `string` | Optional, WriteOnly | None | Non-blank, `AlsoRequires(pat_wo_version)` | Never stored in state or plan. Required on `Create`/`Update` when `auth_type = "Pat"`. |
| `pat_wo_version` | `int64` | Optional | None | `>= 1` | Persisted rotation trigger. Required when `auth_type = "Pat"`. |
| `identity` | `string` | Optional | None | Non-blank | Managed identity (`system` or full UAMI resource ID). Required when `auth_type = "ManagedIdentity"`. |
| `federated_client_id` | `string` | Optional | None | Non-blank, `AlsoRequires(federated_tenant_id)` | Optional federated Entra app client ID (`ManagedIdentity` only). |
| `federated_tenant_id` | `string` | Optional | None | Non-blank, `AlsoRequires(federated_client_id)` | Optional federated Entra tenant ID (`ManagedIdentity` only). |
| `organization_name` | `string` | Optional, Computed | Defaults to lowercase `name` when omitted | Must match `name` case-insensitively | Maps to `scope.organizationName`. |
| `expires_on` | `string` | Computed | Preserves state when `auth_type` and `pat_wo_version` are unchanged | None | Read-only UTC expiration timestamp, or null when non-expiring. |

Volatile server health fields (`isHealthy`, `lastError`, `lastCheckedAt`) are
excluded from the managed resource schema to prevent background health checks
from causing plan drift, and are surfaced on the read-only data source.

## Data Source Schema

- **`data.sreagent_azure_devops_auth`:** `name` (Required), Computed attributes
  covering all non-write-only resource attributes (`auth_type`, `identity`,
  `federated_client_id`, `federated_tenant_id`, `organization_name`,
  `expires_on`) plus read-only health attributes (`is_healthy`, `last_error`,
  `last_checked_at`). Never exposes `pat_wo` or `pat_wo_version`.

## Observed Server Behavior (Verified 2026-12-15)

- `GET /api/v2/azuredevops/orgs` returns HTTP `200` with `{"values": [...]}`
  containing flat `AdoAuthView` objects (no `{name, type, properties}` envelope)
  and never returns stored PATs.
- `GET /api/v2/azuredevops/orgs/{name}` returns HTTP `200` with a flat
  `AdoAuthView` object when present, or HTTP `404`
  (`{"message": "...", "success": false}`) when absent.
- `PUT /api/v2/azuredevops/orgs/{name}` returns HTTP `200` with
  `{"message": "...", "success": true, "warning": "..."}` rather than the stored
  view, so the client refetches with `GET /api/v2/azuredevops/orgs/{name}`.
- For `ManagedIdentity` with an assigned agent identity, `PUT` succeeds with
  HTTP `200` even when the organization-level probe returns 404, emitting a
  non-fatal `warning` string and persisting the entry.
- For `Pat`, `PUT` validates the token against Azure DevOps and returns HTTP
  `403` when the organization probe fails.
- `DELETE /api/v2/azuredevops/orgs/{name}` returns HTTP `200` with
  `{"deleted": true, "success": true}` on first delete and
  `{"deleted": false, "success": true}` when already absent. Legacy names
  containing `/` require the query form
  `DELETE /api/v2/azuredevops/orgs?org={name}`.
