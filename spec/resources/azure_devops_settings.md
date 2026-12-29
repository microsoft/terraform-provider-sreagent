# Resource Contract Specification: `sreagent_azure_devops_settings`

`sreagent_azure_devops_settings` turns groups of built-in Azure DevOps tools on
or off for the whole agent. Its companion data source is
`data.sreagent_azure_devops_settings` (no arguments).

The settings always exist, so an agent supports one instance of this resource.

Shared transport, HTML/404 guards, import validation, external-ownership
protection, and retry rules are defined in [README.md](README.md).

## Data-Plane API Routes

| Operation | Method and Path |
|---|---|
| Read | `GET /api/v2/azuredevops/config` |
| Create / Update | `PUT /api/v2/azuredevops/config` |
| Delete (reset) | `PUT /api/v2/azuredevops/config` with every group `true` |

### JSON Payload Shape

The object is flat, without a `name`, `type`, or `properties` envelope:

```json
{
  "code": true,
  "workItems": true,
  "pipelines": true,
  "search": true,
  "testPlans": false,
  "wiki": false
}
```

## Resource Schema (`sreagent_azure_devops_settings`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `id` | `string` | Computed | `UseStateForUnknown()` | None | Always `default`. |
| `code` | `bool` | Optional, Computed | `true` | None | `code` |
| `work_items` | `bool` | Optional, Computed | `true` | None | `workItems` |
| `pipelines` | `bool` | Optional, Computed | `true` | None | `pipelines` |
| `search` | `bool` | Optional, Computed | `true` | None | `search` |
| `test_plans` | `bool` | Optional, Computed | `true` | None | `testPlans` |
| `wiki` | `bool` | Optional, Computed | `true` | None | `wiki` |

## Data Source Schema

- **`data.sreagent_azure_devops_settings`:** Computed `id`, `code`,
  `work_items`, `pipelines`, `search`, `test_plans`, and `wiki`.

## Provider Behavior (Unit-Tested)

- `Create` requires import if any group is off, even if the configuration matches.
- Every write checks the latest ownership markers and refuses to change
  externally managed settings.
- `GET` and `PUT` responses must contain all six boolean values. A missing
  or null switch returns an error.
- Every write sends all six groups and keeps keys that the provider does not
  model. Terraform enables omitted groups, even if previously disabled.
- `Read` treats a 404 as an error and keeps the resource in state.
- `Delete` turns every group back on.
- The import ID is `default`.

## Observed Server Behavior (Verified 2026-12-23)

- `GET` returns HTTP `200` with all six fields on an agent that was never
  configured. Every value is `true`.
- `PUT` returns HTTP `200` with the stored object. An omitted field becomes
  `true`.
- The route has no `DELETE`.
- Writes require the SRE Agent Administrator role.
