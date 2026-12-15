# Resource Contract Specification: `sreagent_response_plan`

`sreagent_response_plan` manages an incident response plan (incident filter) on
an Azure SRE Agent data-plane instance. Companion data sources are
`data.sreagent_response_plan` (single lookup by `name`) and
`data.sreagent_response_plans` (sorted list of all response plans).

Shared transport, pre-flight GET, unmodeled-key preservation, HTML/404 guards,
import validation, external-ownership protection, and retry rules are defined
in [README.md](README.md).

## Data-Plane API Routes

| Operation | Method and Path |
|---|---|
| List | `GET /api/v2/incidentManagement/incidentFilters` |
| Read | `GET /api/v2/incidentManagement/incidentFilters/{name}` |
| Create / Update | `PUT /api/v2/incidentManagement/incidentFilters/{name}` (`type: "IncidentFilter"`) |
| Delete | `DELETE /api/v2/incidentManagement/incidentFilters/{name}` |

### JSON Payload Shape

Unlike extension routes under `/api/v2/extendedAgent/`, `incidentFilters` uses
`properties.name` as the portal display name while the top-level envelope
`name` matches the URL path segment.

```json
{
  "name": "sev1-api-alerts",
  "type": "IncidentFilter",
  "properties": {
    "name": "Sev1 API Alerts",
    "incidentPlatform": "AzMonitor",
    "handlingAgent": "incident-investigator",
    "agentMode": "review",
    "isEnabled": true,
    "priorities": ["Sev0", "Sev1"],
    "titleContains": "api-gateway",
    "titleNotContains": ["synthetic", "canary"],
    "impactedService": "checkout-api",
    "alertId": "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/ops-rg/providers/Microsoft.Insights/metricAlerts/api-5xx",
    "azMonitorFilterSettings": {
      "targetResourceType": "Microsoft.App/containerApps",
      "targetResource": "/subscriptions/00000000-0000-0000-0000-000000000000/resourceGroups/ops-rg/providers/Microsoft.App/containerApps/checkout-api"
    },
    "mergeEnabled": true,
    "mergeWindowHours": 3,
    "maxAutomatedInvestigationAttempts": 3,
    "investigationStartDelaySeconds": 60
  }
}
```

## Resource Schema (`sreagent_response_plan`)

| Attribute | Type | Requirement | Modifiers / Default | Validation | Notes |
|---|---|---|---|---|---|
| `name` | `string` | Required | `RequiresReplace()` | `ExtensionName` | Path key. Matched case-sensitively. |
| `display_name` | `string` | Optional, Computed | Defaults to `name` when omitted | Non-blank | Portal display name (`properties.name`), matching `az sre response-plan create`. |
| `incident_platform` | `string` | Required | None | Non-blank | Platform configured on the agent (for example `AzMonitor`, `PagerDuty`, `ServiceNow`). |
| `handling_agent` | `string` | Required | None | Non-blank | Existing subagent name (`sreagent_subagent.name`) or `meta_agent`. |
| `agent_mode` | `string` | Optional, Computed | Default `"autonomous"` | `readonly`, `review`, `autonomous` | Static constant default matching `az sre response-plan create`. |
| `enabled` | `bool` | Optional, Computed | Default `true` | None | Maps to `properties.isEnabled`. |
| `priorities` | `set(string)` | Optional | None | Non-blank elements | Severity/priority values (`Sev0`, `Sev1`, `P1`, etc.). |
| `title_contains` | `string` | Optional | None | Non-blank | Mutually exclusive with `title_contains_all` and `title_contains_any`. |
| `title_contains_all` | `set(string)` | Optional | None | Non-blank elements | AND keywords; mutually exclusive with `title_contains`. |
| `title_contains_any` | `set(string)` | Optional | None | Non-blank elements | OR keywords; mutually exclusive with `title_contains`. |
| `title_not_contains` | `set(string)` | Optional | None | Non-blank elements | Exclusion keywords. |
| `incident_types` | `set(string)` | Optional | None | Non-blank elements | Populates both `incidentTypes` and legacy `incidentType`. |
| `impacted_service` | `string` | Optional | None | Non-blank | Owning/impacted service filter. |
| `owning_team_ids` | `set(string)` | Optional | None | Non-blank elements | Decodes JSON strings or integers; falls back to `owningTeamId`. |
| `alert_id` | `string` | Optional | None | Non-blank | Alert rule identifier filter. |
| `target_resource_type` | `string` | Optional | None | Non-blank | Valid only when `incident_platform = "AzMonitor"`. |
| `target_resource` | `string` | Optional | None | Non-blank | Valid only when `incident_platform = "AzMonitor"`. |
| `merge_enabled` | `bool` | Optional, Computed | Default `true` | None | Static constant default. |
| `merge_window_hours` | `int64` | Optional, Computed | Default `3` | `>= 1` | Static constant default. |
| `max_investigation_attempts` | `int64` | Optional, Computed | Default `3` | `>= 1` | Maps to `maxAutomatedInvestigationAttempts` (static default). |
| `investigation_start_delay_seconds` | `int64` | Optional, Computed | Default `0` | `>= 0` | Maps to `investigationStartDelaySeconds` (static default). |
| `created_at` | `string` | Computed | `UseStateForUnknown()` | None | Server-recorded UTC creation timestamp. |

## Data Source Schemas

- **`data.sreagent_response_plan`:** `name` (Required), plus Computed
  attributes covering every resource attribute above.
- **`data.sreagent_response_plans`:** Computed `response_plans` list sorted by
  `name` using the same item attributes.

## Provider Behavior (Unit-Tested)

- Inherits all shared behaviors in [README.md](README.md), including
  preserving unmodeled server keys (such as platform-specific filter settings
  and `owningTeams`) on `Update`.
- Defaults `display_name` to `name` via plan modifier when omitted, and uses
  static defaults for `enabled` (`true`), `agent_mode` (`"autonomous"`),
  `merge_enabled` (`true`), `merge_window_hours` (`3`),
  `max_investigation_attempts` (`3`), and
  `investigation_start_delay_seconds` (`0`).
- `ValidateConfig` rejects combining `title_contains` with
  `title_contains_all`/`title_contains_any` and rejects `target_resource*` on
  non-`AzMonitor` platforms.
- Synchronizes legacy singular fields (`incidentType`, `owningTeamId`) on write
  and read fallback.

## Observed Server Behavior (Verified 2026-12-14)

- `PUT` performs full replacement of modeled fields while preserving
  `createdAt` and returning the stored `IncidentFilter` envelope directly.
- Response plan names are matched case-sensitively.
- `updatedAt`, `etag`, `isSelectable`, and `configurationWarning` are excluded
  from managed state because they mutate across `PUT`/`GET` calls or mirror
  other fields.
- Linked instruction handlers (`/api/v2/extendedAgent/incidentHandlers`) are
  deferred because current runtimes serve an HTML fallback page on that route.
