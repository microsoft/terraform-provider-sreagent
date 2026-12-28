# Resource Contract Specification: `sreagent_gitlab_auth`

`sreagent_gitlab_auth` manages the agent's single GitLab.com credential.
Use `data.sreagent_gitlab_auth` to check its status. The data source takes
no arguments. Self-managed GitLab instances are not supported.

Shared transport, HTML/404 guards, import validation, external-ownership
protection, and retry rules are defined in [README.md](README.md).

## Data-Plane API Routes

| Operation | Method and Path |
|---|---|
| Read | `GET /api/v2/gitlab/auth` |
| Create / Update | `PUT /api/v2/gitlab/auth` |
| Delete | `DELETE /api/v2/gitlab/auth` |

### JSON Payload Shape

The `PUT` body holds only the token:

```json
{ "pat": "<token>" }
```

`GET` returns the credential status and never the token:

```json
{
  "configured": true,
  "authType": "Pat",
  "isHealthy": true,
  "lastError": null,
  "lastCheckedAt": "2026-12-23T10:00:00Z",
  "expiresOn": "2027-01-31T00:00:00Z"
}
```

## Resource Schema (`sreagent_gitlab_auth`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `id` | `string` | Computed | `UseStateForUnknown()` | None | Always `default`. |
| `pat_wo` | `string` | Required, WriteOnly | None | Not blank | `pat`. Never stored in plan or state. |
| `pat_wo_version` | `int64` | Required | None | `>= 1` | Not sent. A change sends `pat_wo` again. |
| `auth_type` | `string` | Computed | Kept unless `pat_wo_version` changes | None | `authType` |
| `expires_on` | `string` | Computed | Kept unless `pat_wo_version` changes | None | `expiresOn` |

## Data Source Schema

- **`data.sreagent_gitlab_auth`:** Computed `id`, `configured`, `auth_type`,
  `expires_on`, `is_healthy`, `last_error`, and `last_checked_at`. When the
  agent has no credential, `configured` is `false` and `id` remains `default`.
  All other attributes are null.

## Provider Behavior (Unit-Tested)

- `Create` reads the status first and fails with an import hint when a
  credential exists.
- If `GET` returns an empty body or omits a boolean `configured` value,
  the provider reports an error. It keeps state and does not send a `PUT`.
- `Read` removes the resource from state, with a warning, when `configured` is
  `false`. A 404 is an error and keeps the resource in state.
- `Update` runs only when `pat_wo_version` changes.
- `Delete` checks that `GET` returns `configured: false` before reporting
  success. It does not revoke the token in GitLab.
- HTTP errors include the status and available request IDs. The provider
  omits the response body because it could contain the token.
- The import ID is `default`. The token can't be imported, so the first apply
  after an import sends `pat_wo`.

## Observed Server Behavior (Verified 2026-12-23)

- `GET` returns HTTP `200` with `configured: false` and null fields when the
  agent has no credential.
- `PUT` checks the token with GitLab first. A rejected token returns HTTP `400`
  with `{"message": "...", "success": false}`, and nothing is stored.
- `DELETE` returns HTTP `200`, also when no credential exists.
- Live acceptance verified (2026-12-31): `TestAcc_GitLabAuthResource_RejectedToken`
  and `TestAcc_GitLabAuthResource_Lifecycle` (create, write-only rotation,
  data-source read, import, destroy, and no-token-in-state check) passed
  against a live dev agent with a GitLab.com PAT (`read_api`, `read_repository`).
